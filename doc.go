// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package stackspec is the contract shared by tools that run multi-service
// development environments. It holds no code; the contract is in its
// packages:
//
//   - stack: the neutral service model (stack.yaml), with strict decoding,
//     merging, validation that reports every problem, and engine blocks.
//   - engine: the interface every engine implements, its typed capabilities,
//     errors and progress events, and a registry of engine drivers.
//   - backends: backends.yaml, the flags that override it, and resolving
//     both into one choice of cluster provider, engine and options, recording
//     which layer set each value.
//   - conformance: the suite engines and providers run against themselves.
//
// The module is v0: breaking changes are allowed until it is proven by two
// engines and a consumer.
package stackspec
