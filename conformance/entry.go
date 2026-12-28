// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package conformance

import (
	"errors"
	"reflect"
	"slices"
	"strconv"

	flags "github.com/jessevdk/go-flags"

	"github.com/blairham/stack-spec/backends"
)

// Names the entry suite registers beside the entry under test, so a
// resolution has both a provider and an engine.
const (
	peerProvider = "conformance-provider"
	peerEngine   = "conformance-engine"
	unknownKey   = "conformance-unknown-option"
)

// entrySuite carries what the entry checks share.
type entrySuite struct {
	kind backends.Kind
	e    backends.Entry
}

func runEntry(t tester, kind backends.Kind, e backends.Entry) {
	t.Helper()
	if kind != backends.KindProvider && kind != backends.KindEngine {
		t.Fatalf("conformance: Entry kind must be %q or %q, not %q", backends.KindProvider, backends.KindEngine, kind)
		return
	}
	es := &entrySuite{kind: kind, e: e}
	for _, c := range []struct {
		f    func(tester)
		name string
	}{
		{name: "Registers", f: es.registers},
		{name: "FreshOptions", f: es.freshOptions},
		{name: "DecodesEmptyOptions", f: es.decodesEmpty},
		{name: "RefusesUnknownOption", f: es.refusesUnknown},
		{name: "BindsFlags", f: es.bindsFlags},
	} {
		t.Run(c.name, c.f)
	}
}

// registry returns a registry holding the entry and a peer of the other
// kind that takes no options and matches the entry's session kind.
func (es *entrySuite) registry() (*backends.Registry, error) {
	reg := backends.NewRegistry()
	if es.kind == backends.KindProvider {
		peer := backends.Entry{Name: peerEngine}
		if es.e.Session != "" {
			peer.Sessions = []backends.SessionKind{es.e.Session}
		}
		return reg, errors.Join(reg.AddProvider(es.e), reg.AddEngine(peer))
	}
	peer := backends.Entry{Name: peerProvider}
	if len(es.e.Sessions) > 0 && !slices.Contains(es.e.Sessions, backends.SessionKubernetes) {
		peer.Session = es.e.Sessions[0]
	}
	return reg, errors.Join(reg.AddEngine(es.e), reg.AddProvider(peer))
}

// resolve resolves a backends file whose one backend chooses the entry and
// gives it the options written in opts (a YAML flow mapping).
func (es *entrySuite) resolve(reg *backends.Registry, opts string) (*backends.Resolved, error) {
	name := strconv.Quote(es.e.Name)
	src := "backends:\n  b:\n    cluster: { provider: " + name + ", options: " + opts + " }\n    engine: " + peerEngine + "\n"
	if es.kind == backends.KindEngine {
		src = "backends:\n  b:\n    cluster: { provider: " + peerProvider + " }\n    engine: " + name + "\n    engineOptions: " + opts + "\n"
	}
	f, err := backends.Decode(backends.FileName(), []byte(src))
	if err != nil {
		return nil, err
	}
	return backends.Resolve(backends.Input{Project: f, Flags: &backends.Flags{Backend: "b"}}, reg)
}

func (es *entrySuite) chosen(r *backends.Resolved) backends.Value[any] {
	if es.kind == backends.KindEngine {
		return r.EngineOptions
	}
	return r.ProviderOptions
}

func (es *entrySuite) registers(t tester) {
	if _, err := es.registry(); err != nil {
		t.Fatalf("registering %s %q: %v", es.kind, es.e.Name, err)
	}
}

func (es *entrySuite) freshOptions(t tester) {
	if es.e.Options == nil {
		t.Skipf("%s %q takes no options", es.kind, es.e.Name)
		return
	}
	a, b := es.e.Options(), es.e.Options()
	if reflect.ValueOf(a).Pointer() == reflect.ValueOf(b).Pointer() {
		t.Errorf("Options returned the same value twice; each resolution needs its own")
	}
	if reflect.TypeOf(a) != reflect.TypeOf(b) {
		t.Errorf("Options returned a %T, then a %T", a, b)
	}
}

func (es *entrySuite) decodesEmpty(t tester) {
	if es.e.Options == nil {
		t.Skipf("%s %q takes no options", es.kind, es.e.Name)
		return
	}
	reg, err := es.registry()
	if err != nil {
		t.Fatalf("registry: %v", err)
		return
	}
	r, err := es.resolve(reg, "{}")
	if err != nil {
		t.Fatalf("resolving empty options: %v", err)
		return
	}
	got := es.chosen(r).Value
	if want := es.e.Options(); reflect.TypeOf(got) != reflect.TypeOf(want) {
		t.Errorf("resolved options are a %T, want the entry's %T", got, want)
	} else if !reflect.DeepEqual(got, want) {
		t.Errorf("empty options resolved to %+v, want the entry's defaults %+v", got, want)
	}
}

func (es *entrySuite) refusesUnknown(t tester) {
	reg, err := es.registry()
	if err != nil {
		t.Fatalf("registry: %v", err)
		return
	}
	_, err = es.resolve(reg, "{ "+unknownKey+": 1 }")
	var oe *backends.OptionError
	if !errors.As(err, &oe) || oe.Kind != es.kind || oe.Name != es.e.Name {
		t.Errorf("an unknown option = %v, want a *backends.OptionError for %s %q", err, es.kind, es.e.Name)
		return
	}
	if oe.Location.Line == 0 {
		t.Errorf("the refusal %v carries no location", oe)
	}
}

func (es *entrySuite) bindsFlags(t tester) {
	reg, err := es.registry()
	if err != nil {
		t.Fatalf("registry: %v", err)
		return
	}
	p := flags.NewNamedParser("conformance", flags.Default&^flags.PrintErrors)
	if _, err := backends.AddFlags(p, reg); err != nil {
		t.Errorf("AddFlags: %v", err)
	}
}
