// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package stackspec is the contract shared by tools that run multi-service
// development environments: a neutral service model (the stack file), the
// interface every engine implements, and the backends that choose a cluster
// and an engine at run time. The repository is pre-release: this package
// exists so the module resolves, and its API arrives with the first release.
package stackspec
