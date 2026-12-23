// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package conformance is the suite an engine, or a cluster provider's
// backends entry, runs against itself from its own tests. Passing it is what
// makes swapping one for another behave the same, not merely compile.
//
// It checks only what the contract promises: services come up, are reachable
// at their endpoints, become ready, and respond to scale, restart, kill, logs
// and exec. A check whose feature the engine does not offer is skipped, never
// passed. Engines genuinely differ in restart policy, rollout and update
// order, and the suite does not pretend otherwise.
//
//	func TestConformance(t *testing.T) {
//		conformance.Engine(t, conformance.EngineHarness{
//			Driver:  someengine.Driver(),
//			Session: newTestSession,
//		})
//	}
package conformance

import (
	"testing"

	"github.com/blairham/stack-spec/backends"
	"github.com/blairham/stack-spec/engine"
)

// EngineHarness is what [Engine] needs from the engine under test.
type EngineHarness struct {
	// Driver makes the engine.
	Driver engine.Driver
	// Options are passed to Driver.Open. Nil uses a zero options value.
	Options any
	// Session returns a session to a cluster the suite may use and change.
	// The harness owns the cluster and cleans it up, through t.Cleanup.
	Session func(t *testing.T) engine.Session
}

// Engine runs the engine suite as subtests of t.
func Engine(t *testing.T, h EngineHarness) {
	t.Helper()
	_ = h
	t.Skip("conformance: the engine suite is not implemented yet")
}

// Entry runs the backends-entry suite for a provider's or engine's
// [backends.Entry] as subtests of t: its options type decodes strictly,
// rejects an unknown option, and binds to flags without clashing with the
// shared ones.
func Entry(t *testing.T, kind backends.Kind, e backends.Entry) {
	t.Helper()
	_, _ = kind, e
	t.Skip("conformance: the entry suite is not implemented yet")
}
