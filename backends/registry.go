// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package backends

// Kind says what a registered name is.
type Kind string

// The kinds of name a [Registry] holds.
const (
	KindProvider Kind = "provider"
	KindEngine   Kind = "engine"
	KindBlock    Kind = "block"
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
}

// BlockDecoder is a tool's own backend block: its name and the type it
// decodes into.
type BlockDecoder struct {
	// New returns a pointer to a new, zero value of the tool's type.
	New  func() any
	Name string
}

// Registry holds the providers, engines and tool blocks a program ships with.
// The zero value is not usable; call [NewRegistry].
type Registry struct {
	providers map[string]Entry
	engines   map[string]Entry
	blocks    map[string]BlockDecoder
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{
		providers: map[string]Entry{},
		engines:   map[string]Entry{},
		blocks:    map[string]BlockDecoder{},
	}
}

// AddProvider registers a cluster provider. A name already taken is an error.
func (r *Registry) AddProvider(e Entry) error {
	_ = e
	return errNotImplemented
}

// AddEngine registers an engine. A name already taken is an error.
func (r *Registry) AddEngine(e Entry) error {
	_ = e
	return errNotImplemented
}

// AddBlock registers a tool's backend block. A name already taken is an
// error.
func (r *Registry) AddBlock(b BlockDecoder) error {
	_ = b
	return errNotImplemented
}

// Names returns the registered names of one kind, sorted.
func (r *Registry) Names(k Kind) []string {
	_ = k
	return nil
}
