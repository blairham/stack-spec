// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package stack

import (
	"go.yaml.in/yaml/v3"

	"github.com/blairham/stack-spec/internal/strictyaml"
)

// BlockKind names an engine block: the key it sits under in a stack file.
type BlockKind string

// The engine block kinds this version of the model knows. A key that is
// neither a model field nor one of these is a decoding error.
const (
	// Kubernetes holds what only a Kubernetes-native engine can honor.
	Kubernetes BlockKind = "kubernetes"
	// Compose holds what only a compose engine can honor.
	Compose BlockKind = "compose"
)

// BlockKinds returns the known block kinds, in a fixed order.
func BlockKinds() []BlockKind {
	return []BlockKind{Compose, Kubernetes}
}

// Block is an engine block as it appeared in the stack file. Its contents
// belong to the engine that claims its kind: this package keeps them, with
// their location, and decodes them only when asked.
type Block struct {
	raw  *yaml.Node
	kind BlockKind
	path string
	loc  Location
}

// Kind returns the block's kind.
func (b Block) Kind() BlockKind { return b.kind }

// Location returns where the block starts in the stack file.
func (b Block) Location() Location { return b.loc }

// Decode decodes the block strictly into out, a pointer to the claiming
// engine's own type. Every key the type does not define is a problem, and
// every problem is returned in one [*ValidationError] located in the stack
// file, so an engine never silently ignores part of its own block.
func (b Block) Decode(out any) error {
	if b.raw == nil {
		return &ValidationError{Problems: []Problem{{
			Path:     b.path,
			Message:  "the block holds nothing to decode",
			Location: b.loc,
		}}}
	}
	r := strictyaml.NewReader(b.loc.File)
	r.Decode(b.raw, b.path, out)
	return problemsError(r)
}
