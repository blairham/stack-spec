// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package stack_test

import (
	"os"
	"strings"
	"testing"

	"github.com/blairham/stack-spec/stack"
)

// TestREADMEExample keeps the README's stack file valid.
func TestREADMEExample(t *testing.T) {
	data, err := os.ReadFile("../README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(data), "```yaml\n")
	if !ok {
		t.Fatal("README.md has no yaml example")
	}
	example, _, _ := strings.Cut(rest, "```")
	s, err := stack.Decode("README.md", []byte(example))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if err := stack.Validate(s); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}
