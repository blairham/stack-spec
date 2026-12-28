// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package dial_test

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/blairham/stack-spec/engine"
	"github.com/blairham/stack-spec/plugin/serve"
	"github.com/blairham/stack-spec/stack"
)

// servePlugin makes the test binary its own plugin: launched by a host, it
// serves the fake engine instead of running the tests.
func servePlugin() bool {
	if !serve.Launched() {
		return false
	}
	serve.Engine(fakeDriver{})
	return true
}

// fakeOptions are the fake engine's options.
type fakeOptions struct {
	Greeting string `yaml:"greeting"`
}

type fakeDriver struct{}

func (fakeDriver) Name() string { return "fake" }
func (fakeDriver) Options() any { return &fakeOptions{} }

// Sessions makes the fake an engine.KindedDriver, matching its engines'
// capabilities.
func (fakeDriver) Sessions() []engine.SessionKind { return engine.SessionKinds() }

func (fakeDriver) Open(o any) (engine.Engine, error) {
	opts, _ := o.(*fakeOptions) //nolint:errcheck // nil means defaults
	if opts == nil {
		opts = &fakeOptions{}
	}
	if opts.Greeting == "refuse" {
		return nil, fmt.Errorf("refusing to open")
	}
	return &fakeEngine{opts: *opts, envs: map[engine.Ref]*fakeEnv{}}, nil
}

type fakeEnv struct {
	session  string
	replicas int
}

// fakeEngine keeps the engine contract in memory. Describe reports what the
// session carried, so a test sees the session cross the wire.
type fakeEngine struct {
	envs map[engine.Ref]*fakeEnv
	opts fakeOptions
	mu   sync.Mutex
}

func (*fakeEngine) Name() string { return "fake" }

func (*fakeEngine) Capabilities() engine.Capabilities {
	return engine.Capabilities{
		Features: []engine.Feature{
			engine.FeatureExec, engine.FeatureKill, engine.FeatureLogs,
			engine.FeatureReadiness, engine.FeatureRestart, engine.FeatureScale,
		},
		Blocks:   []stack.BlockKind{stack.Compose},
		Sessions: engine.SessionKinds(),
	}
}

func (f *fakeEngine) Check(_ context.Context, s *stack.Stack, sess engine.Session) error {
	if err := engine.CheckSession(f.Name(), f.Capabilities(), sess); err != nil {
		return err
	}
	return engine.CheckStack(f.Name(), f.Capabilities(), s)
}

// describeSession is what a session carried, as text.
func describeSession(ctx context.Context, sess engine.Session) string {
	c := sess.Cluster()
	out := fmt.Sprintf("%s/%s/%s %s", c.Provider, c.Name, c.ID, engine.KindOf(sess))
	if ds, ok := sess.(engine.DockerSession); ok {
		ep, err := ds.Docker(ctx)
		if err != nil {
			return out + " docker-error:" + err.Error()
		}
		out += " docker:" + ep.Host
		if ep.TLS != nil {
			out += " tls:" + string(ep.TLS.CA)
		}
	}
	kc, err := sess.Kubeconfig(ctx)
	if err != nil {
		return out + " kubeconfig-error:" + err.Error()
	}
	return out + " kubeconfig:" + string(kc)
}

func (f *fakeEngine) Up(
	ctx context.Context, s *stack.Stack, sess engine.Session, ref engine.Ref, opts engine.UpOptions,
) (*engine.Environment, error) {
	if err := f.Check(ctx, s, sess); err != nil {
		return nil, err
	}
	if opts.Events != nil {
		opts.Events.Event(engine.Event{
			Phase: engine.PhaseApply, Service: "web", Message: f.opts.Greeting, Time: time.Unix(5, 0),
		})
		opts.Events.Event(engine.Event{Phase: engine.PhaseDone})
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.envs[ref] = &fakeEnv{replicas: 1, session: describeSession(ctx, sess)}
	return &engine.Environment{
		Ref: ref, Engine: f.Name(), Cluster: sess.Cluster(),
		Endpoints: []engine.Endpoint{{
			Service: "web", URL: "http://127.0.0.1:8080",
			Port: stack.Port{Name: "main", Container: 8080, Host: 8080, Protocol: stack.TCP},
		}},
	}, nil
}

func (f *fakeEngine) Down(_ context.Context, _ engine.Session, ref engine.Ref, opts engine.DownOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.envs, ref)
	if opts.Events != nil {
		opts.Events.Event(engine.Event{Phase: engine.PhaseRemove, Message: fmt.Sprint("keep=", opts.KeepVolumes)})
	}
	return nil
}

func (f *fakeEngine) env(ref engine.Ref) (*fakeEnv, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	e, ok := f.envs[ref]
	if !ok {
		return nil, engine.ErrNotFound
	}
	return e, nil
}

func (f *fakeEngine) svc(s engine.ServiceRef) (*fakeEnv, error) {
	if s.Service != "web" {
		return nil, engine.ErrNotFound
	}
	return f.env(s.Env)
}

func (f *fakeEngine) Status(_ context.Context, _ engine.Session, ref engine.Ref) (*engine.Status, error) {
	e, err := f.env(ref)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return &engine.Status{Ref: ref, Services: []engine.ServiceStatus{
		{Name: "web", State: engine.StateReady, Replicas: e.replicas, Ready: e.replicas},
	}}, nil
}

func (f *fakeEngine) Describe(_ context.Context, _ engine.Session, ref engine.Ref) (*engine.Description, error) {
	e, err := f.env(ref)
	if err != nil {
		return nil, err
	}
	return &engine.Description{Ref: ref, Services: []engine.ServiceDescription{
		{Name: "web", Objects: []string{"container/web", "session " + e.session}},
	}}, nil
}

func (f *fakeEngine) Endpoints(_ context.Context, _ engine.Session, ref engine.Ref) ([]engine.Endpoint, error) {
	if _, err := f.env(ref); err != nil {
		return nil, err
	}
	return []engine.Endpoint{{
		Service: "web", URL: "http://127.0.0.1:8080",
		Port: stack.Port{Name: "main", Container: 8080, Host: 8080, Protocol: stack.TCP},
	}}, nil
}

func (f *fakeEngine) Scale(_ context.Context, _ engine.Session, s engine.ServiceRef, n int) error {
	e, err := f.svc(s)
	if err == nil {
		f.mu.Lock()
		e.replicas = n
		f.mu.Unlock()
	}
	return err
}

func (f *fakeEngine) Restart(_ context.Context, _ engine.Session, s engine.ServiceRef) error {
	_, err := f.svc(s)
	return err
}

func (f *fakeEngine) Kill(_ context.Context, _ engine.Session, s engine.ServiceRef, o engine.KillOptions) error {
	if o.Replica != nil && *o.Replica > 9 {
		return fmt.Errorf("no replica %d", *o.Replica)
	}
	_, err := f.svc(s)
	return err
}

func (f *fakeEngine) Logs(
	_ context.Context, _ engine.Session, s engine.ServiceRef, o engine.LogOptions, w io.Writer,
) error {
	if _, err := f.svc(s); err != nil {
		return err
	}
	_, err := fmt.Fprintf(w, "listening tail=%d follow=%v\n", o.Tail, o.Follow)
	return err
}

// Exec runs a tiny command language: "echo" copies standard input to
// standard output, "fail" writes to standard error and exits 3.
func (f *fakeEngine) Exec(
	_ context.Context, _ engine.Session, s engine.ServiceRef, req engine.ExecRequest,
) (*engine.ExecResult, error) {
	if _, err := f.svc(s); err != nil {
		return nil, err
	}
	switch strings.Join(req.Command, " ") {
	case "echo":
		if _, err := io.Copy(req.Stdout, req.Stdin); err != nil {
			return nil, err
		}
		return &engine.ExecResult{}, nil
	case "fail":
		fmt.Fprint(req.Stderr, "broken")
		return &engine.ExecResult{ExitCode: 3}, nil
	default:
		return &engine.ExecResult{}, nil
	}
}

func (f *fakeEngine) Ready(_ context.Context, _ engine.Session, s engine.ServiceRef) (bool, error) {
	_, err := f.svc(s)
	return err == nil, err
}
