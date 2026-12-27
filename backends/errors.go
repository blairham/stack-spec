// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package backends

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/blairham/stack-spec/internal/strictyaml"
)

// Error is a constant error, so sentinel errors are immutable values.
type Error string

// Error returns the message.
func (e Error) Error() string { return string(e) }

const (
	// ErrNoFS means [Load] was given a nil file system.
	ErrNoFS Error = "backends: nil file system"
	// ErrNoRegistry means [Resolve] or [AddFlags] was given a nil registry.
	ErrNoRegistry Error = "backends: nil registry"
	// ErrNoResolved means [Override] was given a nil resolved backend.
	ErrNoResolved Error = "backends: nil resolved backend"
)

// FileError is a problem at a place in a backends file.
type FileError struct {
	Path     string
	Message  string
	Location Location
}

func (e *FileError) Error() string {
	var b strings.Builder
	if loc := e.Location.String(); loc != "" {
		b.WriteString(loc + ": ")
	}
	if e.Path != "" {
		b.WriteString(e.Path + ": ")
	}
	b.WriteString(e.Message)
	return b.String()
}

// UnknownError is a name that is not registered, or a backend not defined
// in any file. Known lists what is, sorted.
type UnknownError struct {
	Kind Kind
	Name string
	// Layer is where the name was given.
	Layer Layer
	Known []string
}

func (e *UnknownError) Error() string {
	if e.Name == "" {
		return fmt.Sprintf("no %s chosen; registered: %s", e.Kind, knownList(e.Known))
	}
	return fmt.Sprintf("unknown %s %q (from %s); known: %s", e.Kind, e.Name, e.Layer, knownList(e.Known))
}

func knownList(known []string) string {
	if len(known) == 0 {
		return "none"
	}
	return strings.Join(known, ", ")
}

// OptionError is an option a provider or engine rejected: unknown, or of the
// wrong type.
type OptionError struct {
	Kind    Kind
	Name    string
	Option  string
	Message string
	// Location is where the option is in its file; zero for a flag.
	Location Location
}

func (e *OptionError) Error() string {
	msg := fmt.Sprintf("%s %q option %s: %s", e.Kind, e.Name, e.Option, e.Message)
	if loc := e.Location.String(); loc != "" {
		msg = loc + ": " + msg
	}
	return msg
}

// RecordConflictError is a flag that disagrees with how an environment was
// made. Switching backends means recreating the environment; it is never
// done by redirecting a run to another cluster or engine.
type RecordConflictError struct {
	Field    string
	Recorded string
	Given    string
	Layer    Layer
}

func (e *RecordConflictError) Error() string {
	return fmt.Sprintf("%s is %q for this environment, but the %s says %q; recreate the environment to change it",
		e.Field, e.Recorded, e.Layer, e.Given)
}

// FlagConflictError is two flags that cannot both be given.
type FlagConflictError struct {
	First, Second string
}

func (e *FlagConflictError) Error() string {
	return fmt.Sprintf("--%s and --%s cannot both be given", e.First, e.Second)
}

// DuplicateError is a name registered twice, or two registered entries
// defining the same flag.
type DuplicateError struct {
	Kind Kind
	Name string
	// Flag is set when the clash is a flag name.
	Flag string
}

func (e *DuplicateError) Error() string {
	if e.Flag != "" {
		return fmt.Sprintf("flag --%s of %s %q is already defined", e.Flag, e.Kind, e.Name)
	}
	return fmt.Sprintf("%s %q is already registered", e.Kind, e.Name)
}

// ValidationError is every problem [Resolve], [Load] or [Decode] found, in a
// fixed order. Each is one of this package's typed errors.
type ValidationError struct {
	Problems []error
}

func (e *ValidationError) Error() string {
	lines := make([]string, len(e.Problems))
	for i, p := range e.Problems {
		lines[i] = p.Error()
	}
	return strings.Join(lines, "\n")
}

// Unwrap returns the problems, for errors.As.
func (e *ValidationError) Unwrap() []error { return e.Problems }

// fileErrors returns a reader's problems as a sorted [*ValidationError] of
// [*FileError], or nil.
func fileErrors(r *strictyaml.Reader) error {
	if len(r.Problems) == 0 {
		return nil
	}
	ps := slices.Clone(r.Problems)
	slices.SortStableFunc(ps, func(a, b strictyaml.Problem) int {
		return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line),
			cmp.Compare(a.Column, b.Column), cmp.Compare(a.Path, b.Path), cmp.Compare(a.Message, b.Message))
	})
	ps = slices.Compact(ps)
	e := &ValidationError{}
	for _, p := range ps {
		e.Problems = append(e.Problems, &FileError{
			Path: p.Path, Message: p.Message,
			Location: Location{File: p.File, Line: p.Line, Column: p.Column},
		})
	}
	return e
}
