// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package stack

// Validate checks a stack and returns every problem it finds as a [*ValidationError],
// or nil. It does not stop at the first problem. It checks what the model
// alone can know: names, references between services (dependencies, probe
// ports), dependency cycles, quantities, ports, paths that would leave the
// root, and that each service has an image or a build. Whether an engine can
// honor a block is the engine's check, not this one.
func Validate(s *Stack) error {
	_ = s
	return errNotImplemented
}
