// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package backends_test

import (
	"strings"
	"testing"

	flags "github.com/jessevdk/go-flags"

	"github.com/blairham/stack-spec/backends"
)

type vclusterOptions struct {
	Exposure string `yaml:"exposure" long:"vcluster-exposure"`
	Prefix   string `yaml:"prefix"`
}

func vclusterRegistry(t *testing.T) *backends.Registry {
	t.Helper()
	reg := registry(t)
	if err := reg.AddVCluster(
		backends.Entry{Name: "vcluster", Options: func() any { return &vclusterOptions{} }},
	); err != nil {
		t.Fatal(err)
	}
	return reg
}

const vclusterSrc = `default: plain
defaults:
  engine: k8s
  vcluster: { prefix: vc- }
  cluster: { provider: kind }
backends:
  plain: { vcluster: true }
  exposed: { vcluster: { exposure: slot } }
  off: { vcluster: false }
`

func TestAVClusterMappingTurnsItOnWithOptions(t *testing.T) {
	reg := vclusterRegistry(t)
	f := decode(t, "backends.yaml", vclusterSrc)

	r := mustResolve(t, backends.Input{Project: f, Flags: &backends.Flags{Backend: "exposed"}}, reg)
	if !r.VCluster.Value || r.VCluster.Layer != backends.LayerBackend {
		t.Errorf("VCluster = %+v, want true from the backend", r.VCluster)
	}
	if got := as[*vclusterOptions](
		t,
		r.VClusterOptions.Value,
	); *got != (vclusterOptions{Exposure: "slot", Prefix: "vc-"}) {
		t.Errorf("options = %+v, want the backend's exposure over the defaults' prefix", got)
	}
	if r.OptionLayers["vcluster.exposure"] != backends.LayerBackend ||
		r.OptionLayers["vcluster.prefix"] != backends.LayerProjectDefaults {
		t.Errorf("option layers = %v", r.OptionLayers)
	}

	r = mustResolve(t, backends.Input{Project: f}, reg)
	if got := as[*vclusterOptions](
		t,
		r.VClusterOptions.Value,
	); !r.VCluster.Value ||
		*got != (vclusterOptions{Prefix: "vc-"}) {
		t.Errorf("`vcluster: true` = %+v %+v, want on with the defaults' options", r.VCluster, got)
	}

	r = mustResolve(t, backends.Input{Project: f, Flags: &backends.Flags{Backend: "off"}}, reg)
	if r.VCluster.Value || r.VClusterOptions.Value != nil {
		t.Errorf("`vcluster: false` = %+v %+v, want off with no options", r.VCluster, r.VClusterOptions)
	}
}

func TestVClusterOptionsFromFlags(t *testing.T) {
	reg := vclusterRegistry(t)
	p := flags.NewParser(nil, flags.Default&^flags.PrintErrors)
	fl, err := backends.AddFlags(p, reg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.ParseArgs([]string{"--backend", "plain", "--vcluster-exposure", "load-balancer"}); err != nil {
		t.Fatal(err)
	}
	r := mustResolve(t, backends.Input{Project: decode(t, "backends.yaml", vclusterSrc), Flags: fl}, reg)
	if got := as[*vclusterOptions](
		t,
		r.VClusterOptions.Value,
	); got.Exposure != "load-balancer" ||
		r.VClusterOptions.Layer != backends.LayerFlag {
		t.Errorf("options = %+v at %v, want the flag's exposure", got, r.VClusterOptions.Layer)
	}
}

func TestAVClusterMappingIsNeverIgnored(t *testing.T) {
	// No vcluster options registered: a mapping is reported, not dropped.
	_, err := backends.Resolve(backends.Input{Project: decode(t, "backends.yaml", vclusterSrc)}, registry(t))
	msgs := strings.Join(messages(t, err), "\n")
	if !strings.Contains(msgs, "takes no options") {
		t.Errorf("problems:\n%s\nwant a mapping without registered options reported", msgs)
	}

	// Registered: an unknown key is an error, as for providers.
	bad := decode(
		t,
		"backends.yaml",
		"defaults: { engine: k8s, cluster: { provider: kind }, vcluster: { exposur: slot } }\n",
	)
	_, err = backends.Resolve(backends.Input{Project: bad}, vclusterRegistry(t))
	if msgs := strings.Join(messages(t, err), "\n"); !strings.Contains(msgs, "exposur") {
		t.Errorf("problems:\n%s\nwant the unknown key reported", msgs)
	}
}

func TestAddVClusterNeedsItsName(t *testing.T) {
	if err := backends.NewRegistry().AddVCluster(backends.Entry{Name: "other"}); err == nil {
		t.Error("registered vcluster options under another name")
	}
}
