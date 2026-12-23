// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"fmt"
	"slices"
	"sync"
)

// Driver makes engines of one kind. An engine package exports a function
// returning its Driver; a program registers the drivers it ships with:
//
//	reg := engine.NewRegistry()
//	if err := reg.Register(someengine.Driver()); err != nil { ... }
//	eng, err := reg.Open("some-engine", opts)
type Driver interface {
	// Name is the name to register under, such as "compose".
	Name() string
	// Options returns a new, zero options value for this engine: a pointer to
	// a struct the backends package decodes strictly from a backend's engine
	// options and binds to flags. Nil means the engine takes no options.
	Options() any
	// Open makes an engine from options, a value Options returned and the
	// caller filled in (nil when Options returns nil).
	Open(options any) (Engine, error)
}

// Registry holds drivers by name. The zero value is not usable; call
// [NewRegistry]. A Registry is safe for concurrent use.
type Registry struct {
	drivers map[string]Driver
	mu      sync.RWMutex
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{drivers: map[string]Driver{}}
}

// Register adds a driver. A nil driver ([ErrNilDriver]), an empty name
// ([ErrNoName]) and a name already taken (a [*DuplicateError]) are errors.
func (r *Registry) Register(d Driver) error {
	if d == nil {
		return ErrNilDriver
	}
	name := d.Name()
	if name == "" {
		return ErrNoName
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.drivers[name]; ok {
		return &DuplicateError{Name: name}
	}
	r.drivers[name] = d
	return nil
}

// Driver returns the driver registered under name, or an [*UnknownError]
// listing the registered names.
func (r *Registry) Driver(name string) (Driver, error) {
	r.mu.RLock()
	d, ok := r.drivers[name]
	r.mu.RUnlock()
	if !ok {
		return nil, &UnknownError{Name: name, Known: r.Names()}
	}
	return d, nil
}

// Open is Driver(name) followed by Open(options). An engine whose Name
// differs from the name it was opened under is an error, so a backend record
// always names the engine that actually ran.
func (r *Registry) Open(name string, options any) (Engine, error) {
	d, err := r.Driver(name)
	if err != nil {
		return nil, err
	}
	eng, err := d.Open(options)
	if err != nil {
		return nil, fmt.Errorf("engine %q: %w", name, err)
	}
	if eng == nil {
		return nil, fmt.Errorf("engine %q: driver returned no engine", name)
	}
	if got := eng.Name(); got != name {
		return nil, fmt.Errorf("engine %q: driver returned an engine named %q", name, got)
	}
	return eng, nil
}

// Names returns the registered names, sorted.
func (r *Registry) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.drivers))
	for n := range r.drivers {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}
