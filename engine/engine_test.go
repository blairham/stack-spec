// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package engine_test

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/blairham/stack-spec/engine"
	"github.com/blairham/stack-spec/stack"
)

func decode(t *testing.T, src string) *stack.Stack {
	t.Helper()
	s, err := stack.Decode("stack.yaml", []byte(src))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	return s
}

const needy = `services:
  web:
    image: example.dev/web
    ports: [{ container: 80, host: 8080 }]
    dependsOn: { api: { condition: ready } }
    replicas: 3
  api:
    build: { context: ./api }
    secrets: { TOKEN: { ref: api-token } }
    volumes: [{ type: tmpfs, target: /tmp }]
    readiness: { tcp: { port: 80 } }
    kubernetes: { kind: Deployment }
compose:
  project: demo
`

func TestRequired(t *testing.T) {
	got := engine.Required(decode(t, needy))
	want := engine.Capabilities{
		Features: []engine.Feature{
			engine.FeatureBuild, engine.FeatureHostPorts, engine.FeatureReadiness,
			engine.FeatureScale, engine.FeatureSecrets, engine.FeatureVolumes,
		},
		Blocks: []stack.BlockKind{stack.Compose, stack.Kubernetes},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Required =\n%+v\nwant\n%+v", got, want)
	}

	model := engine.Required(decode(t, `services:
  web:
    image: x
    command: "serve && wait"
    fsGroup: 1000
    init: [{ name: i, files: [{ path: /a, content: x }] }]
    sidecars: [{ name: s, ports: [81], readiness: { tcp: { port: 81 } } }]
`))
	wantModel := []engine.Feature{
		engine.FeatureFiles, engine.FeatureFSGroup, engine.FeatureInit,
		engine.FeatureReadiness, engine.FeatureSidecars,
	}
	if !reflect.DeepEqual(model.Features, wantModel) {
		t.Errorf("Required(model fields) = %v, want %v (a shell command needs nothing)", model.Features, wantModel)
	}
	err := engine.CheckStack("plain", engine.Capabilities{Features: []engine.Feature{engine.FeatureReadiness}},
		decode(t, "services: { web: { image: x, sidecars: [{ name: s }], fsGroup: 1 } }\n"))
	var ce *engine.CheckError
	if !errors.As(err, &ce) || len(ce.Problems) != 2 ||
		!strings.Contains(ce.Problems[0].Error(), "does not support sidecars") ||
		!strings.Contains(ce.Problems[1].Error(), "does not support fs-group") {
		t.Errorf("CheckStack of model fields the engine lacks = %v", err)
	}

	minimal := engine.Required(decode(t, "services: { web: { image: x, replicas: 1, ports: [80] } }\n"))
	if len(minimal.Features) != 0 || len(minimal.Blocks) != 0 {
		t.Errorf("Required(minimal) = %+v, want nothing", minimal)
	}
}

func TestCapabilities(t *testing.T) {
	c := engine.Capabilities{Features: []engine.Feature{engine.FeatureLogs}, Blocks: []stack.BlockKind{stack.Compose}}
	if !c.Has(engine.FeatureLogs) || c.Has(engine.FeatureExec) {
		t.Errorf("Has is wrong for %+v", c)
	}
	if !c.Claims(stack.Compose) || c.Claims(stack.Kubernetes) {
		t.Errorf("Claims is wrong for %+v", c)
	}
}

func TestCheckStack(t *testing.T) {
	s := decode(t, needy)
	have := engine.Capabilities{
		Features: []engine.Feature{engine.FeatureBuild, engine.FeatureReadiness, engine.FeatureSecrets},
		Blocks:   []stack.BlockKind{stack.Compose},
	}
	err := engine.CheckStack("compose", have, s)
	var ce *engine.CheckError
	if !errors.As(err, &ce) {
		t.Fatalf("CheckStack = %v, want a *CheckError", err)
	}
	got := make([]string, len(ce.Problems))
	for i, p := range ce.Problems {
		got[i] = p.Error()
	}
	want := []string{
		`stack.yaml:12:17: engine "compose" does not honor the kubernetes block of service "api"`,
		`engine "compose" does not support volumes, which service "api" needs`,
		`engine "compose" does not support host-ports, which service "web" needs`,
		`engine "compose" does not support scale, which service "web" needs`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	var be *engine.BlockError
	if !errors.As(err, &be) || be.Kind != stack.Kubernetes || be.Service != "api" {
		t.Errorf("errors.As BlockError = %+v", be)
	}
	var capErr *engine.CapabilityError
	if !errors.As(err, &capErr) || capErr.Feature != engine.FeatureVolumes {
		t.Errorf("errors.As CapabilityError = %+v", capErr)
	}
	if !strings.HasPrefix(err.Error(), `engine "compose" cannot run this stack:`) {
		t.Errorf("Error() = %q", err)
	}

	stackLevel := decode(t, "services: { web: { image: x } }\nkubernetes: { namespace: demo }\n")
	err = engine.CheckStack("compose", have, stackLevel)
	if err == nil || !strings.Contains(err.Error(), "does not honor the kubernetes block of the stack") {
		t.Errorf("stack-level block: %v", err)
	}

	all := engine.Required(s)
	if err := engine.CheckStack("k8s", all, s); err != nil {
		t.Errorf("CheckStack with every required capability: %v", err)
	}
}

// fakeEngine is just enough of an Engine to register; its other methods are
// never called here.
type fakeEngine struct {
	engine.Engine
	name string
}

func (f fakeEngine) Name() string { return f.name }

type fakeDriver struct {
	err    error
	name   string
	engine string // the name of the engine Open returns
	nilEng bool
}

type fakeOptions struct{ Region string }

func (d fakeDriver) Name() string { return d.name }
func (d fakeDriver) Options() any { return &fakeOptions{} }

func (d fakeDriver) Open(options any) (engine.Engine, error) {
	if d.err != nil {
		return nil, d.err
	}
	if d.nilEng {
		var none engine.Engine // a driver bug Open must catch
		return none, nil
	}
	if _, ok := options.(*fakeOptions); !ok && options != nil {
		return nil, fmt.Errorf("options %T", options)
	}
	name := d.engine
	if name == "" {
		name = d.name
	}
	return fakeEngine{name: name}, nil
}

func TestRegistry(t *testing.T) {
	reg := engine.NewRegistry()
	if got := reg.Names(); len(got) != 0 {
		t.Errorf("Names() of an empty registry = %v", got)
	}
	_, err := reg.Driver("compose")
	var unknown *engine.UnknownError
	if !errors.As(err, &unknown) || !strings.Contains(err.Error(), "no engines are registered") {
		t.Errorf("Driver on empty registry = %v", err)
	}

	for _, n := range []string{"k8s", "compose"} {
		if regErr := reg.Register(fakeDriver{name: n}); regErr != nil {
			t.Fatalf("Register(%s): %v", n, regErr)
		}
	}
	if got := reg.Names(); !reflect.DeepEqual(got, []string{"compose", "k8s"}) {
		t.Errorf("Names() = %v", got)
	}

	var dup *engine.DuplicateError
	if dupErr := reg.Register(fakeDriver{name: "k8s"}); !errors.As(dupErr, &dup) || dup.Name != "k8s" {
		t.Errorf("duplicate Register = %v", dupErr)
	}
	if nilErr := reg.Register(nil); !errors.Is(nilErr, engine.ErrNilDriver) {
		t.Errorf("Register(nil) = %v", nilErr)
	}
	if nameErr := reg.Register(fakeDriver{}); !errors.Is(nameErr, engine.ErrNoName) {
		t.Errorf("Register(no name) = %v", nameErr)
	}

	_, err = reg.Open("nomad", nil)
	if !errors.As(err, &unknown) || !reflect.DeepEqual(unknown.Known, []string{"compose", "k8s"}) {
		t.Errorf("Open(unknown) = %v", err)
	}
	if err.Error() != `unknown engine "nomad": registered engines are compose, k8s` {
		t.Errorf("UnknownError text = %q", err)
	}

	d, err := reg.Driver("k8s")
	if err != nil {
		t.Fatalf("Driver: %v", err)
	}
	eng, err := reg.Open("k8s", d.Options())
	if err != nil || eng.Name() != "k8s" {
		t.Errorf("Open = %v, %v", eng, err)
	}
}

func TestRegistryOpenFailures(t *testing.T) {
	boom := errors.New("boom")
	reg := engine.NewRegistry()
	for _, d := range []fakeDriver{
		{name: "fails", err: boom},
		{name: "empty", nilEng: true},
		{name: "liar", engine: "other"},
	} {
		if err := reg.Register(d); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := reg.Open("fails", nil); !errors.Is(err, boom) {
		t.Errorf("Open(fails) = %v, want it to wrap the driver's error", err)
	}
	if _, err := reg.Open("empty", nil); err == nil || !strings.Contains(err.Error(), "no engine") {
		t.Errorf("Open(empty) = %v", err)
	}
	if _, err := reg.Open("liar", nil); err == nil || !strings.Contains(err.Error(), `named "other"`) {
		t.Errorf("Open(liar) = %v", err)
	}
}

func TestRegistryConcurrent(t *testing.T) {
	reg := engine.NewRegistry()
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Go(func() {
			_ = reg.Register(fakeDriver{name: fmt.Sprintf("e%02d", i%8)})
			_ = reg.Names()
			_, _ = reg.Driver("e00")
		})
	}
	wg.Wait()
	if got := len(reg.Names()); got != 8 {
		t.Errorf("registered %d names, want 8", got)
	}
}

func TestEventFunc(t *testing.T) {
	var got []engine.Event
	var sink engine.EventSink = engine.EventFunc(func(e engine.Event) { got = append(got, e) })
	sink.Event(engine.Event{Phase: engine.PhaseApply, Service: "web"})
	if len(got) != 1 || got[0].Service != "web" {
		t.Errorf("events = %+v", got)
	}
}
