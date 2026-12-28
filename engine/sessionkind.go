// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// SessionKind says what a [Session] connects to.
type SessionKind string

// The session kinds.
const (
	// SessionKubernetes is a Kubernetes cluster, reached through
	// [Session.Kubeconfig]. A session that does not say otherwise is one.
	SessionKubernetes SessionKind = "kubernetes"
	// SessionDocker is a container runtime with a Docker API, reached
	// through [DockerSession.Docker]. Its Kubeconfig returns
	// [ErrNotKubernetes].
	SessionDocker SessionKind = "docker"
)

// SessionKinds returns every session kind, sorted.
func SessionKinds() []SessionKind { return []SessionKind{SessionDocker, SessionKubernetes} }

// KindedSession is a [Session] that says what it connects to.
type KindedSession interface {
	Session
	Kind() SessionKind
}

// KindOf returns the kind of s: what its Kind method says, or
// [SessionKubernetes] for a session without one, so every session written
// before session kinds existed is a Kubernetes one.
func KindOf(s Session) SessionKind {
	if k, ok := s.(KindedSession); ok {
		return k.Kind()
	}
	return SessionKubernetes
}

// KindedDriver is a [Driver] that says which kinds of session its engines
// run on before one is opened, so a host can register the engine (a
// backends entry's Sessions) without options or the machine's tools. It
// says what [Capabilities.Sessions] of its engines would.
type KindedDriver interface {
	Driver
	Sessions() []SessionKind
}

// SessionsOf returns the session kinds d's engines run on, sorted: what its
// Sessions method says, or [SessionKubernetes] alone for a driver without
// one, so every driver written before session kinds existed is a
// Kubernetes one.
func SessionsOf(d Driver) []SessionKind {
	if k, ok := d.(KindedDriver); ok {
		return Capabilities{Sessions: k.Sessions()}.SessionKinds()
	}
	return []SessionKind{SessionKubernetes}
}

// DockerSession is a session of kind [SessionDocker]: a connection to a
// container runtime's Docker API instead of a Kubernetes cluster.
type DockerSession interface {
	KindedSession
	// Docker returns how to reach the Docker API. It is the engine's only
	// way in; the engine never reads DOCKER_HOST or a Docker context.
	Docker(ctx context.Context) (DockerEndpoint, error)
}

// DockerEndpoint is where a Docker API listens and how to trust it.
type DockerEndpoint struct {
	// TLS is nil for a local socket or a plain connection.
	TLS *DockerTLS
	// Host is the API address, as DOCKER_HOST spells it:
	// "unix:///var/run/docker.sock", "tcp://host:2376" or "ssh://user@host".
	Host string
}

// DockerTLS is the PEM material for a TLS Docker endpoint.
type DockerTLS struct {
	// CA verifies the daemon's certificate; empty means the system roots.
	CA []byte
	// Cert and Key are the client's certificate and key; both or neither.
	Cert, Key []byte
}

// Accepts reports whether an engine with these capabilities runs on
// sessions of kind k. Capabilities that name no session kinds accept only
// [SessionKubernetes].
func (c Capabilities) Accepts(k SessionKind) bool {
	return slices.Contains(c.SessionKinds(), k)
}

// SessionKinds returns the session kinds accepted, sorted: Sessions, or
// [SessionKubernetes] alone when Sessions is empty.
func (c Capabilities) SessionKinds() []SessionKind {
	if len(c.Sessions) == 0 {
		return []SessionKind{SessionKubernetes}
	}
	out := slices.Clone(c.Sessions)
	slices.Sort(out)
	return slices.Compact(out)
}

// SessionKindError is a session of a kind the engine does not run on, such
// as a Kubernetes-only engine handed a docker session.
type SessionKindError struct {
	Engine string
	// Provider is the session's provider, from its [Cluster]; empty when
	// unknown.
	Provider string
	Session  SessionKind
	Accepts  []SessionKind
}

func (e *SessionKindError) Error() string {
	from := ""
	if e.Provider != "" {
		from = fmt.Sprintf(" from provider %q", e.Provider)
	}
	accepts := make([]string, len(e.Accepts))
	for i, k := range e.Accepts {
		accepts[i] = string(k)
	}
	return fmt.Sprintf("engine %q runs on %s sessions, not the %s session%s",
		e.Engine, strings.Join(accepts, " or "), e.Session, from)
}

// CheckSession returns a [*SessionKindError] when an engine named name,
// with capabilities have, cannot run on sess, and nil when it can. An
// engine's [Engine.Check] calls it beside [CheckStack], so a mismatch is
// refused before anything runs.
func CheckSession(name string, have Capabilities, sess Session) error {
	k := KindOf(sess)
	if have.Accepts(k) {
		return nil
	}
	return &SessionKindError{
		Engine: name, Provider: sess.Cluster().Provider, Session: k, Accepts: have.SessionKinds(),
	}
}
