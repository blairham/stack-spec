// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package backends

import (
	"context"
	"errors"
	"io/fs"

	"go.yaml.in/yaml/v3"

	"github.com/blairham/stack-spec/internal/strictyaml"
)

// Load strictly decodes one backends file. A file that does not exist is not
// an error: Load returns an empty File, because both the project and the user
// file are optional. Any other problem is returned with every error found,
// located by file, line and column.
func Load(ctx context.Context, fsys fs.FS, name string) (*File, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if fsys == nil {
		return nil, ErrNoFS
	}
	if !fs.ValidPath(name) {
		return nil, &ValidationError{Problems: []error{&FileError{
			Location: Location{File: name},
			Message:  "the file name must be a path inside the file system, without \"..\"",
		}}}
	}
	data, err := fs.ReadFile(fsys, name)
	if errors.Is(err, fs.ErrNotExist) {
		return &File{name: name}, nil
	}
	if err != nil {
		return nil, err
	}
	return Decode(name, data)
}

// Decode strictly decodes one backends document. name is used only to
// locate errors. An empty document is an empty File.
func Decode(name string, data []byte) (*File, error) {
	r := strictyaml.NewReader(name)
	f := &File{name: name}
	if root := r.Parse(data); root != nil {
		r.Mapping(root, "", map[string]strictyaml.Field{
			"default":  func(v *yaml.Node, p string) { f.Default = r.String(v, p) },
			"plugins":  func(v *yaml.Node, p string) { f.Plugins = decodePlugins(r, v, p) },
			"defaults": func(v *yaml.Node, p string) { f.Defaults = decodeBackend(r, v, p) },
			"backends": func(v *yaml.Node, p string) {
				f.Backends = map[string]Backend{}
				r.Entries(v, p, func(key string, k, bv *yaml.Node, bp string) {
					if !isName(key) {
						r.Errorf(
							k,
							bp,
							"%q is not a valid backend name: letters, digits, '_', '.' and '-', starting with a letter or digit",
							key,
						)
					}
					f.Backends[key] = decodeBackend(r, bv, bp)
				})
			},
		})
	}
	if err := fileErrors(r); err != nil {
		return nil, err
	}
	return f, nil
}

func decodeBackend(r *strictyaml.Reader, n *yaml.Node, path string) Backend {
	var b Backend
	options := func(v *yaml.Node, p string) Options {
		if v.Kind != yaml.MappingNode {
			r.Errorf(v, p, "must be a mapping")
			return Options{}
		}
		return Options{raw: v, path: p, loc: Location{File: r.File, Line: v.Line, Column: v.Column}}
	}
	r.Mapping(n, path, map[string]strictyaml.Field{
		"cluster": func(v *yaml.Node, p string) {
			r.Mapping(v, p, map[string]strictyaml.Field{
				"provider": func(v *yaml.Node, p string) { b.Cluster.Provider = r.String(v, p) },
				"options":  func(v *yaml.Node, p string) { b.Cluster.Options = options(v, p) },
			})
			if b.Cluster.Options.IsSet() && b.Cluster.Provider == "" {
				r.Errorf(
					b.Cluster.Options.raw,
					b.Cluster.Options.path,
					"options need a provider in the same cluster block, so they never apply to another provider",
				)
			}
		},
		"engine":        func(v *yaml.Node, p string) { b.Engine = r.String(v, p) },
		"engineOptions": func(v *yaml.Node, p string) { b.EngineOptions = options(v, p) },
		keyVCluster: func(v *yaml.Node, p string) {
			if v.Kind == yaml.MappingNode {
				on := true
				b.VCluster, b.VClusterOptions = &on, options(v, p)
				return
			}
			on := r.Bool(v, p)
			b.VCluster = &on
		},
		sectionAddons: func(v *yaml.Node, p string) { b.Addons = decodeAddons(r, v, p, options) },
		"blocks": func(v *yaml.Node, p string) {
			b.Blocks = map[string]Block{}
			r.Entries(v, p, func(key string, _, bv *yaml.Node, bp string) {
				if bv.Kind != yaml.MappingNode {
					r.Errorf(bv, bp, "must be a mapping")
					return
				}
				b.Blocks[key] = Block{
					raw: bv, name: key, path: bp,
					loc: Location{File: r.File, Line: bv.Line, Column: bv.Column},
				}
			})
		},
	})
	if b.EngineOptions.IsSet() && b.Engine == "" {
		r.Errorf(
			b.EngineOptions.raw,
			b.EngineOptions.path,
			"engineOptions need an engine in the same block, so they never apply to another engine",
		)
	}
	return b
}

func isName(s string) bool {
	if s == "" || !isAlnum(rune(s[0])) {
		return false
	}
	for _, c := range s {
		if !isAlnum(c) && c != '_' && c != '.' && c != '-' {
			return false
		}
	}
	return true
}

func isAlnum(c rune) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}
