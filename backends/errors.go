// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package backends

// Error is a constant error, so sentinel errors are immutable values.
type Error string

// Error returns the message.
func (e Error) Error() string { return string(e) }

const errNotImplemented Error = "backends: not implemented"

// UnknownError is a name that is not registered, or a backend not defined
// in any file. Known lists what is, sorted.
type UnknownError struct {
	Kind Kind
	Name string
	// Layer is where the name was given.
	Layer Layer
	Known []string
}

func (e *UnknownError) Error() string { return errNotImplemented.Error() }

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

func (e *OptionError) Error() string { return errNotImplemented.Error() }

// RecordConflictError is a flag or backend that disagrees with how an
// environment was made. Switching backends means recreating the environment;
// it is never done by redirecting a run to another cluster or engine.
type RecordConflictError struct {
	Field    string
	Recorded string
	Given    string
	Layer    Layer
}

func (e *RecordConflictError) Error() string { return errNotImplemented.Error() }

// ValidationError is every problem [Resolve] or [Load] found, in a fixed order.
type ValidationError struct {
	Problems []error
}

func (e *ValidationError) Error() string { return errNotImplemented.Error() }

// Unwrap returns the problems, for errors.As.
func (e *ValidationError) Unwrap() []error { return e.Problems }
