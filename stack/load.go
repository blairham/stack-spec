// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package stack

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"strings"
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

// Load reads, strictly decodes and merges a stack's files. Load does not
// validate: call [Validate] on the result.
//
// Merging goes by name: services, and within a service its environment,
// secrets, dependsOn and engine blocks, merge key by key. Every other field a
// later file sets replaces the earlier value as a whole, lists and nested
// mappings such as build and readiness included.
//
// Every file is read and decoded even after one fails, and every problem is
// returned in one [*ValidationError], located by file, line and column.
func Load(ctx context.Context, opts LoadOptions) (*Stack, error) {
	if opts.Root == nil {
		return nil, ErrNoRoot
	}
	files := opts.Files
	if len(files) == 0 {
		files = DefaultFiles()
	}
	var (
		merged *Stack
		all    ValidationError
	)
	for i, name := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !fs.ValidPath(name) {
			all.Problems = append(all.Problems, Problem{
				Location: Location{File: name},
				Message:  "the file name must be a path inside the root, without \"..\"",
			})
			continue
		}
		data, err := fs.ReadFile(opts.Root, name)
		if err != nil {
			if i > 0 && errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, err
		}
		s, err := Decode(name, data)
		var ve *ValidationError
		switch {
		case errors.As(err, &ve):
			all.Problems = append(all.Problems, ve.Problems...)
		case err != nil:
			return nil, err
		case merged == nil:
			merged = s
		default:
			merged = merge(merged, s)
		}
	}
	if len(all.Problems) > 0 {
		all.sort()
		return nil, &all
	}
	return merged, nil
}

// merge returns base with over applied, as [Load] documents. Neither input
// is changed.
func merge(base, over *Stack) *Stack {
	out := &Stack{
		Version:  base.Version,
		Name:     base.Name,
		Services: maps.Clone(base.Services),
		Blocks:   mergeMap(base.Blocks, over.Blocks),
		locs:     maps.Clone(base.locs),
	}
	if over.Version != "" {
		out.Version = over.Version
	}
	if over.Name != "" {
		out.Name = over.Name
	}
	if out.Services == nil {
		out.Services = map[string]Service{}
	}
	for name, o := range over.Services {
		b, ok := out.Services[name]
		if !ok {
			out.Services[name] = o
			continue
		}
		out.Services[name] = mergeService(b, o)
	}
	// A path the later file wrote is located there. Positions under a list
	// the later file replaced are dropped, so none points at a stale item.
	for p := range over.locs {
		if strings.HasSuffix(p, "]") {
			continue
		}
		prefix := p + "["
		maps.DeleteFunc(out.locs, func(k string, _ Location) bool { return strings.HasPrefix(k, prefix) })
	}
	if out.locs == nil {
		out.locs = map[string]Location{}
	}
	maps.Copy(out.locs, over.locs)
	return out
}

func mergeService(b, o Service) Service {
	out := b
	setIf(&out.Image, o.Image)
	setPtr(&out.Build, o.Build)
	setSlice(&out.Entrypoint, o.Entrypoint)
	setSlice(&out.Command, o.Command)
	setSlice(&out.Ports, o.Ports)
	setSlice(&out.Volumes, o.Volumes)
	setPtr(&out.Readiness, o.Readiness)
	setPtr(&out.Resources, o.Resources)
	setPtr(&out.Replicas, o.Replicas)
	out.Environment = mergeMap(b.Environment, o.Environment)
	out.Secrets = mergeMap(b.Secrets, o.Secrets)
	out.DependsOn = mergeMap(b.DependsOn, o.DependsOn)
	out.Blocks = mergeMap(b.Blocks, o.Blocks)
	return out
}

func setIf(dst *string, v string) {
	if v != "" {
		*dst = v
	}
}

func setPtr[T any](dst **T, v *T) {
	if v != nil {
		*dst = v
	}
}

// setSlice replaces dst when the later file set the list, even to empty.
func setSlice[T any](dst *[]T, v []T) {
	if v != nil {
		*dst = v
	}
}

func mergeMap[K comparable, V any](base, over map[K]V) map[K]V {
	if base == nil && over == nil {
		return nil
	}
	out := maps.Clone(base)
	if out == nil {
		out = map[K]V{}
	}
	maps.Copy(out, over)
	return out
}
