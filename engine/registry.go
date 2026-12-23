// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package engine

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
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{drivers: map[string]Driver{}}
}

// Register adds a driver. Registering a second driver under a name already
// taken is an error.
func (r *Registry) Register(d Driver) error {
	_ = d
	return errNotImplemented
}

// Driver returns the driver registered under name, or an [*UnknownError]
// listing the registered names.
func (r *Registry) Driver(name string) (Driver, error) {
	_ = name
	return nil, errNotImplemented
}

// Open is Driver(name) followed by Open(options).
func (r *Registry) Open(name string, options any) (Engine, error) {
	_, _ = name, options
	return nil, errNotImplemented
}

// Names returns the registered names, sorted.
func (r *Registry) Names() []string {
	return nil
}
