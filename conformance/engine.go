// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package conformance

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/blairham/stack-spec/engine"
	"github.com/blairham/stack-spec/stack"
)

const webService = "web"

// engineSuite carries what the ordered checks share.
type engineSuite struct {
	eng     engine.Engine
	sess    engine.Session
	s       *stack.Stack
	h       EngineHarness
	running bool
	// model is true while the model checks' environment is up.
	model bool
}

func runEngine(t tester, h EngineHarness) {
	t.Helper()
	if h.Driver == nil || h.Session == nil {
		t.Fatalf("conformance: EngineHarness needs a Driver and a Session")
		return
	}
	if h.Service.Image == "" || h.Service.Port < 1 || h.Service.Port > 65535 {
		t.Fatalf("conformance: EngineHarness.Service needs an Image and a Port in 1-65535")
		return
	}
	if h.Env.Name == "" {
		h.Env.Name = "conformance"
	}
	if h.Timeout == 0 {
		h.Timeout = 5 * time.Minute
	}
	if h.Poll == 0 {
		h.Poll = time.Second
	}
	opts := h.Options
	if opts == nil {
		opts = h.Driver.Options()
	}
	eng, err := h.Driver.Open(opts)
	if err != nil {
		t.Fatalf("Driver.Open: %v", err)
		return
	}
	sess, err := h.Session(t.Context())
	if err != nil {
		t.Fatalf("Session: %v", err)
		return
	}
	es := &engineSuite{eng: eng, sess: sess, h: h, s: es0Stack(h.Service)}
	for _, c := range []struct {
		f    func(tester)
		name string
	}{
		{name: "Name", f: es.name},
		{name: "Capabilities", f: es.capabilities},
		{name: "CheckRefusesUnclaimedBlock", f: es.checkBlock},
		{name: "CheckRefusesMissingFeature", f: es.checkFeature},
		{name: "CheckSession", f: es.checkSession},
		{name: "StatusOfMissingEnvironment", f: es.statusMissing},
		{name: "Up", f: es.up},
		{name: "Status", f: es.status},
		{name: "Ready", f: es.ready},
		{name: "Endpoints", f: es.endpoints},
		{name: "Describe", f: es.describe},
		{name: "Scale", f: es.scale},
		{name: "Restart", f: es.restart},
		{name: "Kill", f: es.kill},
		{name: "Logs", f: es.logs},
		{name: "Exec", f: es.exec},
		{name: "Down", f: es.down},
		{name: "ModelUp", f: es.modelUp},
		{name: "ShellCommand", f: es.shellCommand},
		{name: "Files", f: es.files},
		{name: "FSGroup", f: es.fsGroup},
		{name: "Init", f: es.initSteps},
		{name: "Sidecars", f: es.sidecars},
		{name: "ModelDown", f: es.modelDown},
	} {
		t.Run(c.name, c.f)
	}
}

// harnessCommand is the harness's command as the model writes one.
func harnessCommand(svc Service) *stack.Command {
	if svc.Command == nil {
		return nil
	}
	return stack.ArgsCommand(svc.Command...)
}

// es0Stack is the stack the suite runs: one service with readiness.
func es0Stack(svc Service) *stack.Stack {
	return &stack.Stack{
		Name: "conformance",
		Services: map[string]stack.Service{
			webService: {
				Image:     svc.Image,
				Command:   harnessCommand(svc),
				Ports:     []stack.Port{{Name: "main", Container: svc.Port}},
				Readiness: &stack.Readiness{TCP: &stack.TCPProbe{Port: strconv.Itoa(svc.Port)}},
			},
		},
	}
}

func (es *engineSuite) svc() engine.ServiceRef {
	return engine.ServiceRef{Env: es.h.Env, Service: webService}
}

func (es *engineSuite) needRunning(t tester) {
	t.Helper()
	if !es.running {
		t.Skipf("the environment is not up; see the Up check")
	}
}

func (es *engineSuite) needFeature(t tester, f engine.Feature) {
	t.Helper()
	if !es.eng.Capabilities().Has(f) {
		t.Skipf("engine %q does not offer %s", es.eng.Name(), f)
	}
}

// eventually polls check until it reports done, failing on timeout.
func (es *engineSuite) eventually(t tester, what string, check func(ctx context.Context) (bool, error)) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), es.h.Timeout)
	defer cancel()
	var last error
	for {
		done, err := check(ctx)
		if done && err == nil {
			return
		}
		last = err
		select {
		case <-ctx.Done():
			t.Fatalf("%s: not reached within %s (last error: %v)", what, es.h.Timeout, last)
			return
		case <-time.After(es.h.Poll):
		}
	}
}

func (es *engineSuite) name(t tester) {
	if got, want := es.eng.Name(), es.h.Driver.Name(); got != want {
		t.Errorf("Engine.Name() = %q, but the driver registers %q", got, want)
	}
}

func (es *engineSuite) capabilities(t tester) {
	c := es.eng.Capabilities()
	if !slices.IsSorted(c.Features) || !slices.IsSorted(c.Blocks) {
		t.Errorf("capabilities must be sorted: %+v", c)
	}
	known := []engine.Feature{
		engine.FeatureBuild, engine.FeatureExec, engine.FeatureHostPorts, engine.FeatureKill, engine.FeatureLogs,
		engine.FeatureReadiness, engine.FeatureRestart, engine.FeatureScale, engine.FeatureSecrets, engine.FeatureVolumes,
		engine.FeatureFiles, engine.FeatureInit, engine.FeatureSidecars, engine.FeatureFSGroup,
	}
	for _, f := range c.Features {
		if !slices.Contains(known, f) {
			t.Errorf("unknown feature %q", f)
		}
	}
	for _, k := range c.Blocks {
		if !slices.Contains(stack.BlockKinds(), k) {
			t.Errorf("unknown block kind %q", k)
		}
	}
	if !c.Has(engine.FeatureReadiness) {
		t.Errorf("every engine must offer %s: Up waits on it", engine.FeatureReadiness)
	}
}

func (es *engineSuite) checkBlock(t tester) {
	var unclaimed stack.BlockKind
	for _, k := range stack.BlockKinds() {
		if !es.eng.Capabilities().Claims(k) {
			unclaimed = k
			break
		}
	}
	if unclaimed == "" {
		t.Skipf("engine %q claims every block kind", es.eng.Name())
		return
	}
	s, err := stack.Decode("conformance.yaml", []byte(
		"services:\n  web:\n    image: "+strconv.Quote(es.h.Service.Image)+"\n    "+string(unclaimed)+": {}\n",
	))
	if err != nil {
		t.Fatalf("building the stack: %v", err)
		return
	}
	err = es.eng.Check(t.Context(), s, es.sess)
	var be *engine.BlockError
	if !errors.As(err, &be) || be.Kind != unclaimed || be.Service != webService {
		t.Errorf(
			"Check with an unclaimed %s block = %v, want a *engine.BlockError for service %q",
			unclaimed,
			err,
			webService,
		)
	}
}

func (es *engineSuite) checkFeature(t tester) {
	caps := es.eng.Capabilities()
	svc := stack.Service{Image: es.h.Service.Image}
	var missing engine.Feature
	switch {
	case !caps.Has(engine.FeatureBuild):
		missing, svc.Build = engine.FeatureBuild, &stack.Build{Context: "."}
	case !caps.Has(engine.FeatureVolumes):
		missing, svc.Volumes = engine.FeatureVolumes, []stack.Volume{{Type: stack.VolumeTemp, Target: "/tmp"}}
	case !caps.Has(engine.FeatureSecrets):
		missing, svc.Secrets = engine.FeatureSecrets, map[string]stack.SecretRef{"TOKEN": {Ref: "token"}}
	case !caps.Has(engine.FeatureHostPorts):
		missing, svc.Ports = engine.FeatureHostPorts, []stack.Port{{Container: es.h.Service.Port, Host: 18080}}
	case !caps.Has(engine.FeatureScale):
		two := 2
		missing, svc.Replicas = engine.FeatureScale, &two
	case !caps.Has(engine.FeatureFiles):
		missing, svc.Files = engine.FeatureFiles, []stack.File{{Path: "/conformance/file.txt", Content: "x"}}
	case !caps.Has(engine.FeatureInit):
		missing, svc.Init = engine.FeatureInit, []stack.Container{{Name: "first", Command: stack.ShellCommand("true")}}
	case !caps.Has(engine.FeatureSidecars):
		missing, svc.Sidecars = engine.FeatureSidecars, []stack.Container{{Name: "side"}}
	case !caps.Has(engine.FeatureFSGroup):
		group := 4321
		missing, svc.FSGroup = engine.FeatureFSGroup, &group
	default:
		t.Skipf("engine %q offers every feature a stack can need", es.eng.Name())
		return
	}
	s := &stack.Stack{Services: map[string]stack.Service{webService: svc}}
	err := es.eng.Check(t.Context(), s, es.sess)
	var ce *engine.CapabilityError
	if !errors.As(err, &ce) || ce.Feature != missing {
		t.Errorf("Check of a stack needing %s = %v, want a *engine.CapabilityError for it", missing, err)
	}
}

// checkSession checks that the harness's session is a kind the engine runs
// on, and that Check refuses a session of every kind it does not, with a
// *engine.SessionKindError naming the engine and the kind, before it reaches
// for the session. It skips for an engine that runs on every kind.
func (es *engineSuite) checkSession(t tester) {
	caps := es.eng.Capabilities()
	if have := engine.KindOf(es.sess); !caps.Accepts(have) {
		t.Errorf("the harness's session is of kind %s, which engine %q does not run on (it accepts %v)",
			have, es.eng.Name(), caps.SessionKinds())
	}
	refused := 0
	for _, k := range engine.SessionKinds() {
		if caps.Accepts(k) {
			continue
		}
		refused++
		err := es.eng.Check(t.Context(), es.s, stubSession(k))
		var se *engine.SessionKindError
		// The error names the engine as backends know it, its driver's name;
		// the Name check covers an engine that disagrees.
		if want := es.h.Driver.Name(); !errors.As(err, &se) || se.Session != k || se.Engine != want {
			t.Errorf("Check on a %s session = %v, want a *engine.SessionKindError for engine %q and kind %s",
				k, err, want, k)
		}
	}
	if refused == 0 {
		t.Skipf("engine %q runs on every session kind", es.eng.Name())
	}
}

// stubProvider names the provider of the suite's stub sessions.
const stubProvider = "conformance-stub"

// stubError is what a stub session returns when an engine reaches for it.
type stubError string

func (e stubError) Error() string { return string(e) }

const errStub stubError = "conformance: a stub session, for refusing; it reaches nothing"

// stubSession returns a session of kind k that reaches nothing: an engine
// that does not run on k must refuse it without using it.
func stubSession(k engine.SessionKind) engine.Session {
	base := stubKube{cluster: engine.Cluster{Provider: stubProvider, Name: "stub-" + string(k), ID: "stub-" + string(k)}}
	if k == engine.SessionDocker {
		return stubDocker{base}
	}
	return base
}

type stubKube struct{ cluster engine.Cluster }

func (s stubKube) Cluster() engine.Cluster                  { return s.cluster }
func (stubKube) Kubeconfig(context.Context) ([]byte, error) { return nil, errStub }

type stubDocker struct{ stubKube }

func (stubDocker) Kind() engine.SessionKind { return engine.SessionDocker }
func (stubDocker) Kubeconfig(context.Context) ([]byte, error) {
	return nil, engine.ErrNotKubernetes
}

func (stubDocker) Docker(context.Context) (engine.DockerEndpoint, error) {
	return engine.DockerEndpoint{}, errStub
}

func (es *engineSuite) statusMissing(t tester) {
	_, err := es.eng.Status(t.Context(), es.sess, es.h.Env)
	if !errors.Is(err, engine.ErrNotFound) {
		t.Fatalf("Status before Up = %v, want engine.ErrNotFound (does environment %q already exist?)", err, es.h.Env.Name)
	}
}

func (es *engineSuite) up(t tester) {
	if err := es.eng.Check(t.Context(), es.s, es.sess); err != nil {
		t.Fatalf("Check of the conformance stack: %v", err)
		return
	}
	var events []engine.Event
	sink := engine.EventFunc(func(e engine.Event) { events = append(events, e) })
	env, err := es.eng.Up(t.Context(), es.s, es.sess, es.h.Env, engine.UpOptions{Events: sink})
	if err != nil {
		t.Fatalf("Up: %v", err)
		return
	}
	es.running = true
	if env == nil || env.Ref != es.h.Env || env.Engine != es.eng.Name() {
		t.Errorf("Up returned %+v, want ref %+v made by %q", env, es.h.Env, es.eng.Name())
	}
	if env != nil && env.Cluster != es.sess.Cluster() {
		t.Errorf("Up recorded cluster %+v, want the session's %+v", env.Cluster, es.sess.Cluster())
	}
	if len(events) == 0 {
		t.Errorf("Up reported no progress events")
	}
}

func (es *engineSuite) status(t tester) {
	es.needRunning(t)
	st, err := es.eng.Status(t.Context(), es.sess, es.h.Env)
	if err != nil {
		t.Fatalf("Status: %v", err)
		return
	}
	i := slices.IndexFunc(st.Services, func(s engine.ServiceStatus) bool { return s.Name == webService })
	if i < 0 {
		t.Fatalf("Status lists no service %q: %+v", webService, st)
		return
	}
	if st.Services[i].State != engine.StateReady || st.Services[i].Ready < 1 {
		t.Errorf("after Up, %q is %+v; Up returns once services are ready", webService, st.Services[i])
	}
}

func (es *engineSuite) ready(t tester) {
	es.needRunning(t)
	ok, err := es.eng.Ready(t.Context(), es.sess, es.svc())
	if err != nil || !ok {
		t.Errorf("Ready = %v, %v; want true", ok, err)
	}
	if _, err := es.eng.Ready(
		t.Context(),
		es.sess,
		engine.ServiceRef{Env: es.h.Env, Service: "absent"},
	); !errors.Is(
		err,
		engine.ErrNotFound,
	) {
		t.Errorf("Ready of an absent service = %v, want engine.ErrNotFound", err)
	}
}

func (es *engineSuite) endpoints(t tester) {
	es.needRunning(t)
	eps, err := es.eng.Endpoints(t.Context(), es.sess, es.h.Env)
	if err != nil {
		t.Fatalf("Endpoints: %v", err)
		return
	}
	if !slices.ContainsFunc(eps, func(e engine.Endpoint) bool {
		return e.Service == webService && e.Port.Container == es.h.Service.Port && e.URL != ""
	}) {
		t.Errorf("Endpoints = %+v, want one for %s:%d with a URL", eps, webService, es.h.Service.Port)
	}
}

func (es *engineSuite) describe(t tester) {
	es.needRunning(t)
	d, err := es.eng.Describe(t.Context(), es.sess, es.h.Env)
	if err != nil {
		t.Fatalf("Describe: %v", err)
		return
	}
	if !slices.ContainsFunc(d.Services, func(s engine.ServiceDescription) bool {
		return s.Name == webService && len(s.Objects) > 0
	}) {
		t.Errorf("Describe = %+v, want what was created for %q", d, webService)
	}
}

func (es *engineSuite) replicas(ctx context.Context) (engine.ServiceStatus, error) {
	st, err := es.eng.Status(ctx, es.sess, es.h.Env)
	if err != nil {
		return engine.ServiceStatus{}, err
	}
	for _, s := range st.Services {
		if s.Name == webService {
			return s, nil
		}
	}
	return engine.ServiceStatus{}, engine.ErrNotFound
}

func (es *engineSuite) waitReady(t tester, what string, n int) {
	t.Helper()
	es.eventually(t, what, func(ctx context.Context) (bool, error) {
		s, err := es.replicas(ctx)
		return err == nil && s.Replicas == n && s.Ready == n && s.State == engine.StateReady, err
	})
}

func (es *engineSuite) scale(t tester) {
	es.needRunning(t)
	es.needFeature(t, engine.FeatureScale)
	if err := es.eng.Scale(t.Context(), es.sess, es.svc(), 2); err != nil {
		t.Fatalf("Scale to 2: %v", err)
		return
	}
	es.waitReady(t, "two ready replicas", 2)
	if err := es.eng.Scale(t.Context(), es.sess, es.svc(), 1); err != nil {
		t.Fatalf("Scale to 1: %v", err)
		return
	}
	es.waitReady(t, "one ready replica", 1)
}

func (es *engineSuite) restart(t tester) {
	es.needRunning(t)
	es.needFeature(t, engine.FeatureRestart)
	if err := es.eng.Restart(t.Context(), es.sess, es.svc()); err != nil {
		t.Fatalf("Restart: %v", err)
		return
	}
	es.waitReady(t, "ready after restart", 1)
}

func (es *engineSuite) kill(t tester) {
	es.needRunning(t)
	es.needFeature(t, engine.FeatureKill)
	if err := es.eng.Kill(t.Context(), es.sess, es.svc(), engine.KillOptions{}); err != nil {
		t.Fatalf("Kill: %v", err)
		return
	}
	es.waitReady(t, "ready again after kill", 1)
}

func (es *engineSuite) logs(t tester) {
	es.needRunning(t)
	es.needFeature(t, engine.FeatureLogs)
	var buf bytes.Buffer
	if err := es.eng.Logs(t.Context(), es.sess, es.svc(), engine.LogOptions{Tail: 10}, &buf); err != nil {
		t.Errorf("Logs: %v", err)
	}
}

func (es *engineSuite) exec(t tester) {
	es.needRunning(t)
	es.needFeature(t, engine.FeatureExec)
	if len(es.h.Service.Exec) == 0 {
		t.Skipf("EngineHarness.Service.Exec is empty")
		return
	}
	var out bytes.Buffer
	res, err := es.eng.Exec(t.Context(), es.sess, es.svc(), engine.ExecRequest{
		Command: es.h.Service.Exec, Stdout: &out, Stderr: &out,
	})
	if err != nil || res == nil || res.ExitCode != 0 {
		t.Errorf("Exec(%q) = %+v, %v; want exit 0 (output: %s)", es.h.Service.Exec, res, err, out.String())
	}
}

func (es *engineSuite) down(t tester) {
	es.needRunning(t)
	if err := es.eng.Down(t.Context(), es.sess, es.h.Env, engine.DownOptions{}); err != nil {
		t.Fatalf("Down: %v", err)
		return
	}
	es.running = false
	if _, err := es.eng.Status(t.Context(), es.sess, es.h.Env); !errors.Is(err, engine.ErrNotFound) {
		t.Errorf("Status after Down = %v, want engine.ErrNotFound", err)
	}
	if err := es.eng.Down(t.Context(), es.sess, es.h.Env, engine.DownOptions{}); err != nil {
		t.Errorf("a second Down = %v; removing what is gone is not an error", err)
	}
}
