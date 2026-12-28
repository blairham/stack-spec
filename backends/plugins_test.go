// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package backends_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/blairham/stack-spec/backends"
)

func TestPluginsProjectWinsByAddress(t *testing.T) {
	reg := registry(t)
	user := decode(t, "user/backends.yaml", `plugins:
  cluster/provider/eks: "< 1.0"
  cluster/addon/metrics: ">= 0.2"
defaults: { engine: k8s }
`)
	project := decode(t, "backends.yaml", `plugins:
  cluster/provider/eks: ">= 0.1, < 0.2"
  example.dev/team/stack/engine/web: "0.3.1"
`)
	r := mustResolve(t, backends.Input{Project: project, User: user}, reg)
	got := make([]string, len(r.Plugins))
	for i, p := range r.Plugins {
		got[i] = p.Address + " " + p.Constraint + " " + p.Location.String()
	}
	want := []string{
		"cluster/addon/metrics >= 0.2 user/backends.yaml:3:3",
		"cluster/provider/eks >= 0.1, < 0.2 backends.yaml:2:3",
		"example.dev/team/stack/engine/web 0.3.1 backends.yaml:3:3",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("plugins =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	none := mustResolve(t, backends.Input{User: decode(t, "u.yaml", "defaults: { engine: k8s }\n")}, reg)
	if none.Plugins != nil {
		t.Errorf("no plugins = %v", none.Plugins)
	}
}

func TestPluginsShape(t *testing.T) {
	_, err := backends.Decode("backends.yaml", []byte(`plugins:
  k3s: "1.0"
  provider/k3s: "1.0"
  cluster//k3s: "1.0"
  cluster/provider/k3s: ""
  cluster/provider/eks: "   "
  cluster/provider/kind: [1]
  cluster/provider/ok: ">= 1"
`))
	got := messages(t, err)
	want := []string{
		`backends.yaml:2:3: plugins.k3s: "k3s" is not a plugin address: want a type of two or more segments and a name, such as cluster/provider/name`,
		`backends.yaml:3:3: plugins.provider/k3s: "provider/k3s" is not a plugin address: want a type of two or more segments and a name, such as cluster/provider/name`,
		`backends.yaml:4:3: plugins.cluster//k3s: "cluster//k3s" is not a plugin address: want a type of two or more segments and a name, such as cluster/provider/name`,
		`backends.yaml:5:25: plugins.cluster/provider/k3s: the version constraint is empty`,
		`backends.yaml:6:25: plugins.cluster/provider/eks: the version constraint is empty`,
		`backends.yaml:7:26: plugins.cluster/provider/kind: must be a string`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
