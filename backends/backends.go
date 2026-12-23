// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package backends chooses where and how a stack runs: which cluster
// provider, which engine, whether to layer a vcluster, and their options.
//
// Backends live in backends.yaml, never in the stack file: the stack says
// what runs and is the same for everyone, while backends say where, and
// differ by person and environment. There is a project-level file beside the
// stack and a user-level one for personal backends and defaults; the caller
// passes both paths in, and this package reads nothing else.
//
// [Resolve] combines, in order of precedence, command-line flags, the chosen
// backend, project defaults, user defaults and the built-in default, and
// records which layer set each value. A tool adds its own settings to a
// backend as a typed, namespaced block (see [Backend.Blocks]).
package backends

// DefaultProvider returns the cluster provider used when no layer names one.
func DefaultProvider() string { return "kind" }

// FileName returns the name of a backends file: backends.yaml.
func FileName() string { return "backends.yaml" }

// File is one decoded backends.yaml.
type File struct {
	Backends map[string]Backend
	Default  string
	Defaults Backend
}

// Backend is a named choice of cluster, engine and options. Every field is
// optional: an unset field falls through to the next layer.
type Backend struct {
	// VCluster layers a vcluster on the cluster. Nil means unset.
	VCluster *bool
	// Blocks are tools' own settings, keyed by the tool's block name and
	// decoded strictly by the [BlockDecoder] the tool registered.
	Blocks map[string]Block
	// Engine is the engine's registered name.
	Engine  string
	Cluster ClusterChoice
	// EngineOptions are decoded strictly against the engine's options type.
	EngineOptions Options
}

// ClusterChoice chooses a cluster provider and its options.
type ClusterChoice struct {
	// Provider is the cluster provider's registered name.
	Provider string
	// Options are decoded strictly against the provider's options type.
	Options Options
}

// Options are raw options as they appeared in a file, decoded later against
// the registered options type of the provider or engine they belong to.
type Options struct {
	raw any // the decoded YAML node, unexported so the API does not expose a YAML library
	loc Location
}

// IsSet reports whether the options were given at all.
func (o Options) IsSet() bool { return o.raw != nil }

// Location returns where the options start in the file.
func (o Options) Location() Location { return o.loc }

// Location is a position in a backends file.
type Location struct {
	File   string
	Line   int
	Column int
}

// Block is a tool's own block in a backend, as it appeared in the file.
type Block struct {
	name string
	raw  any
	loc  Location
}

// Name returns the block's name.
func (b Block) Name() string { return b.name }

// Location returns where the block starts in the file.
func (b Block) Location() Location { return b.loc }

// Decode decodes the block strictly into out, a pointer to the tool's type.
func (b Block) Decode(out any) error {
	_, _ = b.raw, out
	return errNotImplemented
}
