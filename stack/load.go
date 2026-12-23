// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package stack

import (
	"context"
	"io/fs"
)

// DefaultFiles returns the stack files Load reads when LoadOptions.Files is
// empty, in merge order: stack.yaml, then stack.local.yaml if it exists.
func DefaultFiles() []string {
	return []string{"stack.yaml", "stack.local.yaml"}
}

// LoadOptions says where a stack's files are.
type LoadOptions struct {
	// Root is the project directory. Every path in the stack, including the
	// files below and build contexts and bind sources, is relative to it and
	// cannot leave it.
	Root fs.FS
	// Files are merged in order; a later file overrides an earlier one. The
	// first must exist; later ones are skipped when absent. Empty means
	// [DefaultFiles].
	Files []string
}

// Load reads, strictly decodes and merges a stack's files. Maps merge by
// key; a scalar or list in a later file replaces the earlier one. Load does
// not validate: call [Validate] on the result.
//
// A decoding error is a [*ValidationError] carrying every problem found, located by
// file, line and column.
func Load(ctx context.Context, opts LoadOptions) (*Stack, error) {
	_, _ = ctx, opts
	return nil, errNotImplemented
}

// Decode strictly decodes one stack document. name is used only to locate
// errors.
func Decode(name string, data []byte) (*Stack, error) {
	_, _ = name, data
	return nil, errNotImplemented
}
