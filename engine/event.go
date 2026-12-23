// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package engine

import "time"

// Phase is a step of bringing an environment up or down.
type Phase string

// The phases an engine reports.
const (
	PhaseCheck   Phase = "check"
	PhaseBuild   Phase = "build"
	PhaseApply   Phase = "apply"
	PhaseWait    Phase = "wait"
	PhaseRemove  Phase = "remove"
	PhaseDone    Phase = "done"
	PhaseFailure Phase = "failure"
)

// Event is one piece of progress. It carries facts, never advice on what to
// run next, so any front end can present it.
type Event struct {
	Time  time.Time
	Phase Phase
	// Service is empty for an event about the whole environment.
	Service string
	Message string
}

// EventSink receives progress. Engines call it synchronously and in order;
// a slow sink slows the engine.
type EventSink interface {
	Event(e Event)
}

// EventFunc adapts a function to an [EventSink].
type EventFunc func(Event)

// Event calls f(e).
func (f EventFunc) Event(e Event) { f(e) }
