// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package conformance is the suite an engine, or a cluster provider's or
// engine's backends entry, runs against itself from its own tests. Passing it
// is what makes swapping one for another behave the same, not merely compile.
//
// It checks only what the contract promises: services come up, are reachable
// at their endpoints, become ready, and respond to scale, restart, kill, logs
// and exec; with a shell in the image, shell-string commands, files, fsGroup,
// init steps in order and sidecars on the service's network do what the
// model says; and Check refuses before anything runs: a block it does not
// claim, a feature it lacks, and a session of a kind it does not run on (the
// suite hands it a stub of each such kind). The harness's session must be a
// kind the engine runs on. A check whose feature the engine does not offer is
// skipped, never passed. Engines genuinely differ in restart policy, rollout and update
// order, and the suite does not pretend otherwise.
//
//	func TestConformance(t *testing.T) {
//		sess := newTestCluster(t) // the test owns the cluster and its cleanup
//		conformance.Engine(t, conformance.EngineHarness{
//			Driver:  someengine.Driver(),
//			Session: func(context.Context) (engine.Session, error) { return sess, nil },
//			Service: conformance.Service{Image: "example.dev/echo:1", Port: 8080, Exec: []string{"true"}},
//		})
//	}
package conformance

import (
	"context"
	"testing"
	"time"

	"github.com/blairham/stack-spec/backends"
	"github.com/blairham/stack-spec/engine"
)

// EngineHarness is what [Engine] needs from the engine under test.
type EngineHarness struct {
	// Driver makes the engine.
	Driver engine.Driver
	// Options are passed to Driver.Open. Nil uses Driver.Options().
	Options any
	// Session returns a session to a cluster the suite may use and change.
	// The test owns the cluster and cleans it up.
	Session func(ctx context.Context) (engine.Session, error)
	// Service is what the suite runs.
	Service Service
	// Env names the environment the suite creates. Empty means
	// "conformance". It must not exist when the suite starts.
	Env engine.Ref
	// Timeout bounds each wait for a state. Zero means five minutes.
	Timeout time.Duration
	// Poll is how often a wait looks again. Zero means one second.
	Poll time.Duration
}

// Service is the workload the engine suite runs: an image that listens on a
// TCP port and stays up.
type Service struct {
	// Image is pulled as is; the suite never builds.
	Image string
	// Command overrides the image's command when set.
	Command []string
	// Exec is a command that exits zero inside the service, for the exec
	// check. Empty skips that check.
	Exec []string
	// Port is the TCP port the service listens on; readiness probes it.
	Port int
	// Shell says the image has a POSIX /bin/sh with cat, id, sleep and
	// stat (busybox's will do). It turns on the checks of the model's
	// shell commands, files, fsGroup, init steps and sidecars, which run
	// in a second environment and read their evidence through exec.
	Shell bool
	// Probe is a command, run in the same image, that exits zero once
	// something listens on Port at 127.0.0.1, such as
	// ["wget", "-q", "-O", "/dev/null", "http://127.0.0.1:8080/"]. The
	// sidecar check runs the service as a sidecar and probes it from the
	// main container. Empty skips that check.
	Probe []string
}

// Engine runs the engine suite as subtests of t, in order, against one
// environment it brings up and takes down.
func Engine(t *testing.T, h EngineHarness) {
	t.Helper()
	runEngine(stdT{t}, h)
}

// Entry runs the backends-entry suite for a provider's or engine's
// [backends.Entry] as subtests of t: it registers, its options are a fresh
// value each time, they decode strictly from a backends file, an unknown
// option is refused, and its flags bind without clashing with the shared
// ones. kind is [backends.KindProvider] or [backends.KindEngine].
func Entry(t *testing.T, kind backends.Kind, e backends.Entry) {
	t.Helper()
	runEntry(stdT{t}, kind, e)
}

// tester is the part of *testing.T the suites use, so the suites' own tests
// can run them against a recorder and see what they report.
type tester interface {
	Helper()
	Errorf(format string, args ...any)
	Fatalf(format string, args ...any)
	Skipf(format string, args ...any)
	Context() context.Context
	Run(name string, f func(tester)) bool
}

type stdT struct{ *testing.T }

func (s stdT) Run(name string, f func(tester)) bool {
	return s.T.Run(name, func(t *testing.T) { f(stdT{t}) })
}
