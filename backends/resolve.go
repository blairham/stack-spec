// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package backends

import (
	"slices"
	"strconv"

	"go.yaml.in/yaml/v3"

	"github.com/blairham/stack-spec/internal/strictyaml"
)

// Layer is where a resolved value came from.
type Layer string

// The layers, from highest precedence to lowest.
const (
	// LayerRecord is how an existing environment was made ([Input.Record]).
	LayerRecord Layer = "record"
	LayerFlag   Layer = "flag"
	// LayerEnv is overrides a tool took from its environment ([Override]).
	LayerEnv             Layer = "environment"
	LayerBackend         Layer = "backend"
	LayerProjectDefaults Layer = "project defaults"
	LayerUserDefaults    Layer = "user defaults"
	LayerBuiltIn         Layer = "built-in default"
)

// Layers returns the layers in precedence order, highest first.
func Layers() []Layer {
	return []Layer{LayerRecord, LayerFlag, LayerEnv, LayerBackend, LayerProjectDefaults, LayerUserDefaults, LayerBuiltIn}
}

// Input is everything [Resolve] combines. Every field is optional.
type Input struct {
	// Flags are the values set on the command line.
	Flags *Flags
	// Project is the project's backends.yaml; User is the user's. A backend
	// named in both is the project's.
	Project *File
	User    *File
	// Record is how an existing environment was made. When set, its provider,
	// engine, vcluster and backend win, and a flag that disagrees with one of
	// them is a [*RecordConflictError].
	Record *Record
}

// Value is one resolved setting and the layer that set it. When Layer is
// [LayerBackend], Backend names the backend.
type Value[T any] struct {
	Value   T
	Layer   Layer
	Backend string
}

// Resolved is the result of [Resolve]: one plain value per setting. A
// library takes it as is; only a command-line program reads files and flags.
type Resolved struct {
	// Blocks are tools' decoded blocks, by name: the value each
	// [BlockDecoder.New] returned, filled in from every layer.
	Blocks map[string]any
	// OptionLayers says which layer set each option, keyed
	// "cluster.<key>", "engine.<key>", "vcluster.<key>", "addons.<name>.<key>"
	// or "blocks.<name>.<key>".
	OptionLayers map[string]Layer
	Provider     Value[string]
	// ProviderOptions is the provider's options value (from [Entry.Options]),
	// filled in from every layer; nil when the provider takes none. Its Layer
	// is the highest layer that set an option.
	ProviderOptions Value[any]
	Engine          Value[string]
	EngineOptions   Value[any]
	VCluster        Value[bool]
	// VClusterOptions is the vcluster layer's options value (from the
	// entry given to [Registry.AddVCluster]), filled in from every layer
	// whose `vcluster:` is a mapping, then the flags. It is set only when
	// VCluster is true and the options are registered.
	VClusterOptions Value[any]
	// Session is the kind of session the provider makes, with the
	// provider's layer; unset when the provider is unknown.
	Session Value[SessionKind]
	// Backend is the chosen backend; empty when none was chosen.
	Backend Value[string]
	// Addons are the add-ons to install, in order: the lowest layer that
	// listed each decides its place, and --addon appends. Empty when none.
	Addons []AddonValue
	// Plugins are the version constraints of both files, sorted by
	// address: the project file's wins over the user file's, address by
	// address. Empty when neither file has any.
	Plugins []Plugin
}

// Record is how an environment was made. A tool keeps it with the
// environment and passes it back in on later runs.
type Record struct {
	Backend  string
	Provider string
	Engine   string
	VCluster bool
}

// Record returns the record of r, to store with the environment it makes.
func (r *Resolved) Record() Record {
	return Record{
		Backend:  r.Backend.Value,
		Provider: r.Provider.Value,
		Engine:   r.Engine.Value,
		VCluster: r.VCluster.Value,
	}
}

// layer is one source of backend values below the flags.
type layer struct {
	b     *Backend
	layer Layer
	name  string // the backend's name, for LayerBackend
}

// Resolve combines in into one choice and checks it against reg.
//
// Each setting comes from the highest layer that sets it: the record, flags,
// the chosen backend, project defaults, user defaults, then the built-in
// default (provider kind, no vcluster, and the engine when exactly one is
// registered). The backend is chosen by --backend, else the project file's
// default, else the user file's.
//
// Providers make sessions of a kind and engines run on kinds
// ([Entry.Session], [Entry.Sessions]); both default to Kubernetes. For an
// engine that does not run on Kubernetes, the built-in provider is the one
// registered provider making a kind it accepts, so its backend needs no
// cluster:. A provider whose sessions the engine, the vcluster layer or an
// add-on cannot use is a [*SessionKindError] naming both sides.
//
// Options and tool blocks merge key by key across layers. A layer's options
// name their provider or engine in the same block ([Decode] refuses them
// otherwise) and apply only when that is the chosen one, so a default for one
// provider never leaks into another.
//
// An unknown provider, engine, backend or block is an [*UnknownError] listing
// the known names, and an option a provider, engine or tool does not define
// is a located [*OptionError]. Only the chosen backend is checked: a shared
// user file may hold backends for providers this program does not ship.
// Every problem is reported in one [*ValidationError].
func Resolve(in Input, reg *Registry) (*Resolved, error) {
	if reg == nil {
		return nil, ErrNoRegistry
	}
	res := &resolver{in: in, reg: reg, fl: in.Flags}
	if res.fl == nil {
		res.fl = &Flags{}
	}
	return res.resolve()
}

type resolver struct {
	reg      *Registry
	fl       *Flags
	out      *Resolved
	in       Input
	layers   []layer
	problems []error
}

func (r *resolver) resolve() (*Resolved, error) {
	r.out = &Resolved{OptionLayers: map[string]Layer{}}
	if r.fl.VCluster && r.fl.NoVCluster {
		r.problems = append(r.problems, &FlagConflictError{First: keyVCluster, Second: "no-" + keyVCluster})
	}
	r.checkRecord()
	r.chooseBackend()
	r.chooseProvider()
	r.chooseEngine()
	if r.out.Provider.Value == "" {
		r.defaultProvider()
	}
	r.chooseVCluster()
	r.out.ProviderOptions = r.options(KindProvider, r.out.Provider.Value, "cluster", func(b *Backend) (Options, string) {
		return b.Cluster.Options, b.Cluster.Provider
	})
	r.out.EngineOptions = r.options(KindEngine, r.out.Engine.Value, "engine", func(b *Backend) (Options, string) {
		return b.EngineOptions, b.Engine
	})
	r.vclusterOptions()
	r.blocks()
	r.addons()
	r.checkSessions()
	r.plugins()
	if len(r.problems) > 0 {
		return nil, &ValidationError{Problems: r.problems}
	}
	return r.out, nil
}

// checkRecord reports every flag that disagrees with the record.
func (r *resolver) checkRecord() {
	rec := r.in.Record
	if rec == nil {
		return
	}
	conflict := func(field, recorded, given string) {
		if given != "" && given != recorded {
			r.problems = append(r.problems, &RecordConflictError{
				Field: field, Recorded: recorded, Given: given, Layer: LayerFlag,
			})
		}
	}
	conflict("backend", rec.Backend, r.fl.Backend)
	conflict("cluster provider", rec.Provider, r.fl.Cluster)
	conflict("engine", rec.Engine, r.fl.Engine)
	switch {
	case r.fl.VCluster:
		conflict(keyVCluster, strconv.FormatBool(rec.VCluster), "true")
	case r.fl.NoVCluster:
		conflict(keyVCluster, strconv.FormatBool(rec.VCluster), "false")
	}
}

// chooseBackend picks the backend and builds the layers below the flags.
func (r *resolver) chooseBackend() {
	name, from := r.fl.Backend, LayerFlag
	switch {
	case r.in.Record != nil:
		name, from = r.in.Record.Backend, LayerRecord
	case name != "":
	case r.in.Project != nil && r.in.Project.Default != "":
		name, from = r.in.Project.Default, LayerProjectDefaults
	case r.in.User != nil && r.in.User.Default != "":
		name, from = r.in.User.Default, LayerUserDefaults
	default:
		name = ""
	}
	if name != "" {
		r.out.Backend = Value[string]{Value: name, Layer: from}
		if b, ok := r.lookup(name); ok {
			r.layers = append(r.layers, layer{b: b, layer: LayerBackend, name: name})
		} else if from != LayerRecord {
			r.problems = append(r.problems, &UnknownError{
				Kind: KindBackend, Name: name, Layer: from, Known: r.backendNames(),
			})
		}
	}
	if r.in.Project != nil {
		r.layers = append(r.layers, layer{b: &r.in.Project.Defaults, layer: LayerProjectDefaults})
	}
	if r.in.User != nil {
		r.layers = append(r.layers, layer{b: &r.in.User.Defaults, layer: LayerUserDefaults})
	}
}

func (r *resolver) lookup(name string) (*Backend, bool) {
	for _, f := range []*File{r.in.Project, r.in.User} {
		if f == nil {
			continue
		}
		if b, ok := f.Backends[name]; ok {
			return &b, true
		}
	}
	return nil, false
}

func (r *resolver) backendNames() []string {
	var names []string
	for _, f := range []*File{r.in.Project, r.in.User} {
		if f == nil {
			continue
		}
		for n := range f.Backends {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// pick returns the first value set by the record, a flag or a layer.
func (r *resolver) pick(recorded, flag string, get func(*Backend) string) (Value[string], bool) {
	if r.in.Record != nil {
		return Value[string]{Value: recorded, Layer: LayerRecord}, true
	}
	if flag != "" {
		return Value[string]{Value: flag, Layer: LayerFlag}, true
	}
	for _, l := range r.layers {
		if v := get(l.b); v != "" {
			return Value[string]{Value: v, Layer: l.layer, Backend: l.name}, true
		}
	}
	return Value[string]{}, false
}

func (r *resolver) chooseProvider() {
	var rec string
	if r.in.Record != nil {
		rec = r.in.Record.Provider
	}
	v, ok := r.pick(rec, r.fl.Cluster, func(b *Backend) string { return b.Cluster.Provider })
	if !ok {
		// The default depends on the engine: defaultProvider picks it
		// once the engine is chosen.
		return
	}
	r.out.Provider = v
	r.checkProvider()
}

// checkProvider reports a chosen provider that is not registered.
func (r *resolver) checkProvider() {
	v := r.out.Provider
	if _, ok := r.reg.entry(KindProvider, v.Value); !ok {
		r.problems = append(r.problems, &UnknownError{
			Kind: KindProvider, Name: v.Value, Layer: v.Layer, Known: r.reg.Names(KindProvider),
		})
	}
}

func (r *resolver) chooseEngine() {
	var rec string
	if r.in.Record != nil {
		rec = r.in.Record.Engine
	}
	v, ok := r.pick(rec, r.fl.Engine, func(b *Backend) string { return b.Engine })
	if !ok {
		names := r.reg.Names(KindEngine)
		if len(names) != 1 {
			r.problems = append(r.problems, &UnknownError{Kind: KindEngine, Layer: LayerBuiltIn, Known: names})
			return
		}
		v = Value[string]{Value: names[0], Layer: LayerBuiltIn}
	}
	r.out.Engine = v
	if _, ok := r.reg.entry(KindEngine, v.Value); !ok {
		r.problems = append(r.problems, &UnknownError{
			Kind: KindEngine, Name: v.Value, Layer: v.Layer, Known: r.reg.Names(KindEngine),
		})
	}
}

func (r *resolver) chooseVCluster() {
	switch {
	case r.in.Record != nil:
		r.out.VCluster = Value[bool]{Value: r.in.Record.VCluster, Layer: LayerRecord}
		return
	case r.fl.VCluster:
		r.out.VCluster = Value[bool]{Value: true, Layer: LayerFlag}
		return
	case r.fl.NoVCluster:
		r.out.VCluster = Value[bool]{Value: false, Layer: LayerFlag}
		return
	}
	for _, l := range r.layers {
		if l.b.VCluster != nil {
			r.out.VCluster = Value[bool]{Value: *l.b.VCluster, Layer: l.layer, Backend: l.name}
			return
		}
	}
	r.out.VCluster = Value[bool]{Value: false, Layer: LayerBuiltIn}
}

// options decodes the options of the chosen provider or engine from every
// layer that applies, lowest first, then the flags.
func (r *resolver) options(k Kind, name, prefix string, get func(*Backend) (Options, string)) Value[any] {
	e, ok := r.reg.entry(k, name)
	if !ok {
		return Value[any]{}
	}
	var v any
	if e.Options != nil {
		v = e.Options()
	}
	top := Value[any]{Value: v, Layer: LayerBuiltIn}
	for _, l := range slices.Backward(r.layers) {
		opts, owner := get(l.b)
		if !opts.IsSet() || owner != name {
			continue
		}
		if v == nil {
			r.problems = append(r.problems, &OptionError{
				Kind: k, Name: name, Option: opts.path, Location: opts.loc, Message: msgNoOptions,
			})
			continue
		}
		if !r.decode(k, name, opts.raw, opts.path, opts.loc.File, v) {
			continue
		}
		for i := 0; i+1 < len(opts.raw.Content); i += 2 {
			r.out.OptionLayers[prefix+"."+opts.raw.Content[i].Value] = l.layer
		}
		top = Value[any]{Value: v, Layer: l.layer, Backend: l.name}
	}
	if v != nil {
		if keys := r.fl.setOptions(k, name, v); len(keys) > 0 {
			for _, key := range keys {
				r.out.OptionLayers[prefix+"."+key] = LayerFlag
			}
			top = Value[any]{Value: v, Layer: LayerFlag}
		}
	}
	return top
}

// blocks decodes every tool block the layers carry, lowest layer first.
func (r *resolver) blocks() {
	type found struct {
		blocks []Block
		layers []Layer
	}
	byName := map[string]*found{}
	var names []string
	for _, l := range slices.Backward(r.layers) {
		for n, b := range l.b.Blocks {
			if byName[n] == nil {
				byName[n] = &found{}
				names = append(names, n)
			}
			byName[n].blocks = append(byName[n].blocks, b)
			byName[n].layers = append(byName[n].layers, l.layer)
		}
	}
	slices.Sort(names)
	for _, n := range names {
		fd := byName[n]
		e, ok := r.reg.entry(KindBlock, n)
		if !ok {
			r.problems = append(r.problems, &UnknownError{
				Kind: KindBlock, Name: n, Layer: fd.layers[len(fd.layers)-1], Known: r.reg.Names(KindBlock),
			})
			continue
		}
		v := e.Options()
		for i, b := range fd.blocks {
			if !r.decode(KindBlock, n, b.raw, b.path, b.loc.File, v) {
				continue
			}
			for j := 0; j+1 < len(b.raw.Content); j += 2 {
				r.out.OptionLayers["blocks."+n+"."+b.raw.Content[j].Value] = fd.layers[i]
			}
		}
		if r.out.Blocks == nil {
			r.out.Blocks = map[string]any{}
		}
		r.out.Blocks[n] = v
	}
}

// decode decodes one layer's raw options into v, reporting problems as
// [*OptionError]. It reports whether the layer decoded cleanly.
func (r *resolver) decode(k Kind, name string, raw *yaml.Node, path, file string, v any) bool {
	rd := strictyaml.NewReader(file)
	rd.Decode(raw, path, v)
	for _, p := range rd.Problems {
		r.problems = append(r.problems, &OptionError{
			Kind: k, Name: name, Option: p.Path, Message: p.Message,
			Location: Location{File: p.File, Line: p.Line, Column: p.Column},
		})
	}
	return len(rd.Problems) == 0
}

// vclusterOptions decodes the vcluster layer's options when the vcluster is
// on. A `vcluster:` mapping with no options registered is reported, never
// ignored.
func (r *resolver) vclusterOptions() {
	if _, ok := r.reg.entry(KindVCluster, keyVCluster); !ok {
		for _, l := range r.layers {
			if o := l.b.VClusterOptions; o.IsSet() {
				r.problems = append(r.problems, &OptionError{
					Kind: KindVCluster, Name: keyVCluster, Option: o.path, Location: o.loc, Message: msgNoOptions,
				})
			}
		}
		return
	}
	if r.out.VCluster.Value {
		r.out.VClusterOptions = r.options(KindVCluster, keyVCluster, keyVCluster, func(b *Backend) (Options, string) {
			return b.VClusterOptions, keyVCluster
		})
	}
}
