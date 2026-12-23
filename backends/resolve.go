// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package backends

// Layer is where a resolved value came from.
type Layer string

// The layers, from highest precedence to lowest.
const (
	LayerFlag            Layer = "flag"
	LayerBackend         Layer = "backend"
	LayerProjectDefaults Layer = "project"
	LayerUserDefaults    Layer = "user"
	LayerBuiltIn         Layer = "built-in"
)

// Layers returns the layers in precedence order, highest first.
func Layers() []Layer {
	return []Layer{LayerFlag, LayerBackend, LayerProjectDefaults, LayerUserDefaults, LayerBuiltIn}
}

// Input is everything [Resolve] combines. Every field is optional.
type Input struct {
	// Flags are the values set on the command line.
	Flags *Flags
	// Project is the project's backends.yaml; User is the user's. A backend
	// named in both is the project's.
	Project *File
	User    *File
	// Record is how an existing environment was made. When set, a flag or
	// backend that disagrees with it is a [*RecordConflictError].
	Record *Record
}

// Value is one resolved setting and the layer that set it. For a
// [Backend]-chosen value, Backend names the backend.
type Value[T any] struct {
	Value   T
	Layer   Layer
	Backend string
}

// Resolved is the result of [Resolve]: one plain value per setting. A
// library takes it as is; only a command-line program reads files and flags.
type Resolved struct {
	// Blocks are tools' decoded blocks from the chosen backend, by name.
	Blocks   map[string]any
	Provider Value[string]
	// ProviderOptions is the provider's options value (from [Entry.Options]),
	// filled in from every layer.
	ProviderOptions Value[any]
	Engine          Value[string]
	EngineOptions   Value[any]
	VCluster        Value[bool]
	// Backend is the chosen backend's name, empty when none was chosen.
	Backend string
}

// Record is how an environment was made. A tool keeps it with the
// environment and passes it back in on later runs.
type Record struct {
	Backend  string
	Provider string
	Engine   string
	VCluster bool
}

// Record returns the record of r, to store with the environment it makes.
func (r *Resolved) Record() Record {
	_ = r
	return Record{}
}

// Resolve combines in into one choice and checks it against reg: an unknown
// provider, engine, backend or block is an [*UnknownError] listing the
// registered names, and an option a provider or engine does not define is a
// located error. Every problem is reported, not only the first.
func Resolve(in Input, reg *Registry) (*Resolved, error) {
	_, _ = in, reg
	return nil, errNotImplemented
}
