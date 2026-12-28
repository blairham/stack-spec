// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package backends

import (
	"fmt"
	"reflect"
	"strings"

	flags "github.com/jessevdk/go-flags"
)

// Flags are the backend flags shared by every tool. An empty string or a
// false bool means the flag was not given, so a tool that does not use
// go-flags can fill one in by hand.
type Flags struct {
	// options holds, by kind and name, each provider's and engine's
	// flag-bound options and the group go-flags filled them through.
	options    map[Kind]map[string]flagGroup
	Backend    string `long:"backend"     value-name:"NAME"     description:"backend to use, from backends.yaml"`
	Cluster    string `long:"cluster"     value-name:"PROVIDER" description:"cluster provider"`
	Engine     string `long:"engine"      value-name:"NAME"     description:"engine"`
	VCluster   bool   `long:"vcluster"                          description:"layer a vcluster on the cluster"`
	NoVCluster bool   `long:"no-vcluster"                       description:"do not layer a vcluster"`
	// Addons and NoAddons add and remove add-ons above every file. Naming
	// one add-on in both is a [*FlagConflictError].
	Addons   []string `long:"addon"    value-name:"NAME" description:"install an add-on (repeatable)"`
	NoAddons []string `long:"no-addon" value-name:"NAME" description:"do not install an add-on (repeatable)"`
}

type flagGroup struct {
	value any
	group *flags.Group
}

// AddFlags adds the backend flags to p as a group, and one group per
// registered provider and engine whose options carry `long` tags, so
// "--region" belongs to the provider that defines it. It returns the value the
// parser fills in, to pass to [Resolve] after p.Parse.
//
// Two entries defining the same long flag, or one clashing with a shared
// flag, is a [*DuplicateError]. An option with an `env` tag is refused: the
// library never reads the environment, so a tool that wants that reads it
// itself.
func AddFlags(p *flags.Parser, reg *Registry) (*Flags, error) {
	if reg == nil {
		return nil, ErrNoRegistry
	}
	f := &Flags{options: map[Kind]map[string]flagGroup{}}
	if _, err := p.AddGroup("Backend", "", f); err != nil {
		return nil, err
	}
	taken := map[string]string{}
	for _, name := range []string{"backend", "cluster", "engine", keyVCluster, "no-" + keyVCluster, "addon", "no-addon"} {
		taken[name] = "the shared flags"
	}
	for _, k := range []Kind{KindProvider, KindEngine, KindVCluster} {
		f.options[k] = map[string]flagGroup{}
		for _, name := range reg.Names(k) {
			e, _ := reg.entry(k, name)
			if e.Options == nil || !hasLongTag(e.Options()) {
				continue
			}
			v := e.Options()
			g, err := p.AddGroup(fmt.Sprintf("%s %s", name, k), "", v)
			if err != nil {
				return nil, fmt.Errorf("%s %q: %w", k, name, err)
			}
			for _, o := range g.Options() {
				if o.EnvDefaultKey != "" {
					return nil, fmt.Errorf("%s %q option --%s: env tags are not supported", k, name, o.LongName)
				}
				if _, ok := taken[o.LongName]; ok {
					return nil, &DuplicateError{Kind: k, Name: name, Flag: o.LongName}
				}
				taken[o.LongName] = name
			}
			f.options[k][name] = flagGroup{value: v, group: g}
		}
	}
	return f, nil
}

func hasLongTag(v any) bool {
	t := reflect.TypeOf(v).Elem()
	for f := range t.Fields() {
		if f.Tag.Get("long") != "" {
			return true
		}
	}
	return false
}

// setOptions copies the options of kind k and name the user gave as flags
// onto dst, a value of the same type, and returns their keys (yaml names).
func (f *Flags) setOptions(k Kind, name string, dst any) []string {
	if f == nil {
		return nil
	}
	fg, ok := f.options[k][name]
	if !ok {
		return nil
	}
	src := reflect.ValueOf(fg.value).Elem()
	out := reflect.ValueOf(dst).Elem()
	var keys []string
	for _, o := range fg.group.Options() {
		if !o.IsSet() {
			continue
		}
		field := o.Field()
		out.FieldByIndex(field.Index).Set(src.FieldByIndex(field.Index))
		keys = append(keys, yamlKey(field))
	}
	return keys
}

// yamlKey is the key a struct field decodes from, by the YAML library's rule.
func yamlKey(f reflect.StructField) string {
	name, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
	if name == "" {
		name = strings.ToLower(f.Name)
	}
	return name
}
