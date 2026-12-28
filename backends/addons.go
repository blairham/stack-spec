// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package backends

import (
	"maps"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/blairham/stack-spec/internal/strictyaml"
)

// sectionAddons is the add-ons key, override section and option prefix.
const sectionAddons = "addons"

// AddonEntry is one entry of a layer's `addons:` list, as it appeared in
// the file.
type AddonEntry struct {
	// Enabled is nil when the entry does not say; that means enabled.
	Enabled *bool
	// Name is the add-on's registered name.
	Name string
	// Options are decoded strictly against the add-on's options type.
	Options Options
	loc     Location
}

// Location returns where the entry starts in the file.
func (a AddonEntry) Location() Location { return a.loc }

// IsEnabled reports whether the entry adds the add-on rather than removing
// it.
func (a AddonEntry) IsEnabled() bool { return a.Enabled == nil || *a.Enabled }

// AddonValue is one resolved add-on: its name, its options value (from
// [Entry.Options], filled in from every layer; nil when it takes none) and
// the highest layer that named it or set one of its options.
type AddonValue struct {
	Options any
	Name    string
	Layer   Layer
	// Backend names the backend when Layer is [LayerBackend].
	Backend string
}

// decodeAddons reads an `addons:` list. A name given twice in one list is
// a problem: within a layer there is nothing to merge.
func decodeAddons(
	r *strictyaml.Reader,
	n *yaml.Node,
	path string,
	options func(*yaml.Node, string) Options,
) []AddonEntry {
	out := []AddonEntry{}
	seen := map[string]bool{}
	r.Sequence(n, path, func(_ int, v *yaml.Node, p string) {
		a := AddonEntry{loc: Location{File: r.File, Line: v.Line, Column: v.Column}}
		named := false
		if !r.Mapping(v, p, map[string]strictyaml.Field{
			"name": func(v *yaml.Node, p string) {
				named = true
				a.Name = r.String(v, p)
				if a.Name != "" && !isName(a.Name) {
					r.Errorf(
						v,
						p,
						"%q is not a valid add-on name: letters, digits, '_', '.' and '-', starting with a letter or digit",
						a.Name,
					)
				}
			},
			"options": func(v *yaml.Node, p string) { a.Options = options(v, p) },
			"enabled": func(v *yaml.Node, p string) { on := r.Bool(v, p); a.Enabled = &on },
		}) {
			return
		}
		if !named || a.Name == "" {
			r.Errorf(v, p, "an add-on needs a name")
			return
		}
		if seen[a.Name] {
			r.Errorf(v, p, "add-on %q is listed twice", a.Name)
			return
		}
		seen[a.Name] = true
		if !a.IsEnabled() && a.Options.IsSet() {
			r.Errorf(a.Options.raw, a.Options.path, "options on a disabled add-on are never used")
		}
		out = append(out, a)
	})
	return out
}

// addonList is the add-on list being built, lowest layer first.
type addonList struct {
	r       *resolver
	unknown map[string]bool
	out     []AddonValue
}

func (s *addonList) index(name string) int {
	return slices.IndexFunc(s.out, func(a AddonValue) bool { return a.Name == name })
}

// remove drops an add-on, options and option layers too.
func (s *addonList) remove(name string) {
	if i := s.index(name); i >= 0 {
		s.out = slices.Delete(s.out, i, i+1)
	}
	prefix := sectionAddons + "." + name + "."
	maps.DeleteFunc(s.r.out.OptionLayers, func(k string, _ Layer) bool { return strings.HasPrefix(k, prefix) })
}

// add returns the add-on's place in the list, appending it when absent, or
// -1 when it is not registered.
func (s *addonList) add(name string, l Layer, backend string) int {
	if i := s.index(name); i >= 0 {
		s.out[i].Layer, s.out[i].Backend = l, backend
		return i
	}
	e, ok := s.r.reg.entry(KindAddon, name)
	if !ok {
		if !s.unknown[name] {
			s.unknown[name] = true
			s.r.problems = append(s.r.problems, &UnknownError{
				Kind: KindAddon, Name: name, Layer: l, Known: s.r.reg.Names(KindAddon),
			})
		}
		return -1
	}
	var v any
	if e.Options != nil {
		v = e.Options()
	}
	s.out = append(s.out, AddonValue{Name: name, Options: v, Layer: l, Backend: backend})
	return len(s.out) - 1
}

// merge applies one layer's entry.
func (s *addonList) merge(a AddonEntry, l layer) {
	if !a.IsEnabled() {
		s.remove(a.Name)
		return
	}
	i := s.add(a.Name, l.layer, l.name)
	if i < 0 || !a.Options.IsSet() {
		return
	}
	r := s.r
	if s.out[i].Options == nil {
		r.problems = append(r.problems, &OptionError{
			Kind: KindAddon, Name: a.Name, Option: a.Options.path, Location: a.Options.loc, Message: msgNoOptions,
		})
		return
	}
	if !r.decode(KindAddon, a.Name, a.Options.raw, a.Options.path, a.Options.loc.File, s.out[i].Options) {
		return
	}
	for j := 0; j+1 < len(a.Options.raw.Content); j += 2 {
		r.out.OptionLayers[sectionAddons+"."+a.Name+"."+a.Options.raw.Content[j].Value] = l.layer
	}
}

// addons builds the add-on list: layers lowest first, then the flags. A
// layer naming an add-on already listed merges its options in place; one
// that disables it removes it, options and all.
func (r *resolver) addons() {
	s := &addonList{r: r, unknown: map[string]bool{}}
	for _, l := range slices.Backward(r.layers) {
		for _, a := range l.b.Addons {
			s.merge(a, l)
		}
	}
	for _, name := range r.fl.NoAddons {
		if slices.Contains(r.fl.Addons, name) {
			r.problems = append(r.problems, &FlagConflictError{First: "addon " + name, Second: "no-addon " + name})
			continue
		}
		s.remove(name)
	}
	for _, name := range r.fl.Addons {
		if !slices.Contains(r.fl.NoAddons, name) {
			s.add(name, LayerFlag, "")
		}
	}
	r.out.Addons = s.out
}
