// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package backends_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/blairham/stack-spec/backends"
)

type kindOptions struct {
	Image   string `yaml:"image"   long:"kind-image"`
	Workers int    `yaml:"workers" long:"workers"`
}

type eksOptions struct {
	Name   string `yaml:"name"`
	Region string `yaml:"region" long:"region"`
}

type k8sOptions struct {
	Namespace string `yaml:"namespace" long:"namespace"`
}

type toolBlock struct {
	Results string `yaml:"results"`
	Retries int    `yaml:"retries"`
}

func registry(t *testing.T) *backends.Registry {
	t.Helper()
	reg := backends.NewRegistry()
	for _, err := range []error{
		reg.AddProvider(backends.Entry{Name: "kind", Options: func() any { return &kindOptions{} }}),
		reg.AddProvider(backends.Entry{Name: "eks", Options: func() any { return &eksOptions{} }}),
		reg.AddProvider(backends.Entry{Name: "existing"}),
		reg.AddEngine(backends.Entry{Name: "k8s", Options: func() any { return &k8sOptions{} }}),
		reg.AddEngine(backends.Entry{Name: "compose"}),
		reg.AddBlock(backends.BlockDecoder{Name: "sometool", New: func() any { return &toolBlock{} }}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	return reg
}

func decode(t *testing.T, name, src string) *backends.File {
	t.Helper()
	f, err := backends.Decode(name, []byte(src))
	if err != nil {
		t.Fatalf("Decode(%s): %v", name, err)
	}
	return f
}

func messages(t *testing.T, err error) []string {
	t.Helper()
	var ve *backends.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("error %v (%T) is not a *backends.ValidationError", err, err)
	}
	out := make([]string, len(ve.Problems))
	for i, p := range ve.Problems {
		out[i] = p.Error()
	}
	return out
}

func TestDecode(t *testing.T) {
	f := decode(t, "backends.yaml", `default: local
defaults:
  engine: k8s
  vcluster: false
backends:
  local: { cluster: { provider: kind } }
  dev:
    cluster: { provider: eks, options: { name: dev, region: us-east-1 } }
    vcluster: true
    engine: k8s
    engineOptions: { namespace: demo }
    blocks:
      sometool: { results: ./out }
`)
	if f.Default != "local" || f.Defaults.Engine != "k8s" || f.Defaults.VCluster == nil || *f.Defaults.VCluster {
		t.Errorf("file = %+v", f)
	}
	dev := f.Backends["dev"]
	if dev.Cluster.Provider != "eks" || !dev.Cluster.Options.IsSet() || dev.Cluster.Options.Location().Line != 8 {
		t.Errorf("dev cluster = %+v", dev.Cluster)
	}
	if dev.VCluster == nil || !*dev.VCluster || !dev.EngineOptions.IsSet() {
		t.Errorf("dev = %+v", dev)
	}
	var tb toolBlock
	if err := dev.Blocks["sometool"].Decode(&tb); err != nil || tb.Results != "./out" {
		t.Errorf("block = %+v, %v", tb, err)
	}
	if f.Backends["local"].Cluster.Options.IsSet() {
		t.Errorf("local has no options")
	}

	empty := decode(t, "backends.yaml", "# nothing yet\n")
	if len(empty.Backends) != 0 || empty.Default != "" {
		t.Errorf("empty file = %+v", empty)
	}
}

func TestDecodeReportsEveryProblem(t *testing.T) {
	_, err := backends.Decode("backends.yaml", []byte(`backends:
  local:
    cluster: { provider: kind, option: {} }
    vcluster: maybe
  -bad: { engine: k8s }
  dev:
    engineOptions: [a]
    blocks: { sometool: on }
targets: {}
`))
	got := messages(t, err)
	want := []string{
		`backends.yaml:3:32: backends.local.cluster.option: unknown field "option"`,
		`backends.yaml:4:15: backends.local.vcluster: must be true or false`,
		`backends.yaml:5:3: backends.-bad: "-bad" is not a valid backend name: letters, digits, '_', '.' and '-', starting with a letter or digit`,
		`backends.yaml:7:20: backends.dev.engineOptions: must be a mapping`,
		`backends.yaml:8:25: backends.dev.blocks.sometool: must be a mapping`,
		`backends.yaml:9:1: targets: unknown field "targets"`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	var fe *backends.FileError
	if !errors.As(err, &fe) || fe.Location.Line != 3 {
		t.Errorf("errors.As FileError = %+v", fe)
	}
}

func TestLoad(t *testing.T) {
	ctx := t.Context()
	root := fstest.MapFS{"backends.yaml": {Data: []byte("default: local\nbackends: { local: {} }\n")}}

	f, err := backends.Load(ctx, root, "backends.yaml")
	if err != nil || f.Default != "local" {
		t.Fatalf("Load = %+v, %v", f, err)
	}
	f, err = backends.Load(ctx, root, "absent.yaml")
	if err != nil || len(f.Backends) != 0 {
		t.Errorf("a missing file must load empty: %+v, %v", f, err)
	}
	if _, err := backends.Load(
		ctx,
		root,
		"../escape.yaml",
	); err == nil ||
		!strings.Contains(err.Error(), "inside the file system") {
		t.Errorf("escape: %v", err)
	}
	if _, err := backends.Load(ctx, nil, "backends.yaml"); !errors.Is(err, backends.ErrNoFS) {
		t.Errorf("nil fs: %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := backends.Load(canceled, root, "backends.yaml"); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: %v", err)
	}

	bad := fstest.MapFS{"backends.yaml": {Data: []byte("backend: {}\n")}}
	if _, err := backends.Load(ctx, bad, "backends.yaml"); err == nil {
		t.Errorf("Load accepted an unknown field")
	}
	dir := fstest.MapFS{"backends.yaml": {Mode: fs.ModeDir}}
	if _, err := backends.Load(ctx, dir, "backends.yaml"); err == nil {
		t.Errorf("Load accepted a directory")
	}

	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, "backends.yaml"), []byte("default: disk\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if f, err := backends.Load(ctx, os.DirFS(tmp), "backends.yaml"); err != nil || f.Default != "disk" {
		t.Errorf("Load from disk = %+v, %v", f, err)
	}
}

func TestRegistry(t *testing.T) {
	reg := registry(t)
	if got := reg.Names(backends.KindProvider); !reflect.DeepEqual(got, []string{"eks", "existing", "kind"}) {
		t.Errorf("providers = %v", got)
	}
	var dup *backends.DuplicateError
	if err := reg.AddEngine(backends.Entry{Name: "k8s"}); !errors.As(err, &dup) {
		t.Errorf("duplicate engine: %v", err)
	}
	if err := reg.AddProvider(backends.Entry{}); err == nil {
		t.Errorf("a provider with no name was accepted")
	}
	if err := reg.AddProvider(backends.Entry{Name: "bad", Options: func() any { return kindOptions{} }}); err == nil {
		t.Errorf("non-pointer options were accepted")
	}
	if err := reg.AddProvider(backends.Entry{Name: "bad", Options: func() any { s := "x"; return &s }}); err == nil {
		t.Errorf("pointer to a non-struct was accepted")
	}
	if err := reg.AddBlock(backends.BlockDecoder{Name: "t"}); err == nil {
		t.Errorf("a block with no New was accepted")
	}
}

func TestDecodeOptionsNeedTheirOwner(t *testing.T) {
	_, err := backends.Decode("backends.yaml", []byte(`defaults:
  cluster: { options: { region: us-east-1 } }
  engineOptions: { namespace: demo }
`))
	got := messages(t, err)
	want := []string{
		`backends.yaml:2:23: defaults.cluster.options: options need a provider in the same cluster block, so they never apply to another provider`,
		`backends.yaml:3:18: defaults.engineOptions: engineOptions need an engine in the same block, so they never apply to another engine`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
