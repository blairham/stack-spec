// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package stack_test

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/blairham/stack-spec/stack"
)

// contentOf strips what Encode does not carry (locations, block nodes) so
// two stacks compare by content; blocks compare by their decoded contents.
func contentOf(t *testing.T, s *stack.Stack) map[string]any {
	t.Helper()
	blocks := func(m map[stack.BlockKind]stack.Block) map[stack.BlockKind]map[string]any {
		if m == nil {
			return nil
		}
		out := map[stack.BlockKind]map[string]any{}
		for k, b := range m {
			var v map[string]any
			if err := b.Decode(&v); err != nil {
				t.Fatalf("block %s: %v", k, err)
			}
			out[k] = v
		}
		return out
	}
	svcs := map[string]any{}
	for name, svc := range s.Services {
		sb := blocks(svc.Blocks)
		svc.Blocks = nil
		svcs[name] = []any{svc, sb}
	}
	return map[string]any{
		"name": s.Name, "version": s.Version, "services": svcs, "blocks": blocks(s.Blocks),
	}
}

func TestEncodeRoundTrips(t *testing.T) {
	cases := map[string]string{
		"full": full,
		"exec probe and tcp": `apiVersion: v1alpha1
services:
  db:
    image: example.dev/db
    environment: {}
    ports: []
    readiness:
      tcp: { port: db }
      exec: [pg_isready, -q]
      timeout: 1m30s
    dependsOn:
      cache: {}
  cache:
    image: example.dev/cache
    replicas: 0
    ports:
      - { container: 53, protocol: udp }
`,
	}
	for name, doc := range cases {
		t.Run(name, func(t *testing.T) {
			s1, err := stack.Decode("in.yaml", []byte(doc))
			if err != nil {
				t.Fatal(err)
			}
			b1, err := stack.Encode(s1)
			if err != nil {
				t.Fatal(err)
			}
			s2, err := stack.Decode("out.yaml", b1)
			if err != nil {
				t.Fatalf("decoding the encoded stack: %v\n%s", err, b1)
			}
			if got, want := contentOf(t, s2), contentOf(t, s1); !reflect.DeepEqual(got, want) {
				t.Errorf("round trip changed the stack:\n got %#v\nwant %#v\n%s", got, want, b1)
			}
			b2, err := stack.Encode(s2)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(b1, b2) {
				t.Errorf("encoding is not stable:\n%s\n---\n%s", b1, b2)
			}
		})
	}
}

// TestEncodeDetectsChange proves the comparison can fail: a stack that
// differs in one field does not compare equal.
func TestEncodeDetectsChange(t *testing.T) {
	s1, err := stack.Decode("in.yaml", []byte(full))
	if err != nil {
		t.Fatal(err)
	}
	b, err := stack.Encode(s1)
	if err != nil {
		t.Fatal(err)
	}
	s2, err := stack.Decode("out.yaml", b)
	if err != nil {
		t.Fatal(err)
	}
	web := s2.Services["web"]
	web.Image = "example.dev/web:other"
	s2.Services["web"] = web
	if reflect.DeepEqual(contentOf(t, s1), contentOf(t, s2)) {
		t.Fatal("a changed image compared equal")
	}
}

func TestEncodeDefaultsVersion(t *testing.T) {
	b, err := stack.Encode(&stack.Stack{Services: map[string]stack.Service{"web": {Image: "example.dev/web"}}})
	if err != nil {
		t.Fatal(err)
	}
	s, err := stack.Decode("out.yaml", b)
	if err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	if s.Version != stack.APIVersion || s.Services["web"].Image != "example.dev/web" {
		t.Errorf("got %+v from\n%s", s, b)
	}
}
