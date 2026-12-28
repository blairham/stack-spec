// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package backends

import (
	"fmt"
	"reflect"
	"slices"
	"sync"
)

// Kind says what a name is.
type Kind string

// The kinds of name.
const (
	KindProvider Kind = "provider"
	KindEngine   Kind = "engine"
	KindBlock    Kind = "block"
	KindBackend  Kind = "backend"
	// KindVCluster is the vcluster layer's options, registered with
	// [Registry.AddVCluster].
	KindVCluster Kind = "vcluster"
	// KindAddon is an add-on installed on the cluster, registered with
	// [Registry.AddAddon].
	KindAddon Kind = "add-on"
)

// Entry describes a cluster provider or an engine to the backends package:
// its name and the shape of its options. It is all this package needs, so it
// imports neither the engine nor any cluster library.
type Entry struct {
	// Options returns a new, zero options value: a pointer to a struct with
	// `yaml` tags, decoded strictly from a backend, and `long` tags, bound to
	// flags by [AddFlags]. Nil means no options.
	Options func() any
	Name    string
	// Session is, for a provider, the kind of session it makes. Empty
	// means [SessionKubernetes].
	Session SessionKind
	// Sessions are, for an engine, the kinds of session it runs on. Empty
	// means [SessionKubernetes] alone. An engine that does not run on
	// Kubernetes needs no cluster: in a backend ([Resolve]).
	Sessions []SessionKind
}

// BlockDecoder is a tool's own backend block: its name and the type it
// decodes into.
type BlockDecoder struct {
	// New returns a pointer to a new, zero value of the tool's struct type.
	New  func() any
	Name string
}

// Registry holds the providers, engines and tool blocks a program ships with.
// The zero value is not usable; call [NewRegistry]. A Registry is safe for
// concurrent use.
type Registry struct {
	entries map[Kind]map[string]Entry
	mu      sync.RWMutex
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{entries: map[Kind]map[string]Entry{
		KindProvider: {},
		KindEngine:   {},
		KindBlock:    {},
		KindVCluster: {},
		KindAddon:    {},
	}}
}

// AddVCluster registers the options of the vcluster layer, so a backend's
// `vcluster:` may be a mapping of them as well as true or false. e.Name
// must be "vcluster". Without it, a mapping is reported as taking no
// options.
func (r *Registry) AddVCluster(e Entry) error {
	if e.Name != keyVCluster {
		return fmt.Errorf("vcluster options registered as %q, want %q", e.Name, keyVCluster)
	}
	return r.add(KindVCluster, e)
}

// AddProvider registers a cluster provider. An empty name, a name already
// taken, and an Options function that does not return a pointer to a struct
// are errors.
func (r *Registry) AddProvider(e Entry) error { return r.add(KindProvider, e) }

// AddEngine registers an engine, with the same rules as [Registry.AddProvider].
func (r *Registry) AddEngine(e Entry) error { return r.add(KindEngine, e) }

// AddAddon registers an add-on a backend may list under addons:, with the
// same rules as [Registry.AddProvider].
func (r *Registry) AddAddon(e Entry) error { return r.add(KindAddon, e) }

// AddBlock registers a tool's backend block, with the same rules.
func (r *Registry) AddBlock(b BlockDecoder) error {
	if b.New == nil {
		return fmt.Errorf("block %q: New is nil", b.Name)
	}
	return r.add(KindBlock, Entry{Name: b.Name, Options: b.New})
}

func (r *Registry) add(k Kind, e Entry) error {
	if e.Name == "" {
		return fmt.Errorf("%s with no name", k)
	}
	if e.Options != nil {
		v := e.Options()
		rv := reflect.ValueOf(v)
		if rv.Kind() != reflect.Pointer || rv.IsNil() || rv.Elem().Kind() != reflect.Struct {
			return fmt.Errorf("%s %q: options must be a pointer to a struct, not %T", k, e.Name, v)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.entries[k][e.Name]; ok {
		return &DuplicateError{Kind: k, Name: e.Name}
	}
	r.entries[k][e.Name] = e
	return nil
}

func (r *Registry) entry(k Kind, name string) (Entry, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.entries[k][name]
	return e, ok
}

// Names returns the registered names of one kind, sorted.
func (r *Registry) Names(k Kind) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.entries[k]))
	for n := range r.entries[k] {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}
