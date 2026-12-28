// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package conformance

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/blairham/stack-spec/backends"
	"github.com/blairham/stack-spec/engine"
	"github.com/blairham/stack-spec/stack"
)

// recorder is a tester that records what the suite reports instead of
// failing the real test, so these tests can check the suite catches faults.
type recorder struct {
	ctx     context.Context
	results map[string]string
	path    string
	failed  bool
}

// stop unwinds a check after Fatalf or Skipf, as runtime.Goexit does for a
// real test.
type stop struct{}

func newRecorder(t *testing.T) *recorder {
	t.Helper()
	return &recorder{ctx: t.Context(), results: map[string]string{}}
}

func (r *recorder) Helper()                  {}
func (r *recorder) Context() context.Context { return r.ctx }

func (r *recorder) Errorf(format string, args ...any) {
	r.failed = true
	r.results[r.path] = "fail: " + fmt.Sprintf(format, args...)
}

func (r *recorder) Fatalf(format string, args ...any) {
	r.Errorf(format, args...)
	panic(stop{})
}

func (r *recorder) Skipf(format string, args ...any) {
	r.results[r.path] = "skip: " + fmt.Sprintf(format, args...)
	panic(stop{})
}

func (r *recorder) Run(name string, f func(tester)) bool {
	sub := &recorder{ctx: r.ctx, results: r.results, path: strings.TrimPrefix(r.path+"/"+name, "/")}
	sub.results[sub.path] = "pass"
	guard(func() { f(sub) })
	r.failed = r.failed || sub.failed
	return !sub.failed
}

func guard(f func()) {
	defer func() {
		if v := recover(); v != nil {
			if _, ok := v.(stop); !ok {
				panic(v)
			}
		}
	}()
	f()
}

// outcomes runs a suite against a recorder and returns each check's result.
func outcomes(t *testing.T, run func(tester)) map[string]string {
	t.Helper()
	r := newRecorder(t)
	guard(func() { run(r) })
	if len(r.results) == 0 && !r.failed {
		t.Fatalf("the suite ran no checks")
	}
	return r.results
}

func failures(results map[string]string) []string {
	var out []string
	for name, res := range results {
		if strings.HasPrefix(res, "fail") {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// fakeEngine is an in-memory engine that keeps the contract unless a fault
// is set, in which case it breaks it in that one way.
type fakeEngine struct {
	envs     map[engine.Ref]*fakeEnv
	name     string
	fault    string
	features []engine.Feature
	sessions []engine.SessionKind
}

type fakeEnv struct {
	web      stack.Service
	replicas int
}

type fakeDriver struct{ eng *fakeEngine }

func (d fakeDriver) Name() string                    { return "fake" }
func (d fakeDriver) Options() any                    { return nil }
func (d fakeDriver) Open(any) (engine.Engine, error) { return d.eng, nil }

func allFeatures() []engine.Feature {
	return []engine.Feature{
		engine.FeatureExec, engine.FeatureFiles, engine.FeatureFSGroup, engine.FeatureInit,
		engine.FeatureKill, engine.FeatureLogs, engine.FeatureReadiness, engine.FeatureRestart,
		engine.FeatureScale, engine.FeatureSidecars, engine.FeatureVolumes,
	}
}

func newFake(fault string) *fakeEngine {
	return &fakeEngine{name: "fake", fault: fault, envs: map[engine.Ref]*fakeEnv{}, features: allFeatures()}
}

func (f *fakeEngine) Name() string {
	if f.fault == "name" {
		return "other"
	}
	return f.name
}

func (f *fakeEngine) Capabilities() engine.Capabilities {
	feats := slices.Clone(f.features)
	if f.fault == "unsorted" {
		slices.Reverse(feats)
	}
	return engine.Capabilities{Features: feats, Blocks: []stack.BlockKind{stack.Compose}, Sessions: f.sessions}
}

func (f *fakeEngine) Check(_ context.Context, s *stack.Stack, sess engine.Session) error {
	if f.fault == "check" {
		return nil
	}
	if f.fault != "session" {
		if err := engine.CheckSession(f.name, f.Capabilities(), sess); err != nil {
			return err
		}
	}
	return engine.CheckStack(f.name, f.Capabilities(), s)
}

func (f *fakeEngine) Up(
	ctx context.Context,
	s *stack.Stack,
	sess engine.Session,
	ref engine.Ref,
	opts engine.UpOptions,
) (*engine.Environment, error) {
	if err := f.Check(ctx, s, sess); err != nil {
		return nil, err
	}
	if f.fault != "events" && opts.Events != nil {
		opts.Events.Event(engine.Event{Phase: engine.PhaseDone, Time: time.Unix(0, 0)})
	}
	f.envs[ref] = &fakeEnv{replicas: 1, web: s.Services[webService]}
	return &engine.Environment{Ref: ref, Engine: f.name, Cluster: sess.Cluster()}, nil
}

func (f *fakeEngine) Down(_ context.Context, _ engine.Session, ref engine.Ref, _ engine.DownOptions) error {
	if _, ok := f.envs[ref]; !ok && f.fault == "down-twice" {
		return engine.ErrNotFound
	}
	if f.fault != "down" {
		delete(f.envs, ref)
	}
	return nil
}

func (f *fakeEngine) Status(_ context.Context, _ engine.Session, ref engine.Ref) (*engine.Status, error) {
	e, ok := f.envs[ref]
	if !ok {
		if f.fault == "missing" {
			return &engine.Status{Ref: ref}, nil
		}
		return nil, engine.ErrNotFound
	}
	state, ready := engine.StateReady, e.replicas
	if f.fault == "not-ready" {
		state, ready = engine.StateRunning, 0
	}
	return &engine.Status{Ref: ref, Services: []engine.ServiceStatus{
		{Name: webService, State: state, Replicas: e.replicas, Ready: ready},
	}}, nil
}

func (f *fakeEngine) Describe(_ context.Context, _ engine.Session, ref engine.Ref) (*engine.Description, error) {
	if _, ok := f.envs[ref]; !ok {
		return nil, engine.ErrNotFound
	}
	return &engine.Description{
		Ref:      ref,
		Services: []engine.ServiceDescription{{Name: webService, Objects: []string{"container/web"}}},
	}, nil
}

func (f *fakeEngine) Endpoints(_ context.Context, _ engine.Session, ref engine.Ref) ([]engine.Endpoint, error) {
	if _, ok := f.envs[ref]; !ok {
		return nil, engine.ErrNotFound
	}
	if f.fault == "endpoints" {
		return nil, nil
	}
	return []engine.Endpoint{
		{Service: webService, URL: "http://127.0.0.1:8080", Port: stack.Port{Name: "main", Container: 8080}},
	}, nil
}

func (f *fakeEngine) env(svc engine.ServiceRef) (*fakeEnv, error) {
	e, ok := f.envs[svc.Env]
	if !ok || svc.Service != webService {
		return nil, engine.ErrNotFound
	}
	return e, nil
}

func (f *fakeEngine) Scale(_ context.Context, _ engine.Session, svc engine.ServiceRef, n int) error {
	e, err := f.env(svc)
	if err == nil && f.fault != "scale" {
		e.replicas = n
	}
	return err
}

func (f *fakeEngine) Restart(_ context.Context, _ engine.Session, svc engine.ServiceRef) error {
	_, err := f.env(svc)
	return err
}

func (f *fakeEngine) Kill(_ context.Context, _ engine.Session, svc engine.ServiceRef, _ engine.KillOptions) error {
	e, err := f.env(svc)
	if err == nil && f.fault == "kill" {
		e.replicas = 0
	}
	return err
}

func (f *fakeEngine) Logs(
	_ context.Context,
	_ engine.Session,
	svc engine.ServiceRef,
	_ engine.LogOptions,
	w io.Writer,
) error {
	if _, err := f.env(svc); err != nil {
		return err
	}
	_, err := io.WriteString(w, "listening\n")
	return err
}

func (f *fakeEngine) Exec(
	_ context.Context,
	_ engine.Session,
	svc engine.ServiceRef,
	req engine.ExecRequest,
) (*engine.ExecResult, error) {
	e, err := f.env(svc)
	if err != nil {
		return nil, err
	}
	if f.fault == "exec" {
		return &engine.ExecResult{ExitCode: 1}, nil
	}
	if slices.Equal(req.Command, []string{"true"}) {
		return &engine.ExecResult{}, nil
	}
	out, ok := f.answer(e.web, req.Command)
	if !ok {
		return &engine.ExecResult{ExitCode: 1}, nil
	}
	if req.Stdout != nil {
		_, _ = io.WriteString(req.Stdout, out)
	}
	return &engine.ExecResult{}, nil
}

// answer is what the model checks' commands print in a container that runs
// web as the model says, broken in one way when a model fault is set.
func (f *fakeEngine) answer(web stack.Service, argv []string) (string, bool) {
	file := func(p string) (stack.File, bool) {
		i := slices.IndexFunc(web.Files, func(fl stack.File) bool { return fl.Path == p })
		if i < 0 || f.fault == "files" {
			return stack.File{}, false
		}
		return web.Files[i], true
	}
	switch cmd := strings.Join(argv, " "); {
	case cmd == "cat "+shellMarker:
		// A shell string run as one argument, not through /bin/sh -c,
		// never starts.
		if web.Command == nil || web.Command.Shell == "" || f.fault == "shell" {
			return "", false
		}
		return shellOK + "\n", true
	case cmd == "cat "+initOrder:
		var out []string
		for _, c := range web.Init {
			out = append(out, c.Name)
		}
		if f.fault == "init-order" {
			slices.Reverse(out)
		}
		if len(out) == 0 {
			return "", false
		}
		return strings.Join(out, "\n") + "\n", true
	case cmd == "id -G":
		if web.FSGroup == nil || f.fault == "fsgroup" {
			return "0\n", true
		}
		return fmt.Sprintf("0 %d\n", *web.FSGroup), true
	case strings.HasPrefix(cmd, "cat "):
		fl, ok := file(strings.TrimPrefix(cmd, "cat "))
		return fl.Content, ok
	case strings.HasPrefix(cmd, "stat -L -c %a "):
		fl, ok := file(strings.TrimPrefix(cmd, "stat -L -c %a "))
		if !ok || fl.Mode == nil {
			return "", false
		}
		return fmt.Sprintf("%o\n", *fl.Mode), true
	case strings.HasPrefix(cmd, "stat -L -c %g "):
		_, ok := file(strings.TrimPrefix(cmd, "stat -L -c %g "))
		if !ok || web.FSGroup == nil {
			return "0\n", ok
		}
		return fmt.Sprintf("%d\n", *web.FSGroup), true
	case cmd == "probe":
		// A sidecar listening on 8080, on the service's network.
		listens := slices.ContainsFunc(web.Sidecars, func(c stack.Container) bool {
			return slices.ContainsFunc(c.Ports, func(p stack.Port) bool { return p.Container == 8080 })
		})
		return "", listens && f.fault != "sidecar-network"
	}
	return "", false
}

func (f *fakeEngine) Ready(_ context.Context, _ engine.Session, svc engine.ServiceRef) (bool, error) {
	_, err := f.env(svc)
	return err == nil, err
}

type fakeSession struct{}

func (fakeSession) Cluster() engine.Cluster {
	return engine.Cluster{Provider: "fake", Name: "test", ID: "1"}
}
func (fakeSession) Kubeconfig(context.Context) ([]byte, error) { return nil, nil }

// fakeDockerSession is a docker session to nothing.
type fakeDockerSession struct{ fakeSession }

func (fakeDockerSession) Kind() engine.SessionKind { return engine.SessionDocker }
func (fakeDockerSession) Docker(context.Context) (engine.DockerEndpoint, error) {
	return engine.DockerEndpoint{Host: "unix:///run/fake.sock"}, nil
}

func harness(eng *fakeEngine) EngineHarness {
	return EngineHarness{
		Driver:  fakeDriver{eng: eng},
		Session: func(context.Context) (engine.Session, error) { return fakeSession{}, nil },
		Service: Service{
			Image: "example.dev/echo:1", Port: 8080, Exec: []string{"true"},
			Shell: true, Probe: []string{"probe"},
		},
		Timeout: 50 * time.Millisecond,
		Poll:    time.Millisecond,
	}
}

func TestEngineSuitePassesAConformingEngine(t *testing.T) {
	results := outcomes(t, func(r tester) { runEngine(r, harness(newFake(""))) })
	if got := failures(results); len(got) != 0 {
		t.Fatalf("a conforming engine failed %v: %v", got, results)
	}
	// It offers every operation, so nothing skips; it lacks build, so the
	// missing-feature check has something to refuse.
	for name, res := range results {
		if res != "pass" {
			t.Errorf("%s = %s", name, res)
		}
	}
	if len(results) != 24 {
		t.Errorf("ran %d checks, want 24: %v", len(results), results)
	}
}

// TestEngineSuiteChecksSessionKinds: a docker-only engine on a docker session
// conforms, refusing the suite's kubernetes stub; one that runs on both
// skips the check; a harness session the engine does not run on fails it.
func TestEngineSuiteChecksSessionKinds(t *testing.T) {
	docker := newFake("")
	docker.sessions = []engine.SessionKind{engine.SessionDocker}
	h := harness(docker)
	h.Session = func(context.Context) (engine.Session, error) { return fakeDockerSession{}, nil }
	results := outcomes(t, func(r tester) { runEngine(r, h) })
	if got := failures(results); len(got) != 0 || results["CheckSession"] != "pass" {
		t.Errorf("a docker-only engine on a docker session: failed %v, CheckSession %s", got, results["CheckSession"])
	}

	both := newFake("")
	both.sessions = engine.SessionKinds()
	results = outcomes(t, func(r tester) { runEngine(r, harness(both)) })
	if !strings.HasPrefix(results["CheckSession"], "skip") {
		t.Errorf("an engine that runs on every kind: CheckSession %s, want skipped", results["CheckSession"])
	}

	// The docker-only engine handed a kubernetes session: CheckSession says
	// the harness is wrong, and Up, which Check refuses, fails too.
	results = outcomes(t, func(r tester) { runEngine(r, harness(docker)) })
	if !strings.HasPrefix(results["CheckSession"], "fail") {
		t.Errorf("a harness session the engine does not run on: CheckSession %s, want failed", results["CheckSession"])
	}
}

func TestEngineSuiteCatchesFaults(t *testing.T) {
	for fault, want := range map[string][]string{
		"name":       {"Name", "Up"},
		"unsorted":   {"Capabilities"},
		"check":      {"CheckRefusesMissingFeature", "CheckRefusesUnclaimedBlock", "CheckSession"},
		"session":    {"CheckSession"},
		"missing":    {"Down", "StatusOfMissingEnvironment"},
		"events":     {"Up"},
		"not-ready":  {"Kill", "Restart", "Scale", "Status"},
		"endpoints":  {"Endpoints"},
		"scale":      {"Scale"},
		"kill":       {"Kill"},
		"exec":       {"Exec", "FSGroup", "Files", "Init", "ShellCommand", "Sidecars"},
		"down":       {"Down"},
		"down-twice": {"Down"},
		// The model faults: each breaks one field of the model.
		"shell":           {"ShellCommand"},
		"files":           {"FSGroup", "Files"},
		"fsgroup":         {"FSGroup"},
		"init-order":      {"Init"},
		"sidecar-network": {"Sidecars"},
	} {
		t.Run(fault, func(t *testing.T) {
			results := outcomes(t, func(r tester) { runEngine(r, harness(newFake(fault))) })
			if got := failures(results); !slices.Equal(got, want) {
				t.Errorf("failed %v, want %v\n%v", got, want, results)
			}
		})
	}
}

func TestEngineSuiteSkipsWhatAnEngineLacks(t *testing.T) {
	eng := newFake("")
	eng.features = []engine.Feature{engine.FeatureReadiness}
	h := harness(eng)
	h.Service.Exec = nil
	results := outcomes(t, func(r tester) { runEngine(r, h) })
	if got := failures(results); len(got) != 0 {
		t.Fatalf("failed %v: %v", got, results)
	}
	for _, name := range []string{
		"Scale", "Restart", "Kill", "Logs", "Exec",
		"ModelUp", "ShellCommand", "Files", "FSGroup", "Init", "Sidecars", "ModelDown",
	} {
		if !strings.HasPrefix(results[name], "skip") {
			t.Errorf("%s = %s, want skipped", name, results[name])
		}
	}
}

func TestEngineSuiteRefusesABadHarness(t *testing.T) {
	for name, h := range map[string]EngineHarness{
		"no driver": {Session: harness(newFake("")).Session},
		"no image":  {Driver: fakeDriver{eng: newFake("")}, Session: harness(newFake("")).Session, Service: Service{Port: 1}},
	} {
		r := newRecorder(t)
		guard(func() { runEngine(r, h) })
		if !r.failed || len(r.results) != 1 {
			t.Errorf("%s: failed=%v ran=%v", name, r.failed, r.results)
		}
	}
}

type entryOptions struct {
	Image string `yaml:"image" long:"image"`
}

func TestEntrySuite(t *testing.T) {
	shared := &entryOptions{}
	type clash struct {
		Backend string `yaml:"backend" long:"backend"`
	}
	for name, tc := range map[string]struct {
		kind  backends.Kind
		entry backends.Entry
		want  []string
	}{
		"provider with defaults": {
			kind:  backends.KindProvider,
			entry: backends.Entry{Name: "good", Options: func() any { return &entryOptions{Image: "x"} }},
		},
		"engine without options": {kind: backends.KindEngine, entry: backends.Entry{Name: "plain"}},
		"docker provider": {
			kind: backends.KindProvider,
			entry: backends.Entry{
				Name: "dock", Session: backends.SessionDocker,
				Options: func() any { return &entryOptions{} },
			},
		},
		"docker engine": {
			kind: backends.KindEngine,
			entry: backends.Entry{
				Name: "dock", Sessions: []backends.SessionKind{backends.SessionDocker},
				Options: func() any { return &entryOptions{} },
			},
		},
		"shared options value": {
			kind:  backends.KindProvider,
			entry: backends.Entry{Name: "shared", Options: func() any { return shared }},
			want:  []string{"FreshOptions"},
		},
		"flag clashing with --backend": {
			kind:  backends.KindEngine,
			entry: backends.Entry{Name: "clash", Options: func() any { return &clash{} }},
			want:  []string{"BindsFlags"},
		},
		"no name": {
			kind:  backends.KindProvider,
			entry: backends.Entry{},
			want:  []string{"BindsFlags", "RefusesUnknownOption", "Registers"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			results := outcomes(t, func(r tester) { runEntry(r, tc.kind, tc.entry) })
			if got := failures(results); !slices.Equal(got, tc.want) {
				t.Errorf("failed %v, want %v\n%v", got, tc.want, results)
			}
		})
	}

	r := newRecorder(t)
	guard(func() { runEntry(r, backends.KindBlock, backends.Entry{Name: "x"}) })
	if !r.failed {
		t.Errorf("a block kind was accepted")
	}
}
