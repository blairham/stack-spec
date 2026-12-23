// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package stack

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// Location is a position in a stack file. Line and Column count from one;
// zero means unknown.
type Location struct {
	File   string
	Line   int
	Column int
}

// String formats the location as file:line:column, leaving out what is
// unknown.
func (l Location) String() string {
	switch {
	case l.Line == 0:
		return l.File
	case l.Column == 0:
		return fmt.Sprintf("%s:%d", l.File, l.Line)
	default:
		return fmt.Sprintf("%s:%d:%d", l.File, l.Line, l.Column)
	}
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

// String formats the problem as "file:line:column: path: message", leaving
// out an empty location or path.
func (p Problem) String() string {
	var b strings.Builder
	if loc := p.Location.String(); loc != "" {
		b.WriteString(loc)
		b.WriteString(": ")
	}
	if p.Path != "" {
		b.WriteString(p.Path)
		b.WriteString(": ")
	}
	b.WriteString(p.Message)
	return b.String()
}

// ValidationError is every problem decoding or validation found, sorted by file,
// line, column and path, so the same input always gives the same output.
type ValidationError struct {
	Problems []Problem
}

// Error joins the problems, one per line.
func (e *ValidationError) Error() string {
	lines := make([]string, len(e.Problems))
	for i, p := range e.Problems {
		lines[i] = p.String()
	}
	return strings.Join(lines, "\n")
}

func (e *ValidationError) sort() {
	slices.SortStableFunc(e.Problems, func(a, b Problem) int {
		return cmp.Or(
			cmp.Compare(a.Location.File, b.Location.File),
			cmp.Compare(a.Location.Line, b.Location.Line),
			cmp.Compare(a.Location.Column, b.Location.Column),
			cmp.Compare(a.Path, b.Path),
			cmp.Compare(a.Message, b.Message),
		)
	})
	e.Problems = slices.Compact(e.Problems)
}

// Error is a constant error, so sentinel errors are immutable values.
type Error string

// Error returns the message.
func (e Error) Error() string { return string(e) }

// ErrNoRoot means [LoadOptions.Root] was not set.
const ErrNoRoot Error = "stack: LoadOptions.Root is nil"
