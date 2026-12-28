// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package rpc

import (
	"time"

	"github.com/blairham/stack-spec/engine"
	"github.com/blairham/stack-spec/plugin/enginev1"
	"github.com/blairham/stack-spec/stack"
)

func toCapabilities(c engine.Capabilities) *enginev1.Capabilities {
	out := &enginev1.Capabilities{}
	for _, f := range c.Features {
		out.Features = append(out.Features, string(f))
	}
	for _, b := range c.Blocks {
		out.Blocks = append(out.Blocks, string(b))
	}
	for _, s := range c.Sessions {
		out.Sessions = append(out.Sessions, string(s))
	}
	return out
}

func fromCapabilities(c *enginev1.Capabilities) engine.Capabilities {
	var out engine.Capabilities
	for _, f := range c.GetFeatures() {
		out.Features = append(out.Features, engine.Feature(f))
	}
	for _, b := range c.GetBlocks() {
		out.Blocks = append(out.Blocks, stack.BlockKind(b))
	}
	for _, s := range c.GetSessions() {
		out.Sessions = append(out.Sessions, engine.SessionKind(s))
	}
	return out
}

func toEvent(e engine.Event) *enginev1.Event {
	var t int64
	if !e.Time.IsZero() {
		t = e.Time.UnixNano()
	}
	return &enginev1.Event{Time: t, Phase: string(e.Phase), Service: e.Service, Message: e.Message}
}

func fromEvent(e *enginev1.Event) engine.Event {
	var t time.Time
	if e.GetTime() != 0 {
		t = time.Unix(0, e.GetTime())
	}
	return engine.Event{Time: t, Phase: engine.Phase(e.GetPhase()), Service: e.GetService(), Message: e.GetMessage()}
}

func toCluster(c engine.Cluster) *enginev1.Cluster {
	return &enginev1.Cluster{Provider: c.Provider, Name: c.Name, Id: c.ID}
}

func fromCluster(c *enginev1.Cluster) engine.Cluster {
	return engine.Cluster{Provider: c.GetProvider(), Name: c.GetName(), ID: c.GetId()}
}

func toEndpoints(eps []engine.Endpoint) []*enginev1.Endpoint {
	out := make([]*enginev1.Endpoint, 0, len(eps))
	for _, e := range eps {
		out = append(out, &enginev1.Endpoint{Service: e.Service, Url: e.URL, Port: &enginev1.Port{
			Name: e.Port.Name, Protocol: string(e.Port.Protocol),
			Container: int64(e.Port.Container), Host: int64(e.Port.Host),
		}})
	}
	return out
}

func fromEndpoints(eps []*enginev1.Endpoint) []engine.Endpoint {
	if len(eps) == 0 {
		return nil
	}
	out := make([]engine.Endpoint, 0, len(eps))
	for _, e := range eps {
		p := e.GetPort()
		out = append(out, engine.Endpoint{Service: e.GetService(), URL: e.GetUrl(), Port: stack.Port{
			Name: p.GetName(), Protocol: stack.Protocol(p.GetProtocol()),
			Container: int(p.GetContainer()), Host: int(p.GetHost()),
		}})
	}
	return out
}

func toEnvironment(e *engine.Environment) *enginev1.Environment {
	if e == nil {
		return nil
	}
	return &enginev1.Environment{
		Ref: toRef(e.Ref), Engine: e.Engine, Cluster: toCluster(e.Cluster), Endpoints: toEndpoints(e.Endpoints),
	}
}

func fromEnvironment(e *enginev1.Environment) *engine.Environment {
	return &engine.Environment{
		Ref: fromRef(e.GetRef()), Engine: e.GetEngine(), Cluster: fromCluster(e.GetCluster()),
		Endpoints: fromEndpoints(e.GetEndpoints()),
	}
}

func toStatusReply(s *engine.Status) *enginev1.StatusReply {
	out := &enginev1.StatusReply{Ref: toRef(s.Ref)}
	for _, svc := range s.Services {
		out.Services = append(out.Services, &enginev1.ServiceStatus{
			Name: svc.Name, State: string(svc.State), Message: svc.Message,
			Replicas: int64(svc.Replicas), Ready: int64(svc.Ready),
		})
	}
	return out
}

func fromStatusReply(s *enginev1.StatusReply) *engine.Status {
	out := &engine.Status{Ref: fromRef(s.GetRef())}
	for _, svc := range s.GetServices() {
		out.Services = append(out.Services, engine.ServiceStatus{
			Name: svc.GetName(), State: engine.State(svc.GetState()), Message: svc.GetMessage(),
			Replicas: int(svc.GetReplicas()), Ready: int(svc.GetReady()),
		})
	}
	return out
}

func toDescribeReply(d *engine.Description) *enginev1.DescribeReply {
	out := &enginev1.DescribeReply{Ref: toRef(d.Ref)}
	for _, svc := range d.Services {
		out.Services = append(out.Services, &enginev1.ServiceDescription{Name: svc.Name, Objects: svc.Objects})
	}
	return out
}

func fromDescribeReply(d *enginev1.DescribeReply) *engine.Description {
	out := &engine.Description{Ref: fromRef(d.GetRef())}
	for _, svc := range d.GetServices() {
		out.Services = append(out.Services, engine.ServiceDescription{Name: svc.GetName(), Objects: svc.GetObjects()})
	}
	return out
}
