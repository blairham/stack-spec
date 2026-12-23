// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package backends_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	flags "github.com/jessevdk/go-flags"

	"github.com/blairham/stack-spec/backends"
)

const projectSrc = `default: local
defaults:
  engine: k8s
  cluster: { provider: kind, options: { workers: 2 } }
backends:
  local:
    cluster: { provider: kind, options: { image: kind:v1 } }
  dev:
    cluster: { provider: eks, options: { name: dev, region: us-east-1 } }
    vcluster: true
    engine: k8s
    engineOptions: { namespace: dev }
    blocks:
      sometool: { results: ./dev-out }
  shared: { engine: compose }
`

const userSrc = `default: mine
defaults:
  engine: compose
  vcluster: false
  cluster: { provider: eks, options: { region: eu-west-1 } }
  blocks:
    sometool: { retries: 3, results: ./mine }
backends:
  mine: { cluster: { provider: existing } }
  shared: { engine: k8s }
`

func files(t *testing.T) (project, user *backends.File) {
	t.Helper()
	return decode(t, "backends.yaml", projectSrc), decode(t, "user/backends.yaml", userSrc)
}

func mustResolve(t *testing.T, in backends.Input, reg *backends.Registry) *backends.Resolved {
	t.Helper()
	r, err := backends.Resolve(in, reg)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	return r
}

func TestResolvePrecedence(t *testing.T) {
	reg := registry(t)
	project, user := files(t)

	// The project's default backend wins over the user's; project defaults
	// win over user defaults; user defaults name eks, so their eks options
	// never reach kind.
	r := mustResolve(t, backends.Input{Project: project, User: user}, reg)
	want := struct {
		backend, provider, engine backends.Value[string]
		vcluster                  backends.Value[bool]
	}{
		backend:  backends.Value[string]{Value: "local", Layer: backends.LayerProjectDefaults},
		provider: backends.Value[string]{Value: "kind", Layer: backends.LayerBackend, Backend: "local"},
		engine:   backends.Value[string]{Value: "k8s", Layer: backends.LayerProjectDefaults},
		vcluster: backends.Value[bool]{Value: false, Layer: backends.LayerUserDefaults},
	}
	if r.Backend != want.backend || r.Provider != want.provider || r.Engine != want.engine || r.VCluster != want.vcluster {
		t.Errorf("resolved = %+v %+v %+v %+v", r.Backend, r.Provider, r.Engine, r.VCluster)
	}
	if got := as[*kindOptions](t, r.ProviderOptions.Value); *got != (kindOptions{Image: "kind:v1", Workers: 2}) {
		t.Errorf("kind options = %+v", got)
	}
	wantLayers := map[string]backends.Layer{
		"cluster.image":           backends.LayerBackend,
		"cluster.workers":         backends.LayerProjectDefaults,
		"blocks.sometool.retries": backends.LayerUserDefaults,
		"blocks.sometool.results": backends.LayerUserDefaults,
	}
	if !reflect.DeepEqual(r.OptionLayers, wantLayers) {
		t.Errorf("option layers = %v, want %v", r.OptionLayers, wantLayers)
	}

	// --backend chooses another; its values beat the defaults, and tool
	// blocks merge key by key.
	r = mustResolve(t, backends.Input{Project: project, User: user, Flags: &backends.Flags{Backend: "dev"}}, reg)
	if r.Backend.Layer != backends.LayerFlag || r.Provider.Value != "eks" || !r.VCluster.Value ||
		r.VCluster.Layer != backends.LayerBackend {
		t.Errorf("dev = %+v %+v %+v", r.Backend, r.Provider, r.VCluster)
	}
	if got := as[*eksOptions](t, r.ProviderOptions.Value); *got != (eksOptions{Name: "dev", Region: "us-east-1"}) {
		t.Errorf("eks options = %+v (the user default region is under the backend's)", got)
	}
	if got := as[*k8sOptions](t, r.EngineOptions.Value); got.Namespace != "dev" {
		t.Errorf("engine options = %+v", got)
	}
	if got := as[*toolBlock](t, r.Blocks["sometool"]); *got != (toolBlock{Results: "./dev-out", Retries: 3}) {
		t.Errorf("block = %+v", got)
	}

	// A backend in both files is the project's.
	r = mustResolve(t, backends.Input{Project: project, User: user, Flags: &backends.Flags{Backend: "shared"}}, reg)
	if r.Engine.Value != "compose" || r.Engine.Backend != "shared" {
		t.Errorf("shared engine = %+v", r.Engine)
	}

	// The user's default applies when the project names none.
	r = mustResolve(t, backends.Input{User: user}, reg)
	if r.Backend.Value != "mine" || r.Provider.Value != "existing" || r.Backend.Layer != backends.LayerUserDefaults {
		t.Errorf("user default = %+v %+v", r.Backend, r.Provider)
	}

	// Flags beat everything below them.
	r = mustResolve(t, backends.Input{Project: project, User: user, Flags: &backends.Flags{
		Backend: "dev", Cluster: "kind", Engine: "compose", NoVCluster: true,
	}}, reg)
	if r.Provider != (backends.Value[string]{Value: "kind", Layer: backends.LayerFlag}) ||
		r.Engine.Layer != backends.LayerFlag || r.VCluster != (backends.Value[bool]{Value: false, Layer: backends.LayerFlag}) {
		t.Errorf("flags = %+v %+v %+v", r.Provider, r.Engine, r.VCluster)
	}
	if got := as[*kindOptions](t, r.ProviderOptions.Value); *got != (kindOptions{Workers: 2}) {
		t.Errorf("dev's eks options leaked into kind: %+v", got)
	}
	if r.EngineOptions.Value != nil {
		t.Errorf("compose takes no options, got %+v", r.EngineOptions)
	}
}

func TestResolveBuiltInDefaults(t *testing.T) {
	reg := backends.NewRegistry()
	if err := reg.AddProvider(backends.Entry{Name: "kind"}); err != nil {
		t.Fatal(err)
	}
	if err := reg.AddEngine(backends.Entry{Name: "only"}); err != nil {
		t.Fatal(err)
	}
	r := mustResolve(t, backends.Input{}, reg)
	if r.Provider != (backends.Value[string]{Value: backends.DefaultProvider(), Layer: backends.LayerBuiltIn}) ||
		r.Engine != (backends.Value[string]{Value: "only", Layer: backends.LayerBuiltIn}) ||
		r.VCluster != (backends.Value[bool]{Layer: backends.LayerBuiltIn}) || r.Backend.Value != "" {
		t.Errorf("built-in = %+v", r)
	}
	if rec := r.Record(); rec != (backends.Record{Provider: "kind", Engine: "only"}) {
		t.Errorf("record = %+v", rec)
	}

	// Two engines and no choice: nothing to default to.
	_, err := backends.Resolve(backends.Input{}, registry(t))
	var unknown *backends.UnknownError
	if !errors.As(err, &unknown) || unknown.Kind != backends.KindEngine || unknown.Name != "" {
		t.Fatalf("no engine chosen: %v", err)
	}
	if err.Error() != "no engine chosen; registered: compose, k8s" {
		t.Errorf("message = %q", err)
	}
	if _, err := backends.Resolve(backends.Input{}, nil); !errors.Is(err, backends.ErrNoRegistry) {
		t.Errorf("nil registry: %v", err)
	}
}

func TestResolveReportsEveryProblem(t *testing.T) {
	project := decode(t, "backends.yaml", `backends:
  bad:
    cluster: { provider: kind, options: { image: x, nodes: 3 } }
    engine: compose
    engineOptions: { replicas: 2 }
    blocks:
      othertool: {}
      sometool: { results: [a] }
`)
	_, err := backends.Resolve(backends.Input{Project: project, Flags: &backends.Flags{Backend: "bad"}}, registry(t))
	got := messages(t, err)
	want := []string{
		`backends.yaml:3:53: provider "kind" option backends.bad.cluster.options.nodes: unknown field "nodes"`,
		`backends.yaml:5:20: engine "compose" option backends.bad.engineOptions: takes no options`,
		`unknown block "othertool" (from backend); known: sometool`,
		`backends.yaml:8: block "sometool" option backends.bad.blocks.sometool: cannot unmarshal !!seq into string`,
	}
	if len(got) != len(want) {
		t.Fatalf("problems =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for i := range want {
		if !strings.Contains(got[i], strings.TrimSuffix(want[i], " into string")) {
			t.Errorf("problem %d = %q, want it to contain %q", i, got[i], want[i])
		}
	}

	_, err = backends.Resolve(
		backends.Input{
			Flags: &backends.Flags{Backend: "nope", Cluster: "gke", Engine: "nomad", VCluster: true, NoVCluster: true},
		},
		registry(t),
	)
	got = messages(t, err)
	want = []string{
		`--vcluster and --no-vcluster cannot both be given`,
		`unknown backend "nope" (from flag); known: none`,
		`unknown provider "gke" (from flag); known: eks, existing, kind`,
		`unknown engine "nomad" (from flag); known: compose, k8s`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	var unknown *backends.UnknownError
	if !errors.As(err, &unknown) || unknown.Kind != backends.KindBackend {
		t.Errorf("errors.As UnknownError = %+v", unknown)
	}

	project = decode(t, "backends.yaml", "default: missing\n")
	_, err = backends.Resolve(backends.Input{Project: project}, registry(t))
	if err == nil || !strings.Contains(err.Error(), `unknown backend "missing" (from project defaults)`) {
		t.Errorf("a default naming no backend: %v", err)
	}
}

func TestResolveRecord(t *testing.T) {
	reg := registry(t)
	project, user := files(t)
	rec := &backends.Record{Backend: "dev", Provider: "eks", Engine: "k8s", VCluster: true}

	// The record wins over the files' current defaults.
	r := mustResolve(t, backends.Input{Project: project, User: user, Record: rec}, reg)
	if r.Record() != *rec || r.Provider.Layer != backends.LayerRecord || r.Backend.Layer != backends.LayerRecord {
		t.Errorf("resolved from record = %+v", r)
	}
	if got := as[*eksOptions](t, r.ProviderOptions.Value); got.Name != "dev" {
		t.Errorf("the recorded backend's options apply: %+v", got)
	}

	// Flags that agree are fine; flags that disagree are each refused.
	agree := &backends.Flags{Backend: "dev", Cluster: "eks", Engine: "k8s", VCluster: true}
	mustResolve(t, backends.Input{Project: project, Record: rec, Flags: agree}, reg)

	disagree := &backends.Flags{Backend: "local", Cluster: "kind", Engine: "compose", NoVCluster: true}
	_, err := backends.Resolve(backends.Input{Project: project, Record: rec, Flags: disagree}, reg)
	got := messages(t, err)
	if len(got) != 4 {
		t.Fatalf("conflicts = %q, want 4", got)
	}
	var rc *backends.RecordConflictError
	if !errors.As(err, &rc) || rc.Field != "backend" || rc.Recorded != "dev" || rc.Given != "local" {
		t.Errorf("first conflict = %+v", rc)
	}
	if !strings.Contains(got[3], `vcluster is "true" for this environment, but the flag says "false"`) {
		t.Errorf("vcluster conflict = %q", got[3])
	}

	// A recorded backend that no file defines any more still resolves.
	gone := &backends.Record{Backend: "deleted", Provider: "kind", Engine: "k8s"}
	if r := mustResolve(t, backends.Input{Record: gone}, reg); r.Provider.Value != "kind" {
		t.Errorf("record without its backend = %+v", r)
	}
}

func TestAddFlagsAndResolve(t *testing.T) {
	reg := registry(t)
	project, user := files(t)
	p := flags.NewNamedParser("tool", flags.Default&^flags.PrintErrors)
	f, err := backends.AddFlags(p, reg)
	if err != nil {
		t.Fatalf("AddFlags: %v", err)
	}
	if _, parseErr := p.ParseArgs(
		[]string{"--backend", "dev", "--region", "ap-south-1", "--namespace", "mine", "--vcluster"},
	); parseErr != nil {
		t.Fatalf("ParseArgs: %v", parseErr)
	}
	r := mustResolve(t, backends.Input{Project: project, User: user, Flags: f}, reg)
	if got := as[*eksOptions](t, r.ProviderOptions.Value); *got != (eksOptions{Name: "dev", Region: "ap-south-1"}) {
		t.Errorf("eks options = %+v", got)
	}
	if r.ProviderOptions.Layer != backends.LayerFlag || r.OptionLayers["cluster.region"] != backends.LayerFlag ||
		r.OptionLayers["cluster.name"] != backends.LayerBackend {
		t.Errorf("option layers = %v, provider options layer %s", r.OptionLayers, r.ProviderOptions.Layer)
	}
	if got := as[*k8sOptions](t, r.EngineOptions.Value); got.Namespace != "mine" {
		t.Errorf("engine options = %+v", got)
	}
	if r.VCluster.Layer != backends.LayerFlag || r.Backend.Layer != backends.LayerFlag {
		t.Errorf("vcluster, backend = %+v, %+v", r.VCluster, r.Backend)
	}

	// A flag for a provider that was not chosen changes nothing.
	p = flags.NewNamedParser("tool", flags.Default&^flags.PrintErrors)
	f, err = backends.AddFlags(p, reg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.ParseArgs([]string{"--region", "ap-south-1"}); err != nil {
		t.Fatal(err)
	}
	r = mustResolve(t, backends.Input{Project: project, Flags: f}, reg)
	if r.Provider.Value != "kind" || r.OptionLayers["cluster.region"] != "" {
		t.Errorf("an eks flag reached kind: %+v %v", r.Provider, r.OptionLayers)
	}
	// Flags the user did not give leave the files' values alone.
	if got := as[*kindOptions](t, r.ProviderOptions.Value); *got != (kindOptions{Image: "kind:v1", Workers: 2}) {
		t.Errorf("kind options = %+v: unset flags overwrote them", got)
	}
}

func TestAddFlagsRefuses(t *testing.T) {
	p := func() *flags.Parser { return flags.NewNamedParser("tool", flags.Default&^flags.PrintErrors) }
	if _, err := backends.AddFlags(p(), nil); !errors.Is(err, backends.ErrNoRegistry) {
		t.Errorf("nil registry: %v", err)
	}

	type regionA struct {
		Region string `yaml:"region" long:"region"`
	}
	type regionB struct {
		Region string `yaml:"region" long:"region"`
	}
	reg := backends.NewRegistry()
	_ = reg.AddProvider(backends.Entry{Name: "a", Options: func() any { return &regionA{} }})
	_ = reg.AddProvider(backends.Entry{Name: "b", Options: func() any { return &regionB{} }})
	var dup *backends.DuplicateError
	if _, err := backends.AddFlags(p(), reg); !errors.As(err, &dup) || dup.Flag != "region" || dup.Name != "b" {
		t.Errorf("two providers defining --region: %v", err)
	}

	type shadow struct {
		Engine string `yaml:"engine" long:"engine"`
	}
	reg = backends.NewRegistry()
	_ = reg.AddProvider(backends.Entry{Name: "a", Options: func() any { return &shadow{} }})
	if _, err := backends.AddFlags(p(), reg); !errors.As(err, &dup) || dup.Flag != "engine" {
		t.Errorf("a provider redefining --engine: %v", err)
	}

	type fromEnv struct {
		Token string `yaml:"token" long:"token" env:"TOKEN"`
	}
	reg = backends.NewRegistry()
	_ = reg.AddProvider(backends.Entry{Name: "a", Options: func() any { return &fromEnv{} }})
	if _, err := backends.AddFlags(p(), reg); err == nil || !strings.Contains(err.Error(), "env tags are not supported") {
		t.Errorf("an env tag: %v", err)
	}
}

// as asserts v's type, failing the test instead of panicking.
func as[T any](t *testing.T, v any) T {
	t.Helper()
	got, ok := v.(T)
	if !ok {
		t.Fatalf("value %#v is a %T, not the expected type", v, v)
	}
	return got
}
