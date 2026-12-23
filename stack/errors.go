// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package stack

import "fmt"

// Location is a position in a stack file. Line and Column count from one;
// zero means unknown.
type Location struct {
	File   string
	Line   int
	Column int
}

// String formats the location as file:line:column.
func (l Location) String() string {
	return fmt.Sprintf("%s:%d:%d", l.File, l.Line, l.Column)
}

// Problem is one thing wrong with a stack.
type Problem struct {
	// Path is the field path, such as "services.web.ports[0].container".
	Path string
	// Message says what is wrong, without advice on what to run.
	Message string
	// Location is where in the files the problem is.
	Location Location
}

// String formats the problem as "file:line:column: path: message".
func (p Problem) String() string {
	return fmt.Sprintf("%s: %s: %s", p.Location, p.Path, p.Message)
}

// ValidationError is every problem decoding or validation found, sorted by file,
// line, column and path, so the same input always gives the same output.
type ValidationError struct {
	Problems []Problem
}

// Error joins the problems, one per line.
func (e *ValidationError) Error() string {
	_ = e
	return errNotImplemented.Error()
}

// Error is a constant error, so sentinel errors are immutable values.
type Error string

// Error returns the message.
func (e Error) Error() string { return string(e) }

const errNotImplemented Error = "stack: not implemented"
