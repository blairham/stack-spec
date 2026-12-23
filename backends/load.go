// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package backends

import (
	"context"
	"io/fs"
)

// Load strictly decodes one backends file. A file that does not exist is not
// an error: Load returns an empty File, because both the project and the user
// file are optional. Any other problem is returned with every error found,
// located by file, line and column.
func Load(ctx context.Context, fsys fs.FS, name string) (*File, error) {
	_, _, _ = ctx, fsys, name
	return nil, errNotImplemented
}

// Decode strictly decodes one backends document. name is used only to
// locate errors.
func Decode(name string, data []byte) (*File, error) {
	_, _ = name, data
	return nil, errNotImplemented
}
