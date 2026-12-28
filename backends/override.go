// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package backends

import (
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/blairham/stack-spec/internal/strictyaml"
)

// The sections an override path starts with, and the problem of options
// given to an entry that takes none.
const (
	sectionCluster = "cluster"
	sectionEngine  = "engine"
	msgNoOptions   = "takes no options"
)

// OverrideError is an override [Override] could not apply: one that is not
// path=value, or whose path names no section.
type OverrideError struct {
	// Assignment is the override as given.
	Assignment string
	Message    string
	// Layer is where it was given: [LayerFlag] or [LayerEnv].
	Layer Layer
}

func (e *OverrideError) Error() string {
	return fmt.Sprintf("%s override %q: %s", e.Layer, e.Assignment, e.Message)
}

// Override applies overrides to a resolved backend, in place: env first,
// then sets, each a "path=value" assignment.
//
// A path is the key [Resolved.OptionLayers] reports, optionally followed by
// nested keys: "cluster.<key>" (the provider's options), "engine.<key>",
// "vcluster.<key>" (only when the vcluster is on), "addons.<name>.<key>"
// (only for an add-on the backend enables; an override never enables one)
// or "blocks.<name>.<key>".
// "cluster.limits.cpu=2" sets cpu inside limits and keeps the rest. A value
// is YAML, so "cluster.zones=[a, b]" is a list; an empty value is the empty
// string. Values are decoded strictly against the registered options types,
// exactly as a backend's are, and an unknown key or a wrong type is a
// located [*OptionError]. reg supplies a tool block that no layer set.
//
// Precedence is flag over environment over files: sets win over everything,
// env wins over the files but never over an option a flag set, whether by
// --set or by its own flag ([AddFlags]). The library never reads the
// environment: env holds assignments the tool took from it. By convention
// a tool reads one variable, <TOOL>_SET (its name upper-cased, '-' as
// '_'), holding ';'-separated assignments, and passes each non-empty one
// here; the README shows how. [Resolved.OptionLayers] and each value's
// Layer report [LayerEnv] or [LayerFlag] for what was overridden.
//
// Overrides change options, never the provider, engine, vcluster or backend
// chosen: those come from flags and the record. Every problem is reported in
// one [*ValidationError].
func Override(r *Resolved, reg *Registry, env, sets []string) error {
	if r == nil {
		return ErrNoResolved
	}
	if reg == nil {
		return ErrNoRegistry
	}
	if r.OptionLayers == nil {
		r.OptionLayers = map[string]Layer{}
	}
	o := &overrider{r: r, reg: reg}
	for _, a := range env {
		o.apply(a, LayerEnv)
	}
	for _, a := range sets {
		o.apply(a, LayerFlag)
	}
	if len(o.problems) > 0 {
		return &ValidationError{Problems: o.problems}
	}
	return nil
}

type overrider struct {
	r        *Resolved
	reg      *Registry
	problems []error
}

// target is the options value one override reaches.
type target struct {
	v      *Value[any]
	block  string      // set for a tool block
	addon  *AddonValue // set for an add-on, whose Layer follows v's
	kind   Kind
	name   string
	prefix string // "cluster", "engine", "vcluster" or "blocks.<name>"
}

func (o *overrider) apply(assignment string, l Layer) {
	path, value, ok := strings.Cut(assignment, "=")
	if !ok || path == "" {
		o.fail(assignment, l, "want path=value")
		return
	}
	segs := strings.Split(path, ".")
	if slices.Contains(segs, "") {
		o.fail(assignment, l, "empty key in the path")
		return
	}
	t, keys, ok := o.target(assignment, l, segs)
	if !ok {
		return
	}
	if len(keys) == 0 {
		o.fail(assignment, l, fmt.Sprintf("name an option inside %s", t.prefix))
		return
	}
	key := t.prefix + "." + keys[0]
	if l == LayerEnv && o.r.OptionLayers[key] == LayerFlag {
		return
	}
	n, ok := o.node(assignment, l, value, keys)
	if !ok {
		return
	}
	rd := strictyaml.NewReader("")
	rd.Decode(n, t.prefix, t.v.Value)
	for _, p := range rd.Problems {
		// The YAML library's type errors locate by line, which an
		// override has none of; the override's own path says where.
		opt := p.Path
		if opt == t.prefix {
			opt = path
		}
		o.problems = append(o.problems, &OptionError{
			Kind: t.kind, Name: t.name, Option: opt, Message: p.Message + " (from " + string(l) + ")",
		})
	}
	if len(rd.Problems) > 0 {
		return
	}
	o.r.OptionLayers[key] = l
	if rank(l) < rank(t.v.Layer) {
		*t.v = Value[any]{Value: t.v.Value, Layer: l}
		if t.addon != nil {
			t.addon.Layer, t.addon.Backend = l, ""
		}
	}
}

// target finds the options value a path's first segments name, and returns
// the keys inside it.
func (o *overrider) target(assignment string, l Layer, segs []string) (target, []string, bool) {
	r := o.r
	var t target
	switch segs[0] {
	case sectionCluster:
		t = target{v: &r.ProviderOptions, kind: KindProvider, name: r.Provider.Value, prefix: sectionCluster}
	case sectionEngine:
		t = target{v: &r.EngineOptions, kind: KindEngine, name: r.Engine.Value, prefix: sectionEngine}
	case keyVCluster:
		if !r.VCluster.Value {
			o.fail(assignment, l, "the vcluster is off")
			return t, nil, false
		}
		t = target{v: &r.VClusterOptions, kind: KindVCluster, name: keyVCluster, prefix: keyVCluster}
	case sectionAddons:
		if len(segs) < 2 {
			o.fail(assignment, l, "name an add-on: addons.<name>.<key>")
			return t, nil, false
		}
		i := slices.IndexFunc(r.Addons, func(a AddonValue) bool { return a.Name == segs[1] })
		if i < 0 {
			o.fail(assignment, l, fmt.Sprintf("add-on %q is not enabled; enable it with --addon or in the file", segs[1]))
			return t, nil, false
		}
		a := &r.Addons[i]
		t = target{
			v: &Value[any]{Value: a.Options, Layer: a.Layer}, addon: a,
			kind: KindAddon, name: a.Name, prefix: sectionAddons + "." + a.Name,
		}
		if t.v.Value == nil {
			o.problems = append(o.problems, &OptionError{
				Kind: t.kind, Name: t.name, Option: strings.Join(segs, "."), Message: msgNoOptions,
			})
			return t, nil, false
		}
		return t, segs[2:], true
	case "blocks":
		if len(segs) < 2 {
			o.fail(assignment, l, "name a block: blocks.<name>.<key>")
			return t, nil, false
		}
		return o.block(segs[1], l, segs[2:])
	default:
		o.fail(assignment, l, fmt.Sprintf("unknown section %q; want cluster, engine, vcluster, addons or blocks", segs[0]))
		return t, nil, false
	}
	if t.v.Value == nil {
		o.problems = append(o.problems, &OptionError{
			Kind: t.kind, Name: t.name, Option: strings.Join(segs, "."), Message: msgNoOptions,
		})
		return t, nil, false
	}
	return t, segs[1:], true
}

// block finds a tool block's value, making it when no layer set the block.
func (o *overrider) block(name string, l Layer, keys []string) (target, []string, bool) {
	t := target{kind: KindBlock, name: name, block: name, prefix: "blocks." + name}
	v, ok := o.r.Blocks[name]
	if !ok {
		e, known := o.reg.entry(KindBlock, name)
		if !known {
			o.problems = append(o.problems, &UnknownError{
				Kind: KindBlock, Name: name, Layer: l, Known: o.reg.Names(KindBlock),
			})
			return t, nil, false
		}
		v = e.Options()
		if o.r.Blocks == nil {
			o.r.Blocks = map[string]any{}
		}
		o.r.Blocks[name] = v
	}
	// A block's value carries no layer of its own; OptionLayers has it.
	t.v = &Value[any]{Value: v, Layer: LayerBuiltIn}
	return t, keys, true
}

// node is the value as YAML, nested under keys.
func (o *overrider) node(assignment string, l Layer, value string, keys []string) (*yaml.Node, bool) {
	n := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str"}
	if value != "" {
		rd := strictyaml.NewReader("")
		parsed := rd.Parse([]byte(value))
		if len(rd.Problems) > 0 {
			o.fail(assignment, l, "the value is not YAML: "+rd.Problems[0].Message)
			return nil, false
		}
		if parsed != nil {
			n = parsed
		}
	}
	for _, k := range slices.Backward(keys) {
		n = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: k}, n,
		}}
	}
	return n, true
}

func (o *overrider) fail(assignment string, l Layer, msg string) {
	o.problems = append(o.problems, &OverrideError{Assignment: assignment, Layer: l, Message: msg})
}

// rank is a layer's place in precedence order; lower wins.
func rank(l Layer) int {
	if i := slices.Index(Layers(), l); i >= 0 {
		return i
	}
	return len(Layers())
}
