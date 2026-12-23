// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package stack_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/blairham/stack-spec/stack"
)

func file(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }

func TestLoadMergesLocalFile(t *testing.T) {
	root := fstest.MapFS{
		"stack.yaml": file(`name: demo
services:
  web:
    image: example.dev/web:1
    ports: [8080, 9090]
    environment: { LOG_LEVEL: info, MODE: prod }
    readiness: { http: { port: 8080, path: /healthz } }
  db:
    image: postgres:17
`),
		"stack.local.yaml": file(`services:
  web:
    image: example.dev/web:dev
    ports: [3000]
    environment: { MODE: dev }
    readiness: { tcp: { port: 3000 } }
  cache:
    image: valkey:8
`),
	}
	s, err := stack.Load(t.Context(), stack.LoadOptions{Root: root})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := sortedNames(s); !reflect.DeepEqual(got, []string{"cache", "db", "web"}) {
		t.Errorf("services = %v", got)
	}
	web := s.Services["web"]
	if web.Image != "example.dev/web:dev" {
		t.Errorf("image = %q", web.Image)
	}
	if !reflect.DeepEqual(web.Ports, []stack.Port{{Container: 3000}}) {
		t.Errorf("ports = %+v: a later list replaces the earlier one", web.Ports)
	}
	if !reflect.DeepEqual(web.Environment, map[string]string{"LOG_LEVEL": "info", "MODE": "dev"}) {
		t.Errorf("environment = %v: maps merge by key", web.Environment)
	}
	if web.Readiness.HTTP != nil || web.Readiness.TCP == nil {
		t.Errorf("readiness = %+v: a nested mapping is replaced whole", web.Readiness)
	}
	if s.Name != "demo" {
		t.Errorf("name = %q", s.Name)
	}
	if err := stack.Validate(s); err != nil {
		t.Errorf("Validate(merged): %v", err)
	}
}

func TestLoadLocatesMergedProblems(t *testing.T) {
	root := fstest.MapFS{
		"stack.yaml":       file("services:\n  web:\n    image: x\n    ports: [80, 81, 82]\n"),
		"stack.local.yaml": file("services:\n  web:\n    replicas: -1\n"),
	}
	s, err := stack.Load(t.Context(), stack.LoadOptions{Root: root})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	got := problems(t, stack.Validate(s))
	want := []string{"stack.local.yaml:3:5: services.web.replicas: cannot be negative"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems = %q, want %q", got, want)
	}
}

func TestLoadReportsProblemsFromEveryFile(t *testing.T) {
	root := fstest.MapFS{
		"stack.yaml":       file("services:\n  web: { image: x, flavor: red }\n"),
		"stack.local.yaml": file("services:\n  web: { replica: 2 }\n"),
	}
	_, err := stack.Load(t.Context(), stack.LoadOptions{Root: root})
	got := problems(t, err)
	want := []string{
		`stack.local.yaml:2:10: services.web.replica: unknown field "replica"`,
		`stack.yaml:2:20: services.web.flavor: unknown field "flavor"`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestLoadFiles(t *testing.T) {
	root := fstest.MapFS{
		"stack.yaml":      file("services: { web: { image: base } }\n"),
		"ci/override.yml": file("services: { web: { image: ci } }\n"),
	}
	ctx := t.Context()

	s, err := stack.Load(ctx, stack.LoadOptions{Root: root})
	if err != nil || s.Services["web"].Image != "base" {
		t.Fatalf("Load without a local file = %v, %v", s, err)
	}

	s, err = stack.Load(
		ctx,
		stack.LoadOptions{Root: root, Files: []string{"stack.yaml", "ci/override.yml", "absent.yaml"}},
	)
	if err != nil || s.Services["web"].Image != "ci" {
		t.Fatalf("Load with explicit files = %v, %v", s, err)
	}

	_, err = stack.Load(ctx, stack.LoadOptions{Root: root, Files: []string{"absent.yaml"}})
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing first file: err = %v, want fs.ErrNotExist", err)
	}

	_, err = stack.Load(ctx, stack.LoadOptions{Root: root, Files: []string{"stack.yaml", "../outside.yaml"}})
	if got := problems(t, err); len(got) != 1 || !strings.Contains(got[0], "inside the root") {
		t.Errorf("a file outside the root: %q", got)
	}

	if _, err := stack.Load(ctx, stack.LoadOptions{}); !errors.Is(err, stack.ErrNoRoot) {
		t.Errorf("no root: err = %v, want ErrNoRoot", err)
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := stack.Load(canceled, stack.LoadOptions{Root: root}); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: err = %v, want context.Canceled", err)
	}
}

func TestLoadFromDisk(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(
		filepath.Join(dir, "stack.yaml"),
		[]byte("services: { web: { image: x } }\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	s, err := stack.Load(t.Context(), stack.LoadOptions{Root: os.DirFS(dir)})
	if err != nil || s.Services["web"].Image != "x" {
		t.Fatalf("Load = %v, %v", s, err)
	}
}

func sortedNames(s *stack.Stack) []string {
	names := make([]string, 0, len(s.Services))
	for n := range s.Services {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}
