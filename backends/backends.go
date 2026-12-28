// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package backends chooses where and how a stack runs: which cluster
// provider, which engine, whether to layer a vcluster, and their options.
//
// Backends live in backends.yaml, never in the stack file: the stack says
// what runs and is the same for everyone, while backends say where, and
// differ by person and environment. There is a project-level file beside the
// stack and a user-level one for personal backends and defaults; the caller
// passes both in, and this package reads nothing else.
//
//	default: local
//	plugins:
//	  cluster/provider/eks: ">= 0.1, < 0.2"
//	defaults:
//	  engine: k8s
//	backends:
//	  local: { cluster: { provider: kind } }
//	  dev:
//	    cluster: { provider: eks, options: { name: dev, region: us-east-1 } }
//	    vcluster: true
//	    addons:
//	      - name: metrics
//	        options: { retention: 2d }
//	    blocks:
//	      sometool: { results: ./out }
//	  shared:
//	    cluster: { provider: existing }
//	    vcluster: { exposure: load-balancer }
//
// vcluster: is true, false, or a mapping of the vcluster layer's options,
// which turns it on; the options are decoded strictly into the type the tool
// registers ([Registry.AddVCluster]).
//
// addons: is a list of add-ons to install on the cluster, each a name, its
// options (decoded strictly into the type the tool registers,
// [Registry.AddAddon]) and enabled, which defaults to true. Lists layer
// rather than replace: lower layers come first, a higher layer naming the
// same add-on merges its options in place, and enabled: false removes it.
//
// plugins: maps a plugin address to a version constraint. The project
// file's entry wins over the user file's, address by address, and
// [Resolved.Plugins] holds the result for the tool's plugin host.
//
// [Resolve] combines, in order of precedence, command-line flags, the chosen
// backend, project defaults, user defaults and the built-in default, and
// records which layer set each value. A tool adds its own settings to a
// backend as a typed, namespaced block under blocks:, decoded strictly into
// the type the tool registers ([Registry.AddBlock]).
package backends

import (
	"fmt"

	"go.yaml.in/yaml/v3"

	"github.com/blairham/stack-spec/internal/strictyaml"
)

// DefaultProvider returns the cluster provider used when no layer names one.
func DefaultProvider() string { return "kind" }

// FileName returns the name of a backends file: backends.yaml.
func FileName() string { return "backends.yaml" }

// keyVCluster is the vcluster key and flag name.
const keyVCluster = "vcluster"

// File is one decoded backends.yaml.
type File struct {
	// Defaults apply under the chosen backend's own values: project
	// defaults above user defaults.
	Defaults Backend
	// Backends are keyed by name.
	Backends map[string]Backend
	// Plugins are version constraints by plugin address. They sit outside
	// the backends because a tool's lock pins one version per address,
	// whichever backend runs.
	Plugins map[string]Plugin
	// Default names the backend used when no flag chooses one.
	Default string
	// name is the file's name, for locating problems found later.
	name string
}

// Backend is a named choice of cluster, engine and options. Every field is
// optional: an unset field falls through to the next layer.
type Backend struct {
	// VCluster layers a vcluster on the cluster. Nil means unset. A
	// `vcluster:` mapping sets it to true and its keys to VClusterOptions.
	VCluster *bool
	// Blocks are tools' own settings, keyed by the tool's block name and
	// decoded strictly by the [BlockDecoder] the tool registered.
	Blocks map[string]Block
	// Engine is the engine's registered name.
	Engine  string
	Cluster ClusterChoice
	// EngineOptions are decoded strictly against the engine's options type.
	EngineOptions Options
	// VClusterOptions are decoded strictly against the options type given
	// to [Registry.AddVCluster].
	VClusterOptions Options
	// Addons are the add-ons this layer adds or removes, in order. Nil means
	// the layer says nothing about add-ons.
	Addons []AddonEntry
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
	raw  *yaml.Node
	path string
	loc  Location
}

// IsSet reports whether the options were given at all.
func (o Options) IsSet() bool { return o.raw != nil }

// Location returns where the options start in the file.
func (o Options) Location() Location { return o.loc }

// Location is a position in a backends file. Line and Column count from
// one; zero means unknown.
type Location struct {
	File   string
	Line   int
	Column int
}

// String formats the location as file:line:column, leaving out what is
// unknown.
func (l Location) String() string {
	switch {
	case l.Line == 0:
		return l.File
	case l.Column == 0:
		return fmt.Sprintf("%s:%d", l.File, l.Line)
	default:
		return fmt.Sprintf("%s:%d:%d", l.File, l.Line, l.Column)
	}
}

// Block is a tool's own block in a backend, as it appeared in the file.
type Block struct {
	raw  *yaml.Node
	name string
	path string
	loc  Location
}

// Name returns the block's name.
func (b Block) Name() string { return b.name }

// Location returns where the block starts in the file.
func (b Block) Location() Location { return b.loc }

// Decode decodes the block strictly into out, a pointer to the tool's type.
// Every key the type does not define is a problem; all of them are returned
// in one [*ValidationError] of located [*FileError] values.
func (b Block) Decode(out any) error {
	if b.raw == nil {
		return &ValidationError{Problems: []error{&FileError{
			Path: b.path, Message: "the block holds nothing to decode", Location: b.loc,
		}}}
	}
	r := strictyaml.NewReader(b.loc.File)
	r.Decode(b.raw, b.path, out)
	return fileErrors(r)
}
