// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package rpc

import (
	"context"

	"github.com/blairham/stack-spec/engine"
	"github.com/blairham/stack-spec/plugin/enginev1"
)

// toSession mints s as data for one call: a kubernetes session's
// kubeconfig, or a docker session's endpoint. An error from the session
// travels with it, for the plugin to return when the engine asks.
func toSession(ctx context.Context, s engine.Session) *enginev1.Session {
	if s == nil {
		return nil
	}
	c := s.Cluster()
	out := &enginev1.Session{
		Kind:    string(engine.KindOf(s)),
		Cluster: &enginev1.Cluster{Provider: c.Provider, Name: c.Name, Id: c.ID},
	}
	if ds, ok := s.(engine.DockerSession); ok && engine.KindOf(s) == engine.SessionDocker {
		ep, err := ds.Docker(ctx)
		if err != nil {
			out.DockerError = toError(err)
		} else {
			out.Docker = &enginev1.DockerEndpoint{Host: ep.Host}
			if t := ep.TLS; t != nil {
				out.Docker.Tls, out.Docker.Ca, out.Docker.Cert, out.Docker.Key = true, t.CA, t.Cert, t.Key
			}
		}
	}
	kc, err := s.Kubeconfig(ctx)
	if err != nil {
		out.KubeconfigError = toError(err)
	} else {
		out.Kubeconfig = kc
	}
	return out
}

// fromSession is the session a call carried, as an engine.Session: a
// kubernetes one, or a docker one when its kind says so.
func fromSession(s *enginev1.Session) engine.Session {
	base := wireSession{s: s}
	if engine.SessionKind(s.GetKind()) == engine.SessionDocker {
		return wireDocker{base}
	}
	return base
}

// wireSession is a session received over the wire.
type wireSession struct{ s *enginev1.Session }

func (w wireSession) Cluster() engine.Cluster {
	c := w.s.GetCluster()
	return engine.Cluster{Provider: c.GetProvider(), Name: c.GetName(), ID: c.GetId()}
}

func (w wireSession) Kind() engine.SessionKind {
	if k := w.s.GetKind(); k != "" {
		return engine.SessionKind(k)
	}
	return engine.SessionKubernetes
}

func (w wireSession) Kubeconfig(context.Context) ([]byte, error) {
	if e := w.s.GetKubeconfigError(); e != nil {
		return nil, fromError(e)
	}
	return w.s.GetKubeconfig(), nil
}

// wireDocker is a docker session received over the wire.
type wireDocker struct{ wireSession }

func (w wireDocker) Docker(context.Context) (engine.DockerEndpoint, error) {
	if e := w.s.GetDockerError(); e != nil {
		return engine.DockerEndpoint{}, fromError(e)
	}
	d := w.s.GetDocker()
	ep := engine.DockerEndpoint{Host: d.GetHost()}
	if d.GetTls() {
		ep.TLS = &engine.DockerTLS{CA: d.GetCa(), Cert: d.GetCert(), Key: d.GetKey()}
	}
	return ep, nil
}

func toRef(r engine.Ref) *enginev1.Ref { return &enginev1.Ref{Name: r.Name, Owner: r.Owner} }

func fromRef(r *enginev1.Ref) engine.Ref { return engine.Ref{Name: r.GetName(), Owner: r.GetOwner()} }

func toServiceRef(s engine.ServiceRef) *enginev1.ServiceRef {
	return &enginev1.ServiceRef{Env: toRef(s.Env), Service: s.Service}
}

func fromServiceRef(s *enginev1.ServiceRef) engine.ServiceRef {
	return engine.ServiceRef{Env: fromRef(s.GetEnv()), Service: s.GetService()}
}

func toReplica(i *int) *enginev1.Replica {
	if i == nil {
		return nil
	}
	return &enginev1.Replica{Index: int64(*i)}
}

func fromReplica(r *enginev1.Replica) *int {
	if r == nil {
		return nil
	}
	i := int(r.GetIndex())
	return &i
}
