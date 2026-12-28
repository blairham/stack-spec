// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package backends

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/blairham/stack-spec/internal/strictyaml"
)

// minPluginSegments is the fewest segments of a plugin address: a type of
// two or more segments, then the name.
const minPluginSegments = 3

// Plugin is one version constraint from a file's `plugins:` map.
//
// Only the shape is checked here: an address of three or more
// '/'-separated segments (a type such as "cluster/provider", then the name,
// optionally preceded by a registry and namespace) and a non-empty
// constraint. The plugin host parses both: the address against its own
// defaults, and the constraint as a version range.
type Plugin struct {
	// Address names the plugin, as written: short ("cluster/provider/k3s")
	// or full.
	Address string
	// Constraint is the version constraint, as written.
	Constraint string
	// Location is where the entry is in its file.
	Location Location
}

// decodePlugins reads a `plugins:` map.
func decodePlugins(r *strictyaml.Reader, n *yaml.Node, path string) map[string]Plugin {
	out := map[string]Plugin{}
	r.Entries(n, path, func(key string, k, v *yaml.Node, p string) {
		segs := strings.Split(key, "/")
		if len(segs) < minPluginSegments || slices.Contains(segs, "") {
			r.Errorf(
				k,
				p,
				"%q is not a plugin address: want a type of two or more segments and a name, such as cluster/provider/name",
				key,
			)
			return
		}
		if v.Kind != yaml.ScalarNode {
			r.String(v, p) // reports the wrong type
			return
		}
		c := strings.TrimSpace(r.String(v, p))
		if c == "" {
			r.Errorf(v, p, "the version constraint is empty")
			return
		}
		out[key] = Plugin{Address: key, Constraint: c, Location: Location{File: r.File, Line: k.Line, Column: k.Column}}
	})
	return out
}

// plugins merges the files' constraints: the project's wins over the
// user's, address by address. Addresses are compared as written, so a
// short and a full address for one plugin are two entries; the plugin host
// reports that.
func (r *resolver) plugins() {
	merged := map[string]Plugin{}
	for _, f := range []*File{r.in.User, r.in.Project} {
		if f == nil {
			continue
		}
		maps.Copy(merged, f.Plugins)
	}
	if len(merged) == 0 {
		return
	}
	out := make([]Plugin, 0, len(merged))
	for _, p := range merged {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b Plugin) int { return cmp.Compare(a.Address, b.Address) })
	r.out.Plugins = out
}
