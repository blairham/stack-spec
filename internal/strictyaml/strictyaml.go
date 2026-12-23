// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package strictyaml reads YAML strictly and completely: it walks the parsed
// node tree itself, so an unknown or duplicate key, a value of the wrong kind,
// and every other problem is reported with its file, line and column, and
// reading goes on after a problem instead of stopping at the first.
//
// Anchors, aliases and merge keys are refused: a stack or backends file is
// read by several tools, and each must see exactly what is written.
package strictyaml

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// Problem is one located problem.
type Problem struct {
	File    string
	Path    string
	Message string
	Line    int
	Column  int
}

// Pos is a position in a file.
type Pos struct {
	Line   int
	Column int
}

// Reader collects problems and the position of every path it reads.
type Reader struct {
	Locs     map[string]Pos
	File     string
	Problems []Problem
}

// NewReader returns a reader for one file.
func NewReader(file string) *Reader {
	return &Reader{File: file, Locs: map[string]Pos{}}
}

// Join appends a key to a path.
func Join(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

// Index appends a list index to a path.
func Index(path string, i int) string {
	return fmt.Sprintf("%s[%d]", path, i)
}

// Errorf records a problem at n.
func (r *Reader) Errorf(n *yaml.Node, path, format string, args ...any) {
	p := Problem{File: r.File, Path: path, Message: fmt.Sprintf(format, args...)}
	if n != nil {
		p.Line, p.Column = n.Line, n.Column
	}
	r.Problems = append(r.Problems, p)
}

func (r *Reader) mark(n *yaml.Node, path string) {
	r.Locs[path] = Pos{Line: n.Line, Column: n.Column}
}

// Parse parses one YAML document. It returns the document's root node, or nil
// with the problems found when the input is not exactly one document, or uses
// anchors, aliases or merge keys. An empty input gives a nil root and no
// problem.
func (r *Reader) Parse(data []byte) *yaml.Node {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		r.syntax(err)
		return nil
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); err == nil {
		r.Errorf(&extra, "", "a file holds one document; found a second")
		return nil
	} else if !errors.Is(err, io.EOF) {
		r.syntax(err)
		return nil
	}
	if len(doc.Content) == 0 {
		return nil
	}
	root := doc.Content[0]
	before := len(r.Problems)
	r.refuseAliases(root, "")
	if len(r.Problems) > before {
		return nil
	}
	r.mark(root, "")
	return root
}

// syntax records a parse error, located when the parser said where.
func (r *Reader) syntax(err error) {
	msg := err.Error()
	p := Problem{File: r.File, Message: msg}
	if rest, ok := strings.CutPrefix(msg, "yaml: line "); ok {
		if num, text, ok := strings.Cut(rest, ": "); ok {
			if line, err := strconv.Atoi(num); err == nil {
				p.Line, p.Message = line, text
			}
		}
	}
	r.Problems = append(r.Problems, p)
}

func (r *Reader) refuseAliases(n *yaml.Node, path string) {
	switch {
	case n.Kind == yaml.AliasNode:
		r.Errorf(n, path, "aliases are not supported")
		return
	case n.Anchor != "":
		r.Errorf(n, path, "anchors are not supported")
	}
	if n.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Tag == "!!merge" {
				r.Errorf(n.Content[i], path, "merge keys are not supported")
			}
		}
	}
	for _, c := range n.Content {
		r.refuseAliases(c, path)
	}
}

// Field is a handler for one known key of a mapping.
type Field func(v *yaml.Node, path string)

// Mapping reads n as a mapping with a fixed set of keys. An unknown key, a
// duplicate key and a non-mapping value are problems. Handlers run in
// document order. It reports whether n was a mapping.
func (r *Reader) Mapping(n *yaml.Node, path string, fields map[string]Field) bool {
	return r.Entries(n, path, func(key string, k, v *yaml.Node, p string) {
		f, ok := fields[key]
		if !ok {
			r.Errorf(k, p, "unknown field %q", key)
			return
		}
		f(v, p)
	})
}

// Entries reads n as a mapping with free-form string keys, calling fn for
// each entry in document order. A duplicate or non-string key and a
// non-mapping value are problems. It reports whether n was a mapping.
func (r *Reader) Entries(n *yaml.Node, path string, fn func(key string, k, v *yaml.Node, path string)) bool {
	if n.Kind != yaml.MappingNode {
		r.Errorf(n, path, "must be a mapping")
		return false
	}
	seen := map[string]bool{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		if k.Kind != yaml.ScalarNode || k.Tag == "!!null" {
			r.Errorf(k, path, "keys must be strings")
			continue
		}
		p := Join(path, k.Value)
		if seen[k.Value] {
			r.Errorf(k, p, "duplicate key %q", k.Value)
			continue
		}
		seen[k.Value] = true
		r.mark(k, p)
		fn(k.Value, k, v, p)
	}
	return true
}

// Sequence reads n as a sequence, calling fn for each item.
func (r *Reader) Sequence(n *yaml.Node, path string, fn func(i int, v *yaml.Node, path string)) bool {
	if n.Kind != yaml.SequenceNode {
		r.Errorf(n, path, "must be a list")
		return false
	}
	for i, v := range n.Content {
		p := Index(path, i)
		r.mark(v, p)
		fn(i, v, p)
	}
	return true
}

func isScalar(n *yaml.Node) bool {
	return n.Kind == yaml.ScalarNode && n.Tag != "!!null"
}

// String reads a scalar as text. Any non-null scalar is accepted, so
// `image: postgres:17` and `tag: 17` both read as written.
func (r *Reader) String(n *yaml.Node, path string) string {
	if !isScalar(n) {
		r.Errorf(n, path, "must be a string")
		return ""
	}
	return n.Value
}

// Int reads an integer that fits in 32 bits: every integer in these files is
// a port, a count or a replica number, and a bound that is the same on every
// platform keeps a file valid everywhere it is valid anywhere.
func (r *Reader) Int(n *yaml.Node, path string) int {
	if !isScalar(n) || n.Tag != "!!int" {
		r.Errorf(n, path, "must be an integer")
		return 0
	}
	v, err := strconv.ParseInt(n.Value, 0, 32)
	if err != nil {
		r.Errorf(n, path, "must be an integer between -2147483648 and 2147483647")
		return 0
	}
	return int(v)
}

// Bool reads true or false.
func (r *Reader) Bool(n *yaml.Node, path string) bool {
	if !isScalar(n) || n.Tag != "!!bool" {
		r.Errorf(n, path, "must be true or false")
		return false
	}
	var b bool
	if err := n.Decode(&b); err != nil {
		r.Errorf(n, path, "must be true or false")
	}
	return b
}

// Duration reads a Go duration such as "5s" or "1m30s".
func (r *Reader) Duration(n *yaml.Node, path string) time.Duration {
	if !isScalar(n) {
		r.Errorf(n, path, "must be a duration such as \"5s\"")
		return 0
	}
	d, err := time.ParseDuration(n.Value)
	if err != nil {
		r.Errorf(n, path, "must be a duration such as \"5s\"")
		return 0
	}
	return d
}

// Strings reads a list of strings.
func (r *Reader) Strings(n *yaml.Node, path string) []string {
	out := []string{}
	r.Sequence(n, path, func(_ int, v *yaml.Node, p string) {
		out = append(out, r.String(v, p))
	})
	return out
}

// StringMap reads a mapping of strings to strings.
func (r *Reader) StringMap(n *yaml.Node, path string) map[string]string {
	out := map[string]string{}
	r.Entries(n, path, func(key string, _, v *yaml.Node, p string) {
		out[key] = r.String(v, p)
	})
	return out
}

// Describe names a node's kind for messages.
func Describe(n *yaml.Node) string {
	switch n.Kind {
	case yaml.MappingNode:
		return "a mapping"
	case yaml.SequenceNode:
		return "a list"
	default:
		return strings.TrimPrefix(n.Tag, "!!")
	}
}
