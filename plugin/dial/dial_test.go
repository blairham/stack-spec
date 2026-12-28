// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package dial_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/blairham/plugin-registry/launch"

	"github.com/blairham/stack-spec/backends"
	"github.com/blairham/stack-spec/conformance"
	"github.com/blairham/stack-spec/engine"
	"github.com/blairham/stack-spec/plugin"
	"github.com/blairham/stack-spec/plugin/dial"
	"github.com/blairham/stack-spec/stack"
)

func TestMain(m *testing.M) {
	if servePlugin() {
		return
	}
	os.Exit(m.Run())
}

// driver launches the test binary as the fake engine plugin.
func driver(t *testing.T) engine.Driver {
	t.Helper()
	m := launch.New(launch.Options{Host: "dial-test", Stderr: io.Discard})
	t.Cleanup(m.Close)
	d, err := dial.Engine(t.Context(), m, launch.Spec{Path: os.Args[0], Name: "stack/engine/fake"})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func open(t *testing.T, d engine.Driver, optionsYAML string) engine.Engine {
	t.Helper()
	o := d.Options()
	if optionsYAML != "" {
		if err := o.(*plugin.RawOptions).Set([]byte(optionsYAML)); err != nil {
			t.Fatal(err)
		}
	}
	e, err := d.Open(o)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

type kubeSession struct {
	err error
	kc  string
}

func (s kubeSession) Cluster() engine.Cluster {
	return engine.Cluster{Provider: "kind", Name: "scratch", ID: "uid-1"}
}

func (s kubeSession) Kubeconfig(context.Context) ([]byte, error) {
	if s.err != nil {
		return nil, s.err
	}
	return []byte(s.kc), nil
}

type dockerSession struct{ tls bool }

func (dockerSession) Cluster() engine.Cluster {
	return engine.Cluster{Provider: "docker", Name: "local"}
}
func (dockerSession) Kind() engine.SessionKind { return engine.SessionDocker }
func (dockerSession) Kubeconfig(context.Context) ([]byte, error) {
	return nil, engine.ErrNotKubernetes
}

func (s dockerSession) Docker(context.Context) (engine.DockerEndpoint, error) {
	ep := engine.DockerEndpoint{Host: "unix:///run/fake.sock"}
	if s.tls {
		ep.TLS = &engine.DockerTLS{CA: []byte("ca-pem")}
	}
	return ep, nil
}

// TestConformanceOverTheWire runs stack-spec's engine suite against the
// fake engine served as a plugin.
func TestConformanceOverTheWire(t *testing.T) {
	d := driver(t)
	conformance.Engine(t, conformance.EngineHarness{
		Driver:  d,
		Session: func(context.Context) (engine.Session, error) { return kubeSession{kc: "kc"}, nil },
		Service: conformance.Service{Image: "example.dev/echo:1", Port: 8080, Exec: []string{"true"}},
		Timeout: 5 * time.Second,
		Poll:    10 * time.Millisecond,
	})
}

func TestEntryOverTheWire(t *testing.T) {
	d := driver(t)
	if d.Name() != "fake" {
		t.Fatalf("name %q", d.Name())
	}
	// The session kinds cross before any engine is opened.
	kinds := engine.SessionsOf(d)
	if !slices.Equal(kinds, engine.SessionKinds()) {
		t.Errorf("SessionsOf the dialed driver = %v, want %v", kinds, engine.SessionKinds())
	}
	var sessions []backends.SessionKind
	for _, k := range kinds {
		sessions = append(sessions, backends.SessionKind(k))
	}
	reg := backends.NewRegistry()
	if err := reg.AddEngine(backends.Entry{Name: d.Name(), Options: d.Options, Sessions: sessions}); err != nil {
		t.Fatal(err)
	}
}

const webStack = `apiVersion: v1alpha1
name: demo
services:
  web:
    image: example.dev/web:1
    ports: [8080]
    compose:
      x: 1
`

func decode(t *testing.T, doc string) *stack.Stack {
	t.Helper()
	s, err := stack.Decode("stack.yaml", []byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestUpCarriesStackEventsAndSession(t *testing.T) {
	e := open(t, driver(t), "greeting: hello")
	var events []engine.Event
	ref := engine.Ref{Name: "demo", Owner: "me"}
	env, err := e.Up(t.Context(), decode(t, webStack), kubeSession{kc: "apiVersion: v1\n"}, ref,
		engine.UpOptions{Events: engine.EventFunc(func(ev engine.Event) { events = append(events, ev) })})
	if err != nil {
		t.Fatal(err)
	}
	if env.Ref != ref || env.Engine != "fake" || env.Cluster.ID != "uid-1" || len(env.Endpoints) != 1 ||
		env.Endpoints[0].Port.Host != 8080 || env.Endpoints[0].Port.Protocol != stack.TCP {
		t.Errorf("environment %+v", env)
	}
	if len(events) != 2 || events[0].Message != "hello" || events[0].Service != "web" ||
		!events[0].Time.Equal(time.Unix(5, 0)) || events[1].Phase != engine.PhaseDone || !events[1].Time.IsZero() {
		t.Errorf("events %+v", events)
	}
	desc, err := e.Describe(t.Context(), kubeSession{}, ref)
	if err != nil {
		t.Fatal(err)
	}
	if got := desc.Services[0].Objects[1]; got != "session kind/scratch/uid-1 kubernetes kubeconfig:apiVersion: v1\n" {
		t.Errorf("session crossed as %q", got)
	}
	var down []engine.Event
	if err := e.Down(t.Context(), kubeSession{}, ref, engine.DownOptions{
		KeepVolumes: true, Events: engine.EventFunc(func(ev engine.Event) { down = append(down, ev) }),
	}); err != nil {
		t.Fatal(err)
	}
	if len(down) != 1 || down[0].Message != "keep=true" {
		t.Errorf("down events %+v", down)
	}
}

func TestDockerSessionCrosses(t *testing.T) {
	e := open(t, driver(t), "")
	ref := engine.Ref{Name: "d"}
	if _, err := e.Up(t.Context(), decode(t, webStack), dockerSession{tls: true}, ref, engine.UpOptions{}); err != nil {
		t.Fatal(err)
	}
	desc, err := e.Describe(t.Context(), dockerSession{}, ref)
	if err != nil {
		t.Fatal(err)
	}
	got := desc.Services[0].Objects[1]
	want := "session docker/local/ docker docker:unix:///run/fake.sock tls:ca-pem kubeconfig-error:" +
		string(engine.ErrNotKubernetes)
	if got != want {
		t.Errorf("docker session crossed as\n %q\nwant %q", got, want)
	}
}

func TestTypedErrorsCross(t *testing.T) {
	e := open(t, driver(t), "")
	ref := engine.Ref{Name: "missing"}
	if _, err := e.Status(t.Context(), kubeSession{}, ref); !errors.Is(err, engine.ErrNotFound) {
		t.Errorf("status of a missing environment: %v, want ErrNotFound", err)
	}
	// A stack needing a feature and a block the engine lacks: a CheckError
	// whose problems are the engine's own types.
	bad := decode(t, `services:
  web:
    image: example.dev/web:1
    build: { context: . }
    kubernetes: { kind: Deployment }
`)
	err := e.Check(t.Context(), bad, kubeSession{})
	var ce *engine.CheckError
	if !errors.As(err, &ce) || len(ce.Problems) != 2 {
		t.Fatalf("check: %v (%T)", err, err)
	}
	var be *engine.BlockError
	var cap *engine.CapabilityError
	if !errors.As(err, &be) || be.Kind != stack.Kubernetes || !errors.As(err, &cap) || cap.Feature != engine.FeatureBuild {
		t.Errorf("problems %v", ce.Problems)
	}
	if err.Error() != ce.Error() || !strings.Contains(err.Error(), "cannot run this stack") {
		t.Errorf("message %q", err)
	}
	if _, err := e.Up(t.Context(), bad, kubeSession{}, ref, engine.UpOptions{}); !errors.As(err, &ce) {
		t.Errorf("up of a refused stack: %v", err)
	}
	// A session error reaches the engine as the session's own error.
	sessErr := kubeSession{err: engine.ErrNotKubernetes}
	if _, err := e.Up(t.Context(), decode(t, webStack), sessErr, engine.Ref{Name: "x"}, engine.UpOptions{}); err != nil {
		t.Fatal(err)
	}
	desc, _ := e.Describe(t.Context(), kubeSession{}, engine.Ref{Name: "x"}) //nolint:errcheck // checked below
	if desc == nil ||
		!strings.HasSuffix(desc.Services[0].Objects[1], "kubeconfig-error:"+string(engine.ErrNotKubernetes)) {
		t.Errorf("session error crossed as %+v", desc)
	}
}

func TestOptions(t *testing.T) {
	d := driver(t)
	o := d.Options().(*plugin.RawOptions)
	if err := o.Set([]byte("colour: red")); err == nil || !strings.Contains(err.Error(), "colour") {
		t.Errorf("an unknown option: %v", err)
	}
	refuse := d.Options().(*plugin.RawOptions)
	if err := refuse.Set([]byte("greeting: refuse")); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Open(refuse); err == nil || err.Error() != "refusing to open" {
		t.Errorf("open error: %v", err)
	}
	if _, err := d.Open(struct{}{}); err == nil {
		t.Error("options of the wrong type were accepted")
	}
}

func TestServicesOverTheWire(t *testing.T) {
	e := open(t, driver(t), "")
	ref := engine.Ref{Name: "svc"}
	if _, err := e.Up(t.Context(), decode(t, webStack), kubeSession{}, ref, engine.UpOptions{}); err != nil {
		t.Fatal(err)
	}
	web := engine.ServiceRef{Env: ref, Service: "web"}
	if err := e.Scale(t.Context(), kubeSession{}, web, 3); err != nil {
		t.Fatal(err)
	}
	st, err := e.Status(t.Context(), kubeSession{}, ref)
	if err != nil || st.Services[0].Replicas != 3 || st.Services[0].State != engine.StateReady {
		t.Errorf("status %+v %v", st, err)
	}
	var logs bytes.Buffer
	if err := e.Logs(t.Context(), kubeSession{}, web, engine.LogOptions{Tail: 7, Follow: true}, &logs); err != nil ||
		logs.String() != "listening tail=7 follow=true\n" {
		t.Errorf("logs %q %v", logs.String(), err)
	}
	ten := 10
	if err := e.Kill(t.Context(), kubeSession{}, web, engine.KillOptions{Replica: &ten}); err == nil ||
		err.Error() != "no replica 10" {
		t.Errorf("kill of replica 10: %v", err)
	}
	if ok, err := e.Ready(t.Context(), kubeSession{}, web); !ok || err != nil {
		t.Errorf("ready %v %v", ok, err)
	}
	var out bytes.Buffer
	res, err := e.Exec(t.Context(), kubeSession{}, web, engine.ExecRequest{
		Command: []string{"echo"}, Stdin: strings.NewReader(strings.Repeat("x", 100000)), Stdout: &out,
	})
	if err != nil || res.ExitCode != 0 || out.Len() != 100000 {
		t.Errorf("echo: %v %+v %d bytes", err, res, out.Len())
	}
	var stderr bytes.Buffer
	res, err = e.Exec(t.Context(), kubeSession{}, web, engine.ExecRequest{Command: []string{"fail"}, Stderr: &stderr})
	if err != nil || res.ExitCode != 3 || stderr.String() != "broken" {
		t.Errorf("fail: %v %+v %q", err, res, stderr.String())
	}
	if _, err := e.Exec(t.Context(), kubeSession{}, engine.ServiceRef{Env: ref, Service: "nope"},
		engine.ExecRequest{}); !errors.Is(err, engine.ErrNotFound) {
		t.Errorf("exec in a missing service: %v", err)
	}
}
