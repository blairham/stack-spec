// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package backends_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/blairham/stack-spec/backends"
)

// sessionRegistry adds a docker provider, a docker-only engine and an
// engine that runs on both kinds to the shared registry.
func sessionRegistry(t *testing.T) *backends.Registry {
	t.Helper()
	reg := registry(t)
	for _, err := range []error{
		reg.AddProvider(backends.Entry{Name: "docker", Session: backends.SessionDocker}),
		reg.AddEngine(backends.Entry{Name: "containers", Sessions: []backends.SessionKind{backends.SessionDocker}}),
		reg.AddEngine(backends.Entry{Name: "both", Sessions: []backends.SessionKind{
			backends.SessionKubernetes, backends.SessionDocker,
		}}),
		reg.AddAddon(backends.Entry{Name: "metrics"}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	return reg
}

func TestEngineWithNoCluster(t *testing.T) {
	reg := sessionRegistry(t)
	f := decode(t, "backends.yaml", `default: local
backends:
  local: { engine: containers }
  kube: { engine: k8s }
  either: { engine: both }
`)
	r := mustResolve(t, backends.Input{Project: f}, reg)
	if r.Provider != (backends.Value[string]{Value: "docker", Layer: backends.LayerBuiltIn}) {
		t.Errorf("provider = %+v", r.Provider)
	}
	if r.Session.Value != backends.SessionDocker || r.Session.Layer != backends.LayerBuiltIn {
		t.Errorf("session = %+v", r.Session)
	}

	// Engines that run on Kubernetes keep the built-in kind.
	for _, b := range []string{"kube", "either"} {
		r = mustResolve(t, backends.Input{Project: f, Flags: &backends.Flags{Backend: b}}, reg)
		if r.Provider.Value != backends.DefaultProvider() || r.Session.Value != backends.SessionKubernetes {
			t.Errorf("%s: provider %+v, session %+v", b, r.Provider, r.Session)
		}
	}

	// An engine that runs on both may also run on docker.
	r = mustResolve(t, backends.Input{Project: f, Flags: &backends.Flags{Backend: "either", Cluster: "docker"}}, reg)
	if r.Session.Value != backends.SessionDocker || r.Session.Layer != backends.LayerFlag {
		t.Errorf("either on docker: session %+v", r.Session)
	}
}

func TestNoClusterNeedsOneCandidate(t *testing.T) {
	f := decode(t, "backends.yaml", "defaults: { engine: containers }\n")

	none := backends.NewRegistry()
	if err := errors.Join(
		none.AddProvider(backends.Entry{Name: "kind"}),
		none.AddEngine(backends.Entry{Name: "containers", Sessions: []backends.SessionKind{backends.SessionDocker}}),
	); err != nil {
		t.Fatal(err)
	}
	_, err := backends.Resolve(backends.Input{Project: f}, none)
	var ue *backends.UnknownError
	if !errors.As(err, &ue) || ue.Kind != backends.KindProvider || len(ue.Known) != 0 {
		t.Errorf("no candidate: %v", err)
	}

	two := sessionRegistry(t)
	if err = two.AddProvider(backends.Entry{Name: "remote-docker", Session: backends.SessionDocker}); err != nil {
		t.Fatal(err)
	}
	_, err = backends.Resolve(backends.Input{Project: f}, two)
	if !errors.As(err, &ue) || !reflect.DeepEqual(ue.Known, []string{"docker", "remote-docker"}) {
		t.Errorf("two candidates: %v", err)
	}
	if !strings.Contains(err.Error(), "no provider chosen; registered: docker, remote-docker") {
		t.Errorf("message: %v", err)
	}
}

func TestSessionKindMismatch(t *testing.T) {
	reg := sessionRegistry(t)
	f := decode(t, "backends.yaml", `backends:
  wrong-engine: { cluster: { provider: docker }, engine: k8s }
  wrong-provider: { cluster: { provider: kind }, engine: containers }
  layered: { cluster: { provider: docker }, engine: containers, vcluster: true, addons: [{ name: metrics }] }
`)
	cases := map[string][]string{
		"wrong-engine": {
			`engine "k8s" (from backend) needs kubernetes sessions, but provider "docker" (from backend) makes docker sessions`,
		},
		"wrong-provider": {
			`engine "containers" (from backend) needs docker sessions, but provider "kind" (from backend) makes kubernetes sessions`,
		},
		"layered": {
			`vcluster "vcluster" (from backend) needs kubernetes sessions, but provider "docker" (from backend) makes docker sessions`,
			`add-on "metrics" (from backend) needs kubernetes sessions, but provider "docker" (from backend) makes docker sessions`,
		},
	}
	for b, want := range cases {
		_, err := backends.Resolve(backends.Input{Project: f, Flags: &backends.Flags{Backend: b}}, reg)
		got := messages(t, err)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n%s\nwant\n%s", b, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
		var se *backends.SessionKindError
		if !errors.As(err, &se) || se.Provider == "" || se.Name == "" {
			t.Errorf("%s: not a *SessionKindError: %v", b, err)
		}
	}
}
