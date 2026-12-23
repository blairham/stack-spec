// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package engine

import "github.com/blairham/stack-spec/stack"

// Error is a constant error, so sentinel errors are immutable values.
type Error string

// Error returns the message.
func (e Error) Error() string { return string(e) }

const (
	// ErrNotFound means the environment or service does not exist.
	ErrNotFound Error = "engine: not found"
	// ErrWrongCluster means the environment was made on another cluster than
	// the session's.
	ErrWrongCluster Error = "engine: environment belongs to another cluster"

	errNotImplemented Error = "engine: not implemented"
)

// BlockError is an engine block the engine does not claim.
type BlockError struct {
	Engine string
	Kind   stack.BlockKind
	// Service is empty for a stack-level block.
	Service  string
	Location stack.Location
}

func (e *BlockError) Error() string { return errNotImplemented.Error() }

// CapabilityError is a feature a stack or an operation needs that the engine
// lacks.
type CapabilityError struct {
	Engine  string
	Feature Feature
	// Service is the service that needs it, when one does.
	Service string
}

func (e *CapabilityError) Error() string { return errNotImplemented.Error() }

// CheckError is every reason [Engine.Check] refused a stack, in a fixed
// order. Each is a [*BlockError] or a [*CapabilityError].
type CheckError struct {
	Engine   string
	Problems []error
}

func (e *CheckError) Error() string { return errNotImplemented.Error() }

// Unwrap returns the problems, for errors.As.
func (e *CheckError) Unwrap() []error { return e.Problems }

// UnknownError is a name that is not registered. Known lists the registered
// names, sorted.
type UnknownError struct {
	Name  string
	Known []string
}

func (e *UnknownError) Error() string { return errNotImplemented.Error() }
