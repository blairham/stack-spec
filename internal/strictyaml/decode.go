// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package strictyaml

import (
	"errors"
	"reflect"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Decode decodes n into out, a non-nil pointer, rejecting every key the
// target type does not define. Unknown keys are found by walking the node
// against the type, so each is located; the value is then decoded by the
// YAML library, whose type errors are located too.
func (r *Reader) Decode(n *yaml.Node, path string, out any) {
	rv := reflect.ValueOf(out)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		r.Errorf(n, path, "cannot decode into %T: need a non-nil pointer", out)
		return
	}
	before := len(r.Problems)
	r.known(n, path, rv.Type().Elem())
	if len(r.Problems) > before {
		return
	}
	if err := n.Decode(out); err != nil {
		r.typeErrors(n, path, err)
	}
}

func unmarshalerType() reflect.Type { return reflect.TypeFor[yaml.Unmarshaler]() }

// known reports keys of n that t does not define, recursively.
func (r *Reader) known(n *yaml.Node, path string, t reflect.Type) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if reflect.PointerTo(t).Implements(unmarshalerType()) {
		return // the type decides for itself
	}
	switch t.Kind() {
	case reflect.Struct:
		if n.Kind != yaml.MappingNode {
			return // the library reports the kind mismatch
		}
		fields := structFields(t)
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			p := Join(path, k.Value)
			ft, ok := fields[k.Value]
			if !ok {
				r.Errorf(k, p, "unknown field %q", k.Value)
				continue
			}
			r.known(v, p, ft)
		}
	case reflect.Map:
		if n.Kind != yaml.MappingNode {
			return
		}
		for i := 0; i+1 < len(n.Content); i += 2 {
			r.known(n.Content[i+1], Join(path, n.Content[i].Value), t.Elem())
		}
	case reflect.Slice, reflect.Array:
		if n.Kind != yaml.SequenceNode {
			return
		}
		for i, v := range n.Content {
			r.known(v, Index(path, i), t.Elem())
		}
	default:
	}
}

// structFields maps each YAML key of t to its field type, following the
// library's rules: the tag's name, else the lowercased field name; "-"
// skips; ",inline" lifts the embedded struct's keys.
func structFields(t reflect.Type) map[string]reflect.Type {
	out := map[string]reflect.Type{}
	for i := range t.NumField() {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		tag := f.Tag.Get("yaml")
		if tag == "-" {
			continue
		}
		name, opts, _ := strings.Cut(tag, ",")
		if strings.Contains(opts, "inline") {
			ft := f.Type
			for ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct {
				for k, v := range structFields(ft) {
					out[k] = v
				}
			}
			continue
		}
		if name == "" {
			name = strings.ToLower(f.Name)
		}
		out[name] = f.Type
	}
	return out
}

// typeErrors turns the library's errors into located problems. Its type
// errors read "line N: message".
func (r *Reader) typeErrors(n *yaml.Node, path string, err error) {
	var te *yaml.TypeError
	if !errors.As(err, &te) {
		r.Errorf(n, path, "%s", err.Error())
		return
	}
	for _, msg := range te.Errors {
		p := Problem{File: r.File, Path: path, Message: msg, Line: n.Line, Column: n.Column}
		if rest, ok := strings.CutPrefix(msg, "line "); ok {
			if num, text, ok := strings.Cut(rest, ": "); ok {
				if line, err := strconv.Atoi(num); err == nil {
					p.Line, p.Column, p.Message = line, 0, text
				}
			}
		}
		r.Problems = append(r.Problems, p)
	}
}
