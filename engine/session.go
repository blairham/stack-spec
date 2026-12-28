// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package engine

import "context"

// Session is a connection to the cluster an environment runs on. The caller
// opens it, through whatever cluster provider it uses, and closes it; an
// engine only uses it. This package defines the least an engine needs so it
// does not depend on any cluster library.
//
// A session has a kind ([KindOf]): a Kubernetes cluster unless it is a
// [KindedSession] that says otherwise, such as a [DockerSession].
type Session interface {
	// Cluster identifies the cluster, or for a docker session the runtime.
	Cluster() Cluster
	// Kubeconfig returns a kubeconfig for the cluster, scoped to one context.
	// It is the engine's only way in; the engine never reads a kubeconfig
	// from disk or the environment. A session that is not a Kubernetes one
	// returns [ErrNotKubernetes].
	Kubeconfig(ctx context.Context) ([]byte, error)
}

// Cluster identifies a cluster, and which provider made it.
type Cluster struct {
	// Provider is the cluster provider's registered name.
	Provider string
	// Name is the cluster's name within its provider.
	Name string
	// ID is stable for the cluster's lifetime, so an engine can refuse to
	// act on an environment recorded against a different cluster.
	ID string
}
