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

type metricsOptions struct {
	Retention string `yaml:"retention"`
	Replicas  int    `yaml:"replicas"`
}

type faultsOptions struct {
	Namespace string `yaml:"namespace"`
}

func addonRegistry(t *testing.T) *backends.Registry {
	t.Helper()
	reg := registry(t)
	for _, err := range []error{
		reg.AddAddon(backends.Entry{Name: "metrics", Options: func() any { return &metricsOptions{} }}),
		reg.AddAddon(backends.Entry{Name: "faults", Options: func() any { return &faultsOptions{} }}),
		reg.AddAddon(backends.Entry{Name: "plain"}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	return reg
}

const addonUser = `defaults:
  engine: k8s
  addons:
    - name: metrics
      options: { retention: 1d, replicas: 1 }
    - name: plain
`

const addonProject = `default: dev
defaults:
  addons:
    - name: faults
      options: { namespace: chaos }
    - name: metrics
      options: { retention: 2d }
backends:
  dev:
    addons:
      - name: plain
        enabled: false
      - name: metrics
        options: { replicas: 3 }
  bare:
    addons:
      - name: faults
        enabled: false
      - name: metrics
        enabled: false
      - name: plain
        enabled: false
`

func names(as []backends.AddonValue) []string {
	out := make([]string, len(as))
	for i, a := range as {
		out[i] = a.Name
	}
	return out
}

func TestAddonsLayer(t *testing.T) {
	reg := addonRegistry(t)
	project := decode(t, "backends.yaml", addonProject)
	user := decode(t, "user/backends.yaml", addonUser)

	r := mustResolve(t, backends.Input{Project: project, User: user}, reg)
	// User defaults come first; project defaults merge metrics in place and
	// append faults; the backend removes plain and merges into metrics.
	if got := names(r.Addons); !reflect.DeepEqual(got, []string{"metrics", "faults"}) {
		t.Fatalf("add-ons = %v", got)
	}
	if got := as[*metricsOptions](t, r.Addons[0].Options); *got != (metricsOptions{Retention: "2d", Replicas: 3}) {
		t.Errorf("metrics options = %+v", got)
	}
	if r.Addons[0].Layer != backends.LayerBackend || r.Addons[0].Backend != "dev" {
		t.Errorf("metrics layer = %q %q", r.Addons[0].Layer, r.Addons[0].Backend)
	}
	if r.Addons[1].Layer != backends.LayerProjectDefaults {
		t.Errorf("faults layer = %q", r.Addons[1].Layer)
	}
	want := map[string]backends.Layer{
		"addons.metrics.retention": backends.LayerProjectDefaults,
		"addons.metrics.replicas":  backends.LayerBackend,
		"addons.faults.namespace":  backends.LayerProjectDefaults,
	}
	for k, l := range want {
		if r.OptionLayers[k] != l {
			t.Errorf("OptionLayers[%s] = %q, want %q", k, r.OptionLayers[k], l)
		}
	}

	// A backend can remove everything, and the removed options' layers go.
	bare := mustResolve(t, backends.Input{Project: project, User: user, Flags: &backends.Flags{Backend: "bare"}}, reg)
	if len(bare.Addons) != 0 {
		t.Errorf("bare add-ons = %v", names(bare.Addons))
	}
	if _, ok := bare.OptionLayers["addons.metrics.retention"]; ok {
		t.Errorf("a removed add-on's option layer stayed: %v", bare.OptionLayers)
	}
}

func TestAddonsReAddedStartFresh(t *testing.T) {
	reg := addonRegistry(t)
	user := decode(t, "user/backends.yaml", `defaults:
  engine: k8s
  addons: [{ name: metrics, options: { retention: 1d } }, { name: plain }]
`)
	project := decode(t, "backends.yaml", `defaults:
  addons: [{ name: metrics, enabled: false }]
backends:
  dev: { addons: [{ name: metrics, options: { replicas: 2 } }] }
`)
	r := mustResolve(t, backends.Input{Project: project, User: user, Flags: &backends.Flags{Backend: "dev"}}, reg)
	if got := names(r.Addons); !reflect.DeepEqual(got, []string{"plain", "metrics"}) {
		t.Fatalf("add-ons = %v", got)
	}
	if got := as[*metricsOptions](t, r.Addons[1].Options); *got != (metricsOptions{Replicas: 2}) {
		t.Errorf("re-added metrics kept removed options: %+v", got)
	}
}

func TestAddonFlags(t *testing.T) {
	reg := addonRegistry(t)
	user := decode(t, "user/backends.yaml", addonUser)
	p := flags.NewNamedParser("tool", flags.Default&^flags.PrintErrors)
	f, err := backends.AddFlags(p, reg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.ParseArgs([]string{"--no-addon", "metrics", "--addon", "faults", "--addon", "plain"}); err != nil {
		t.Fatal(err)
	}
	r := mustResolve(t, backends.Input{User: user, Flags: f}, reg)
	if got := names(r.Addons); !reflect.DeepEqual(got, []string{"plain", "faults"}) {
		t.Fatalf("add-ons = %v", got)
	}
	if r.Addons[0].Layer != backends.LayerFlag || r.Addons[1].Layer != backends.LayerFlag {
		t.Errorf("layers = %q %q", r.Addons[0].Layer, r.Addons[1].Layer)
	}

	_, err = backends.Resolve(backends.Input{User: user, Flags: &backends.Flags{
		Addons: []string{"metrics"}, NoAddons: []string{"metrics"},
	}}, reg)
	var fc *backends.FlagConflictError
	if !errors.As(err, &fc) || !strings.Contains(err.Error(), "--addon metrics and --no-addon metrics") {
		t.Errorf("conflict: %v", err)
	}
}

func TestAddonProblems(t *testing.T) {
	_, err := backends.Decode("backends.yaml", []byte(`defaults:
  addons:
    - { options: {} }
    - { name: metrics }
    - { name: metrics }
    - { name: faults, enabled: false, options: { namespace: x } }
    - { name: -bad }
    - { name: plain, extra: 1 }
backends:
  dev: { addons: { name: metrics } }
`))
	got := messages(t, err)
	want := []string{
		`backends.yaml:3:7: defaults.addons[0]: an add-on needs a name`,
		`backends.yaml:5:7: defaults.addons[2]: add-on "metrics" is listed twice`,
		`backends.yaml:6:48: defaults.addons[3].options: options on a disabled add-on are never used`,
		`backends.yaml:7:15: defaults.addons[4].name: "-bad" is not a valid add-on name: letters, digits, '_', '.' and '-', starting with a letter or digit`,
		`backends.yaml:8:22: defaults.addons[5].extra: unknown field "extra"`,
		`backends.yaml:10:18: backends.dev.addons: must be a list`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	reg := addonRegistry(t)
	f := decode(t, "backends.yaml", `defaults:
  engine: k8s
  addons:
    - { name: nosuch }
    - { name: metrics, options: { retention: 1d, bogus: x } }
    - { name: plain, options: { a: 1 } }
    - { name: gone, enabled: false }
`)
	_, err = backends.Resolve(backends.Input{Project: f, Flags: &backends.Flags{Addons: []string{"nosuch"}}}, reg)
	got = messages(t, err)
	want = []string{
		`unknown add-on "nosuch" (from project defaults); known: faults, metrics, plain`,
		`backends.yaml:5:50: add-on "metrics" option defaults.addons[1].options.bogus: unknown field "bogus"`,
		`backends.yaml:6:31: add-on "plain" option defaults.addons[2].options: takes no options`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	var ue *backends.UnknownError
	var oe *backends.OptionError
	if !errors.As(err, &ue) || ue.Kind != backends.KindAddon || !errors.As(err, &oe) || oe.Location.Line != 5 {
		t.Errorf("typed errors: %+v %+v", ue, oe)
	}
}

func TestAddonOverride(t *testing.T) {
	reg := addonRegistry(t)
	project := decode(t, "backends.yaml", addonProject)
	user := decode(t, "user/backends.yaml", addonUser)
	r := mustResolve(t, backends.Input{Project: project, User: user}, reg)

	err := backends.Override(r, reg,
		[]string{"addons.metrics.retention=7d", "addons.faults.namespace=env"},
		[]string{"addons.faults.namespace=flag"})
	if err != nil {
		t.Fatalf("Override: %v", err)
	}
	if got := as[*metricsOptions](t, r.Addons[0].Options); *got != (metricsOptions{Retention: "7d", Replicas: 3}) {
		t.Errorf("metrics = %+v", got)
	}
	if got := as[*faultsOptions](t, r.Addons[1].Options); got.Namespace != "flag" {
		t.Errorf("faults = %+v", got)
	}
	if r.Addons[0].Layer != backends.LayerEnv || r.Addons[0].Backend != "" || r.Addons[1].Layer != backends.LayerFlag {
		t.Errorf("layers = %+v", r.Addons)
	}
	if r.OptionLayers["addons.metrics.retention"] != backends.LayerEnv {
		t.Errorf("OptionLayers = %v", r.OptionLayers)
	}

	err = backends.Override(r, reg, nil, []string{
		"addons.plain.x=1", "addons.metrics.bogus=1", "addons.metrics", "addons.metrics.replicas=many",
	})
	got := messages(t, err)
	want := []string{
		`flag override "addons.plain.x=1": add-on "plain" is not enabled; enable it with --addon or in the file`,
		`add-on "metrics" option addons.metrics.bogus: unknown field "bogus" (from flag)`,
		`flag override "addons.metrics": want path=value`,
	}
	if len(got) != 4 || !reflect.DeepEqual(got[:3], want) || !strings.Contains(got[3], "addons.metrics.replicas") {
		t.Errorf("problems =\n%s", strings.Join(got, "\n"))
	}
}
