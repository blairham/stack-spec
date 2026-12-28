// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package conformance

import (
	"bytes"
	"context"
	"slices"
	"strings"

	"github.com/blairham/stack-spec/engine"
	"github.com/blairham/stack-spec/stack"
)

// The evidence the model checks read back through exec.
const (
	shellMarker  = "/tmp/conformance-shell"
	filePath     = "/conformance/file.txt"
	fileContent  = "file-ok\n"
	fileMode     = 0o640
	modelGroup   = 4321
	initVolume   = "conformance-init"
	initDir      = "/conformance-init"
	initOrder    = initDir + "/order"
	sidecarName  = "side"
	modelSuffix  = "-model"
	initFirst    = "first"
	initSecond   = "second"
	shellOK      = "shell-ok"
	modelCommand = "trap 'exit 0' TERM; echo " + shellOK + " > " + shellMarker +
		" && while :; do sleep 1; done"
)

// modelStack is the stack of the model checks: one service whose command is
// a shell string, with every model field the engine offers.
func modelStack(caps engine.Capabilities, svc Service) *stack.Stack {
	web := stack.Service{Image: svc.Image, Command: stack.ShellCommand(modelCommand)}
	if caps.Has(engine.FeatureFiles) {
		mode := fileMode
		web.Files = []stack.File{{Path: filePath, Content: fileContent, Mode: &mode}}
	}
	if caps.Has(engine.FeatureFSGroup) {
		g := modelGroup
		web.FSGroup = &g
	}
	if caps.Has(engine.FeatureInit) && caps.Has(engine.FeatureVolumes) {
		web.Volumes = []stack.Volume{{Type: stack.VolumeNamed, Source: initVolume, Target: initDir}}
		web.Init = []stack.Container{
			{Name: initFirst, Command: stack.ShellCommand("echo " + initFirst + " > " + initOrder)},
			{Name: initSecond, Command: stack.ShellCommand("echo " + initSecond + " >> " + initOrder)},
		}
	}
	if caps.Has(engine.FeatureSidecars) && len(svc.Probe) > 0 {
		web.Sidecars = []stack.Container{{
			Name:    sidecarName,
			Command: harnessCommand(svc),
			Ports:   []stack.Port{{Container: svc.Port}},
		}}
	}
	return &stack.Stack{Name: "conformance-model", Services: map[string]stack.Service{webService: web}}
}

func (es *engineSuite) modelRef() engine.Ref {
	return engine.Ref{Name: es.h.Env.Name + modelSuffix, Owner: es.h.Env.Owner}
}

func (es *engineSuite) modelUp(t tester) {
	if !es.h.Service.Shell {
		t.Skipf("EngineHarness.Service.Shell is false")
		return
	}
	es.needFeature(t, engine.FeatureExec)
	s := modelStack(es.eng.Capabilities(), es.h.Service)
	if err := es.eng.Check(t.Context(), s, es.sess); err != nil {
		t.Fatalf("Check of the model stack: %v", err)
		return
	}
	if _, err := es.eng.Up(t.Context(), s, es.sess, es.modelRef(), engine.UpOptions{}); err != nil {
		// Leave nothing behind from a half-made environment.
		derr := es.eng.Down(t.Context(), es.sess, es.modelRef(), engine.DownOptions{})
		t.Fatalf("Up of the model stack: %v (removing what it made: %v)", err, derr)
		return
	}
	es.model = true
}

func (es *engineSuite) needModel(t tester) {
	t.Helper()
	if !es.model {
		t.Skipf("the model environment is not up; see the ModelUp check")
	}
}

// run execs argv in the model environment's service and returns its output.
func (es *engineSuite) run(ctx context.Context, argv ...string) (string, int, error) {
	var out bytes.Buffer
	res, err := es.eng.Exec(ctx, es.sess, engine.ServiceRef{Env: es.modelRef(), Service: webService},
		engine.ExecRequest{Command: argv, Stdout: &out, Stderr: &out})
	if err != nil {
		return out.String(), -1, err
	}
	if res == nil {
		return out.String(), -1, nil
	}
	return out.String(), res.ExitCode, nil
}

// expect fails unless argv prints want and exits zero.
func (es *engineSuite) expect(t tester, what, want string, argv ...string) {
	t.Helper()
	got, code, err := es.run(t.Context(), argv...)
	if err != nil || code != 0 || got != want {
		t.Errorf("%s: %q = %q, exit %d, %v; want %q, exit 0", what, argv, got, code, err, want)
	}
}

func (es *engineSuite) shellCommand(t tester) {
	es.needModel(t)
	es.expect(t, "a shell-string command runs through /bin/sh -c", shellOK+"\n", "cat", shellMarker)
}

func (es *engineSuite) files(t tester) {
	es.needModel(t)
	es.needFeature(t, engine.FeatureFiles)
	es.expect(t, "a file's content", fileContent, "cat", filePath)
	es.expect(t, "a file's mode", "640\n", "stat", "-L", "-c", "%a", filePath)
}

func (es *engineSuite) fsGroup(t tester) {
	es.needModel(t)
	es.needFeature(t, engine.FeatureFSGroup)
	got, code, err := es.run(t.Context(), "id", "-G")
	if err != nil || code != 0 || !slices.Contains(strings.Fields(got), "4321") {
		t.Errorf("id -G = %q, exit %d, %v; want the fsGroup 4321 among the groups", got, code, err)
	}
	if es.eng.Capabilities().Has(engine.FeatureFiles) {
		es.expect(t, "the fsGroup owns the service's files", "4321\n", "stat", "-L", "-c", "%g", filePath)
	}
}

func (es *engineSuite) initSteps(t tester) {
	es.needModel(t)
	es.needFeature(t, engine.FeatureInit)
	es.needFeature(t, engine.FeatureVolumes)
	es.expect(t, "init steps run in order before the service", initFirst+"\n"+initSecond+"\n", "cat", initOrder)
}

func (es *engineSuite) sidecars(t tester) {
	es.needModel(t)
	es.needFeature(t, engine.FeatureSidecars)
	if len(es.h.Service.Probe) == 0 {
		t.Skipf("EngineHarness.Service.Probe is empty")
		return
	}
	es.eventually(t, "the service reaching its sidecar on 127.0.0.1", func(ctx context.Context) (bool, error) {
		_, code, err := es.run(ctx, es.h.Service.Probe...)
		return code == 0, err
	})
}

func (es *engineSuite) modelDown(t tester) {
	es.needModel(t)
	if err := es.eng.Down(t.Context(), es.sess, es.modelRef(), engine.DownOptions{}); err != nil {
		t.Fatalf("Down of the model environment: %v", err)
		return
	}
	es.model = false
}
