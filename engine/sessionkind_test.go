// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package engine_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/blairham/stack-spec/engine"
)

// kubeSession predates session kinds: it has no Kind method.
type kubeSession struct{}

func (kubeSession) Cluster() engine.Cluster { return engine.Cluster{Provider: "kind", Name: "dev"} }
func (kubeSession) Kubeconfig(context.Context) ([]byte, error) {
	return []byte("apiVersion: v1\nkind: Config\n"), nil
}

type dockerSession struct{}

func (dockerSession) Cluster() engine.Cluster {
	return engine.Cluster{Provider: "docker", Name: "local"}
}

func (dockerSession) Kubeconfig(context.Context) ([]byte, error) {
	return nil, engine.ErrNotKubernetes
}
func (dockerSession) Kind() engine.SessionKind { return engine.SessionDocker }
func (dockerSession) Docker(context.Context) (engine.DockerEndpoint, error) {
	return engine.DockerEndpoint{Host: "unix:///var/run/docker.sock"}, nil
}

var _ engine.DockerSession = dockerSession{}

func TestKindOf(t *testing.T) {
	if k := engine.KindOf(kubeSession{}); k != engine.SessionKubernetes {
		t.Errorf("a session without Kind = %q, want kubernetes", k)
	}
	if k := engine.KindOf(dockerSession{}); k != engine.SessionDocker {
		t.Errorf("docker session = %q", k)
	}
	if _, err := (dockerSession{}).Kubeconfig(t.Context()); !errors.Is(err, engine.ErrNotKubernetes) {
		t.Errorf("docker Kubeconfig = %v", err)
	}
	if got := engine.SessionKinds(); !slices.Equal(
		got,
		[]engine.SessionKind{engine.SessionDocker, engine.SessionKubernetes},
	) {
		t.Errorf("SessionKinds = %v", got)
	}
}

func TestCheckSession(t *testing.T) {
	kubeOnly := engine.Capabilities{}
	dockerOnly := engine.Capabilities{Sessions: []engine.SessionKind{engine.SessionDocker}}
	both := engine.Capabilities{Sessions: []engine.SessionKind{
		engine.SessionKubernetes, engine.SessionDocker, engine.SessionDocker,
	}}
	if got := both.SessionKinds(); !slices.Equal(
		got,
		[]engine.SessionKind{engine.SessionDocker, engine.SessionKubernetes},
	) {
		t.Errorf("SessionKinds = %v", got)
	}
	for _, c := range []struct {
		sess engine.Session
		name string
		want string
		have engine.Capabilities
	}{
		{name: "kubernetes engine on kubernetes", have: kubeOnly, sess: kubeSession{}},
		{name: "both on docker", have: both, sess: dockerSession{}},
		{name: "both on kubernetes", have: both, sess: kubeSession{}},
		{
			name: "kubernetes engine on docker", have: kubeOnly, sess: dockerSession{},
			want: `engine "e" runs on kubernetes sessions, not the docker session from provider "docker"`,
		},
		{
			name: "docker engine on kubernetes", have: dockerOnly, sess: kubeSession{},
			want: `engine "e" runs on docker sessions, not the kubernetes session from provider "kind"`,
		},
	} {
		err := engine.CheckSession("e", c.have, c.sess)
		if c.want == "" {
			if err != nil {
				t.Errorf("%s: %v", c.name, err)
			}
			continue
		}
		var se *engine.SessionKindError
		if !errors.As(err, &se) || err.Error() != c.want {
			t.Errorf("%s: %v\nwant %s", c.name, err, c.want)
		}
	}
}

type plainDriver struct{}

func (plainDriver) Name() string                    { return "plain" }
func (plainDriver) Options() any                    { return nil }
func (plainDriver) Open(any) (engine.Engine, error) { return nil, nil } //nolint:nilnil // never opened

type kindedDriver struct {
	plainDriver
	kinds []engine.SessionKind
}

func (d kindedDriver) Sessions() []engine.SessionKind { return d.kinds }

func TestSessionsOf(t *testing.T) {
	for _, c := range []struct {
		name string
		d    engine.Driver
		want []engine.SessionKind
	}{
		{"no Sessions method", plainDriver{}, []engine.SessionKind{engine.SessionKubernetes}},
		{"empty", kindedDriver{}, []engine.SessionKind{engine.SessionKubernetes}},
		{"docker", kindedDriver{kinds: []engine.SessionKind{engine.SessionDocker}}, []engine.SessionKind{engine.SessionDocker}},
		{
			"both, sorted",
			kindedDriver{kinds: []engine.SessionKind{engine.SessionKubernetes, engine.SessionDocker}},
			[]engine.SessionKind{engine.SessionDocker, engine.SessionKubernetes},
		},
	} {
		if got := engine.SessionsOf(c.d); !slices.Equal(got, c.want) {
			t.Errorf("%s: SessionsOf = %v, want %v", c.name, got, c.want)
		}
	}
}
