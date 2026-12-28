// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"fmt"
	"strings"

	"github.com/blairham/stack-spec/stack"
)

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
	// ErrNilDriver means [Registry.Register] was given a nil driver.
	ErrNilDriver Error = "engine: nil driver"
	// ErrNotKubernetes is what a session of a kind other than
	// [SessionKubernetes] returns from Kubeconfig.
	ErrNotKubernetes Error = "engine: the session is not a Kubernetes cluster"
	// ErrNoName means a driver's Name is empty.
	ErrNoName Error = "engine: driver has no name"
)

// BlockError is an engine block the engine does not claim. Service is empty
// for a stack-level block.
type BlockError struct {
	Engine   string
	Kind     stack.BlockKind
	Service  string
	Location stack.Location
}

func (e *BlockError) Error() string {
	where := "the stack"
	if e.Service != "" {
		where = fmt.Sprintf("service %q", e.Service)
	}
	msg := fmt.Sprintf("engine %q does not honor the %s block of %s", e.Engine, e.Kind, where)
	if loc := e.Location.String(); loc != "" {
		msg = loc + ": " + msg
	}
	return msg
}

// CapabilityError is a feature a stack or an operation needs that the engine
// lacks. Service is the service that needs it, when one does.
type CapabilityError struct {
	Engine  string
	Feature Feature
	Service string
}

func (e *CapabilityError) Error() string {
	if e.Service == "" {
		return fmt.Sprintf("engine %q does not support %s", e.Engine, e.Feature)
	}
	return fmt.Sprintf("engine %q does not support %s, which service %q needs", e.Engine, e.Feature, e.Service)
}

// CheckError is every reason [Engine.Check] refused a stack, in a fixed
// order. Each is a [*BlockError] or a [*CapabilityError].
type CheckError struct {
	Engine   string
	Problems []error
}

func (e *CheckError) Error() string {
	lines := make([]string, 0, len(e.Problems)+1)
	lines = append(lines, fmt.Sprintf("engine %q cannot run this stack:", e.Engine))
	for _, p := range e.Problems {
		lines = append(lines, "  "+p.Error())
	}
	return strings.Join(lines, "\n")
}

// Unwrap returns the problems, for errors.As.
func (e *CheckError) Unwrap() []error { return e.Problems }

// UnknownError is a name that is not registered. Known lists the registered
// names, sorted.
type UnknownError struct {
	Name  string
	Known []string
}

func (e *UnknownError) Error() string {
	if len(e.Known) == 0 {
		return fmt.Sprintf("unknown engine %q: no engines are registered", e.Name)
	}
	return fmt.Sprintf("unknown engine %q: registered engines are %s", e.Name, strings.Join(e.Known, ", "))
}

// DuplicateError is a second driver registered under a name already taken.
type DuplicateError struct {
	Name string
}

func (e *DuplicateError) Error() string {
	return fmt.Sprintf("engine %q is already registered", e.Name)
}
