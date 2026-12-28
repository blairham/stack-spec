// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package engine is the contract every engine implements: bringing a
// [stack.Stack] up on a cluster, taking it down, reporting on it, and
// operating on its running services.
//
// An engine is told which cluster to use through a [Session]; it never picks
// a cluster itself. It reports what it can do as typed [Capabilities], and
// [Engine.Check] refuses, before anything runs, a stack that needs something
// it cannot do, including an engine block it does not claim.
//
// Engines are registered in a [Registry], in the style of database/sql
// drivers, except that a registry is a value the caller creates rather than a
// package-level global.
package engine

import (
	"context"
	"io"

	"github.com/blairham/stack-spec/stack"
)

// Engine runs stacks. Every method is safe for concurrent use and honors
// ctx cancellation; none prints, exits or reads the environment.
type Engine interface {
	// Name is the name the engine is registered under.
	Name() string

	// Capabilities reports what the engine can do.
	Capabilities() Capabilities

	// Check reports, without changing anything, whether the engine can run s
	// on the session's cluster. It returns a [*CheckError] listing every
	// reason it cannot: an engine block it does not claim (a [*BlockError])
	// or a capability it lacks (a [*CapabilityError]).
	// [CheckStack] does the part every engine shares. A session of a kind
	// the engine does not run on is a [*SessionKindError] ([CheckSession]).
	Check(ctx context.Context, s *stack.Stack, sess Session) error

	// Up brings s up as the environment ref, creating or updating it, and
	// returns once every service has met its readiness condition. Up runs
	// Check first and changes nothing when Check fails.
	Up(ctx context.Context, s *stack.Stack, sess Session, ref Ref, opts UpOptions) (*Environment, error)

	// Down removes the environment and everything the engine created for it.
	// Removing an environment that does not exist is not an error.
	Down(ctx context.Context, sess Session, ref Ref, opts DownOptions) error

	// Status reports the environment's services and their state. It never
	// creates anything; a missing environment is [ErrNotFound].
	Status(ctx context.Context, sess Session, ref Ref) (*Status, error)

	// Describe reports how the engine mapped the stack: what it created for
	// each service, in the engine's own terms.
	Describe(ctx context.Context, sess Session, ref Ref) (*Description, error)

	// Endpoints reports where each service's ports can be reached.
	Endpoints(ctx context.Context, sess Session, ref Ref) ([]Endpoint, error)

	// Services operates on the running services of an environment.
	Services
}

// Services are the operations on running services. An engine that lacks the
// capability for an operation returns a [*CapabilityError] from it.
type Services interface {
	// Scale sets the number of replicas of a service.
	Scale(ctx context.Context, sess Session, svc ServiceRef, replicas int) error
	// Restart restarts every replica of a service.
	Restart(ctx context.Context, sess Session, svc ServiceRef) error
	// Kill stops replicas abruptly, as a crash would, and lets the engine's
	// restart behavior take over.
	Kill(ctx context.Context, sess Session, svc ServiceRef, opts KillOptions) error
	// Logs writes a service's logs to w until they end, or until ctx is done
	// when following.
	Logs(ctx context.Context, sess Session, svc ServiceRef, opts LogOptions, w io.Writer) error
	// Exec runs a command in one replica of a service.
	Exec(ctx context.Context, sess Session, svc ServiceRef, req ExecRequest) (*ExecResult, error)
	// Ready reports whether a service currently meets its readiness condition.
	Ready(ctx context.Context, sess Session, svc ServiceRef) (bool, error)
}

// Ref names an environment: one running copy of a stack.
type Ref struct {
	// Name is unique per cluster for one engine.
	Name string
	// Owner distinguishes environments of the same name by different people
	// sharing a cluster. Optional.
	Owner string
}

// ServiceRef names one service of an environment.
type ServiceRef struct {
	Env     Ref
	Service string
}

// UpOptions tune [Engine.Up].
type UpOptions struct {
	// Events receives progress. Nil discards it.
	Events EventSink
}

// DownOptions tune [Engine.Down].
type DownOptions struct {
	// Events receives progress. Nil discards it.
	Events EventSink
	// KeepVolumes leaves named volumes in place.
	KeepVolumes bool
}

// KillOptions tune [Services.Kill].
type KillOptions struct {
	// Replica selects one replica by index; nil kills every replica.
	Replica *int
}

// LogOptions tune [Services.Logs].
type LogOptions struct {
	// Replica selects one replica by index; nil interleaves all of them.
	Replica *int
	// Tail limits output to the last lines; zero means all.
	Tail   int
	Follow bool
}

// ExecRequest is a command to run in a service.
type ExecRequest struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	// Replica selects one replica by index; nil picks any ready one.
	Replica *int
	Command []string
}

// ExecResult is how a command ended.
type ExecResult struct {
	ExitCode int
}

// Environment is what [Engine.Up] produced.
type Environment struct {
	Ref Ref
	// Engine is the name of the engine that made it.
	Engine string
	// Cluster is the cluster it runs on.
	Cluster Cluster
	// Endpoints are where its services can be reached.
	Endpoints []Endpoint
}

// State is a service's state.
type State string

// The service states.
const (
	StatePending  State = "pending"
	StateRunning  State = "running"
	StateReady    State = "ready"
	StateFailed   State = "failed"
	StateComplete State = "completed"
)

// Status is an environment's state, service by service, sorted by name.
type Status struct {
	Ref      Ref
	Services []ServiceStatus
}

// ServiceStatus is one service's state.
type ServiceStatus struct {
	Name  string
	State State
	// Message explains a failed or pending state, without advice.
	Message  string
	Replicas int
	Ready    int
}

// Description is how the engine mapped each service, in its own terms.
type Description struct {
	Ref      Ref
	Services []ServiceDescription
}

// ServiceDescription lists what an engine created for one service, such as
// "Deployment/web" or "container web-1".
type ServiceDescription struct {
	Name    string
	Objects []string
}

// Endpoint is where one port of a service can be reached.
type Endpoint struct {
	Service string
	URL     string
	Port    stack.Port
}
