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

func TestOverridePrecedence(t *testing.T) {
	reg := registry(t)
	project, user := files(t)
	p := flags.NewNamedParser("tool", flags.Default&^flags.PrintErrors)
	f, err := backends.AddFlags(p, reg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.ParseArgs([]string{"--backend", "dev", "--region", "ap-south-1"}); err != nil {
		t.Fatal(err)
	}
	r := mustResolve(t, backends.Input{Project: project, User: user, Flags: f}, reg)

	env := []string{
		"cluster.region=eu-central-1", // a flag set it: the flag wins
		"cluster.name=from-env",       // the file set it: the environment wins
		"engine.namespace=env-ns",     // --set below wins over this
	}
	sets := []string{"engine.namespace=set-ns", "blocks.sometool.retries=7"}
	if err = backends.Override(r, reg, env, sets); err != nil {
		t.Fatalf("Override: %v", err)
	}
	if got := as[*eksOptions](t, r.ProviderOptions.Value); *got != (eksOptions{Name: "from-env", Region: "ap-south-1"}) {
		t.Errorf("eks options = %+v", got)
	}
	if got := as[*k8sOptions](t, r.EngineOptions.Value); got.Namespace != "set-ns" {
		t.Errorf("engine options = %+v", got)
	}
	// The block keeps what the files set and takes the override.
	if got := as[*toolBlock](t, r.Blocks["sometool"]); *got != (toolBlock{Results: "./dev-out", Retries: 7}) {
		t.Errorf("block = %+v", got)
	}
	want := map[string]backends.Layer{
		"cluster.region":          backends.LayerFlag,
		"cluster.name":            backends.LayerEnv,
		"engine.namespace":        backends.LayerFlag,
		"blocks.sometool.retries": backends.LayerFlag,
		"blocks.sometool.results": backends.LayerBackend,
	}
	for k, l := range want {
		if r.OptionLayers[k] != l {
			t.Errorf("OptionLayers[%s] = %q, want %q", k, r.OptionLayers[k], l)
		}
	}
	if r.ProviderOptions.Layer != backends.LayerFlag || r.EngineOptions.Layer != backends.LayerFlag {
		t.Errorf("layers %s, %s", r.ProviderOptions.Layer, r.EngineOptions.Layer)
	}
}

func TestOverrideEnvRaisesTheLayer(t *testing.T) {
	reg := registry(t)
	project, _ := files(t)
	r := mustResolve(t, backends.Input{Project: project}, reg)
	if err := backends.Override(r, reg, []string{"cluster.workers=5"}, nil); err != nil {
		t.Fatal(err)
	}
	if got := as[*kindOptions](t, r.ProviderOptions.Value); *got != (kindOptions{Image: "kind:v1", Workers: 5}) {
		t.Errorf("kind options = %+v", got)
	}
	if r.ProviderOptions.Layer != backends.LayerEnv || r.ProviderOptions.Backend != "" ||
		r.OptionLayers["cluster.workers"] != backends.LayerEnv {
		t.Errorf("layer %+v, %v", r.ProviderOptions, r.OptionLayers)
	}
}

type nestedOptions struct {
	Limits map[string]string `yaml:"limits"`
	Note   string            `yaml:"note"`
	Pool   struct {
		Name string `yaml:"name"`
		Size int    `yaml:"size"`
	} `yaml:"pool"`
	Zones []string `yaml:"zones"`
}

func TestOverrideNestedPathsAndYAMLValues(t *testing.T) {
	reg := backends.NewRegistry()
	if err := reg.AddProvider(backends.Entry{Name: "n", Options: func() any { return &nestedOptions{} }}); err != nil {
		t.Fatal(err)
	}
	if err := reg.AddEngine(backends.Entry{Name: "e"}); err != nil {
		t.Fatal(err)
	}
	project := decode(t, "backends.yaml", `defaults:
  cluster: { provider: n, options: { pool: { name: a, size: 1 }, limits: { cpu: "1" }, note: hi } }
`)
	r := mustResolve(t, backends.Input{Project: project}, reg)
	sets := []string{"cluster.pool.size=3", "cluster.limits.memory=2Gi", "cluster.zones=[a, b]", "cluster.note="}
	if err := backends.Override(r, reg, nil, sets); err != nil {
		t.Fatal(err)
	}
	got := as[*nestedOptions](t, r.ProviderOptions.Value)
	if got.Pool.Name != "a" || got.Pool.Size != 3 {
		t.Errorf("pool = %+v: a nested key replaced its siblings", got.Pool)
	}
	if !reflect.DeepEqual(got.Limits, map[string]string{"cpu": "1", "memory": "2Gi"}) {
		t.Errorf("limits = %v", got.Limits)
	}
	if !reflect.DeepEqual(got.Zones, []string{"a", "b"}) || got.Note != "" {
		t.Errorf("zones %v, note %q", got.Zones, got.Note)
	}
}

func TestOverrideReportsEveryProblem(t *testing.T) {
	reg := registry(t)
	project, _ := files(t)
	r := mustResolve(t, backends.Input{Project: project}, reg) // kind, no vcluster
	err := backends.Override(r, reg,
		[]string{"cluster.flavor=red"},
		[]string{
			"noequals",
			"=x",
			"cluster..image=x",
			"cluster=x",
			"cluster.workers=many",
			"vcluster.size=2",
			"addons.redis.size=1",
			"targets.redis.size=1",
			"blocks.unknowntool.x=1",
			"blocks.sometool=1",
			"cluster.image=[unclosed",
		})
	got := messages(t, err)
	want := []string{
		`provider "kind" option cluster.flavor: unknown field "flavor" (from environment)`,
		`flag override "noequals": want path=value`,
		`flag override "=x": want path=value`,
		`flag override "cluster..image=x": empty key in the path`,
		`flag override "cluster=x": name an option inside cluster`,
		`provider "kind" option cluster.workers:`,
		`flag override "vcluster.size=2": the vcluster is off`,
		`flag override "addons.redis.size=1": add-on "redis" is not enabled`,
		`flag override "targets.redis.size=1": unknown section "targets"`,
		`unknown block "unknowntool" (from flag); known: sometool`,
		`flag override "blocks.sometool=1": name an option inside blocks.sometool`,
		`flag override "cluster.image=[unclosed": the value is not YAML`,
	}
	if len(got) != len(want) {
		t.Fatalf("got %d problems, want %d:\n%s", len(got), len(want), strings.Join(got, "\n"))
	}
	for i := range want {
		if !strings.HasPrefix(got[i], want[i]) {
			t.Errorf("problem %d = %q, want prefix %q", i, got[i], want[i])
		}
	}
	var oe *backends.OptionError
	if !errors.As(err, &oe) {
		t.Error("no *OptionError among the problems")
	}
	var ove *backends.OverrideError
	if !errors.As(err, &ove) || ove.Layer != backends.LayerFlag {
		t.Errorf("OverrideError %+v", ove)
	}
	// Nothing invalid was applied.
	if got := as[*kindOptions](t, r.ProviderOptions.Value); *got != (kindOptions{Image: "kind:v1", Workers: 2}) {
		t.Errorf("kind options = %+v", got)
	}
}

func TestOverrideOnOptionlessEntriesAndBlocks(t *testing.T) {
	reg := registry(t)
	user := decode(t, "user.yaml", "defaults: { cluster: { provider: existing }, engine: compose }\n")
	r := mustResolve(t, backends.Input{User: user}, reg)
	got := messages(t, backends.Override(r, reg, nil, []string{"cluster.x=1", "engine.y=2"}))
	if len(got) != 2 || !strings.Contains(got[0], `provider "existing"`) ||
		!strings.Contains(got[0], "takes no options") ||
		!strings.Contains(got[1], `engine "compose"`) {
		t.Errorf("problems = %q", got)
	}
	// A block no layer set is made from the registry.
	if err := backends.Override(r, reg, nil, []string{"blocks.sometool.results=./out"}); err != nil {
		t.Fatal(err)
	}
	if b := as[*toolBlock](t, r.Blocks["sometool"]); b.Results != "./out" {
		t.Errorf("block = %+v", b)
	}
}

func TestOverrideOnTheVCluster(t *testing.T) {
	type vcOptions struct {
		Exposure string `yaml:"exposure"`
	}
	reg := registry(t)
	if err := reg.AddVCluster(backends.Entry{Name: "vcluster", Options: func() any { return &vcOptions{} }}); err != nil {
		t.Fatal(err)
	}
	project, _ := files(t)
	r := mustResolve(t, backends.Input{Project: project, Flags: &backends.Flags{VCluster: true}}, reg)
	if err := backends.Override(r, reg, nil, []string{"vcluster.exposure=slot"}); err != nil {
		t.Fatal(err)
	}
	if got := as[*vcOptions](t, r.VClusterOptions.Value); got.Exposure != "slot" {
		t.Errorf("vcluster options = %+v", got)
	}
}

func TestOverrideRefusesNil(t *testing.T) {
	if err := backends.Override(nil, backends.NewRegistry(), nil, nil); !errors.Is(err, backends.ErrNoResolved) {
		t.Errorf("nil resolved: %v", err)
	}
	if err := backends.Override(&backends.Resolved{}, nil, nil, nil); !errors.Is(err, backends.ErrNoRegistry) {
		t.Errorf("nil registry: %v", err)
	}
	if err := backends.Override(&backends.Resolved{}, backends.NewRegistry(), nil, nil); err != nil {
		t.Errorf("no overrides: %v", err)
	}
}
