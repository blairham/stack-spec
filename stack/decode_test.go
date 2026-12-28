// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package stack_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/blairham/stack-spec/stack"
)

const full = `apiVersion: v1alpha1
name: demo
services:
  web:
    image: example.dev/web:1.4
    ports:
      - 8080
      - { name: admin, container: 9090, host: 19090, protocol: tcp }
    dependsOn:
      api: { condition: ready }
    replicas: 2
    command: "web --port 8080 && echo done"
    fsGroup: 1000
    files:
      - { path: /etc/web/app.conf, content: "listen 8080\n", mode: 0444 }
    init:
      - { name: migrate, command: "migrate up && seed" }
      - name: warm
        image: example.dev/warm:1
        entrypoint: [/bin/warm]
        ownEnvironment: true
        environment: { MODE: fast }
        files: [{ path: /etc/warm.conf, content: "x" }]
    sidecars:
      - name: proxy
        image: example.dev/proxy:1
        ports: [9091]
        readiness: { tcp: { port: 9091 } }
        resources: { cpuRequest: 10m }
  api:
    build:
      context: ./api
      dockerfile: Dockerfile.dev
      target: dev
      args: { VERSION: "1" }
    entrypoint: [/bin/api]
    command: [serve, --verbose]
    environment:
      LOG_LEVEL: info
      PORT: 8080
    secrets:
      DB_PASSWORD: { ref: db-password, key: password }
      tls: { ref: api-tls, file: /etc/tls/cert.pem }
      tls-key: { ref: api-tls, key: tls.key, file: /etc/tls/key.pem, mode: 0440 }
    volumes:
      - { type: volume, source: data, target: /var/lib/api }
      - { type: bind, source: ./config, target: /etc/api, readOnly: true }
      - { type: tmpfs, target: /tmp }
      - { type: volume, target: /var/cache/api }
      - { type: tmpfs, target: /run/api, tmpfs: { size: 64Mi } }
    readiness:
      http: { port: 8080, path: /healthz }
      interval: 5s
      timeout: 1s
      retries: 3
      startPeriod: 10s
    resources:
      cpuRequest: 250m
      cpuLimit: "1"
      memoryRequest: 256Mi
      memoryLimit: 1Gi
    kubernetes:
      kind: StatefulSet
compose:
  project: demo
`

func intp(n int) *int { return &n }

func TestDecodeFull(t *testing.T) {
	s, err := stack.Decode("stack.yaml", []byte(full))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if s.Version != "v1alpha1" || s.Name != "demo" {
		t.Errorf("version, name = %q, %q", s.Version, s.Name)
	}
	if _, ok := s.Blocks[stack.Compose]; !ok {
		t.Errorf("stack-level compose block missing: %v", s.Blocks)
	}

	web := s.Services["web"]
	web.Blocks = nil
	wantWeb := stack.Service{
		Image: "example.dev/web:1.4",
		Ports: []stack.Port{
			{Container: 8080},
			{Name: "admin", Container: 9090, Host: 19090, Protocol: stack.TCP},
		},
		DependsOn: map[string]stack.Dependency{"api": {Condition: stack.Ready}},
		Replicas:  intp(2),
		Command:   stack.ShellCommand("web --port 8080 && echo done"),
		FSGroup:   intp(1000),
		Files:     []stack.File{{Path: "/etc/web/app.conf", Content: "listen 8080\n", Mode: intp(0o444)}},
		Init: []stack.Container{
			{Name: "migrate", Command: stack.ShellCommand("migrate up && seed")},
			{
				Name: "warm", Image: "example.dev/warm:1", Entrypoint: stack.ArgsCommand("/bin/warm"),
				OwnEnvironment: true, Environment: map[string]string{"MODE": "fast"},
				Files: []stack.File{{Path: "/etc/warm.conf", Content: "x"}},
			},
		},
		Sidecars: []stack.Container{{
			Name: "proxy", Image: "example.dev/proxy:1",
			Ports:     []stack.Port{{Container: 9091}},
			Readiness: &stack.Readiness{TCP: &stack.TCPProbe{Port: "9091"}},
			Resources: &stack.Resources{CPURequest: "10m"},
		}},
	}
	if !reflect.DeepEqual(web, wantWeb) {
		t.Errorf("web =\n%+v\nwant\n%+v", web, wantWeb)
	}

	api := s.Services["api"]
	if _, ok := api.Blocks[stack.Kubernetes]; !ok {
		t.Errorf("api kubernetes block missing")
	}
	api.Blocks = nil
	wantAPI := stack.Service{
		Build: &stack.Build{
			Context: "./api", Dockerfile: "Dockerfile.dev", Target: "dev",
			Args: map[string]string{"VERSION": "1"},
		},
		Entrypoint:  stack.ArgsCommand("/bin/api"),
		Command:     stack.ArgsCommand("serve", "--verbose"),
		Environment: map[string]string{"LOG_LEVEL": "info", "PORT": "8080"},
		Secrets: map[string]stack.SecretRef{
			"DB_PASSWORD": {Ref: "db-password", Key: "password"},
			"tls":         {Ref: "api-tls", File: "/etc/tls/cert.pem"},
			"tls-key":     {Ref: "api-tls", Key: "tls.key", File: "/etc/tls/key.pem", Mode: intp(0o440)},
		},
		Volumes: []stack.Volume{
			{Type: stack.VolumeNamed, Source: "data", Target: "/var/lib/api"},
			{Type: stack.VolumeBind, Source: "./config", Target: "/etc/api", ReadOnly: true},
			{Type: stack.VolumeTemp, Target: "/tmp"},
			{Type: stack.VolumeNamed, Target: "/var/cache/api"},
			{Type: stack.VolumeTemp, Target: "/run/api", Size: "64Mi"},
		},
		Readiness: &stack.Readiness{
			HTTP:        &stack.HTTPProbe{Port: "8080", Path: "/healthz"},
			Interval:    5 * time.Second,
			Timeout:     time.Second,
			Retries:     3,
			StartPeriod: 10 * time.Second,
		},
		Resources: &stack.Resources{
			CPURequest: "250m", CPULimit: "1", MemoryRequest: "256Mi", MemoryLimit: "1Gi",
		},
	}
	if !reflect.DeepEqual(api, wantAPI) {
		t.Errorf("api =\n%+v\nwant\n%+v", api, wantAPI)
	}
	if err := stack.Validate(s); err != nil {
		t.Errorf("Validate(full): %v", err)
	}
}

// problems returns err's problems as "line:column path: message" strings.
func problems(t *testing.T, err error) []string {
	t.Helper()
	var ve *stack.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("error %v (%T) is not a *stack.ValidationError", err, err)
	}
	out := make([]string, len(ve.Problems))
	for i, p := range ve.Problems {
		out[i] = p.String()
	}
	return out
}

func TestDecodeReportsEveryProblemLocated(t *testing.T) {
	src := `services:
  web:
    image: example.dev/web
    imagee: typo
    ports: [eighty]
    readiness:
      tcp: { port: 80 }
      interval: soon
  web:
    image: again
flavor: blue
`
	_, err := stack.Decode("stack.yaml", []byte(src))
	got := problems(t, err)
	want := []string{
		`stack.yaml:4:5: services.web.imagee: unknown field "imagee"`,
		`stack.yaml:5:13: services.web.ports[0]: must be an integer`,
		`stack.yaml:8:17: services.web.readiness.interval: must be a duration such as "5s"`,
		`stack.yaml:9:3: services.web: duplicate key "web"`,
		`stack.yaml:11:1: flavor: unknown field "flavor"`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestDecodeRefuses(t *testing.T) {
	for _, tc := range []struct {
		name, src, want string
	}{
		{name: "empty", src: "", want: "the stack file is empty"},
		{name: "comment only", src: "# nothing\n", want: "the stack file is empty"},
		{name: "two documents", src: "services: {}\n---\nservices: {}\n", want: "found a second"},
		{name: "anchor", src: "services:\n  web: &w { image: x }\n", want: "anchors are not supported"},
		{name: "alias", src: "x: &a 1\nservices:\n  web: { image: *a }\n", want: "aliases are not supported"},
		{name: "merge key", src: "services:\n  web:\n    <<: {image: x}\n", want: "merge keys are not supported"},
		{name: "syntax", src: "services:\n  web: [\n", want: "stack.yaml:"},
		{name: "not a mapping", src: "- web\n", want: "must be a mapping"},
		{name: "null service", src: "services:\n  web:\n", want: "services.web: must be a mapping"},
		{name: "block not a mapping", src: "services:\n  web:\n    kubernetes: yes\n", want: "services.web.kubernetes: must be a mapping"},
		{name: "unknown block kind", src: "services:\n  web:\n    nomad: {}\n", want: `unknown field "nomad"`},
		{name: "replicas overflow", src: "services:\n  web:\n    replicas: 4294967296\n", want: "must be an integer between"},
		{name: "replicas float", src: "services:\n  web:\n    replicas: 1.5\n", want: "must be an integer"},
		{name: "readOnly string", src: "services:\n  web:\n    volumes: [{readOnly: \"yes\"}]\n", want: "must be true or false"},
		{name: "command empty string", src: "services:\n  web:\n    command: \"\"\n", want: "a shell command cannot be empty"},
		{name: "command number", src: "services:\n  web:\n    command: 5\n", want: "must be a shell command line (a string) or an argument list"},
		{name: "command mapping", src: "services:\n  web:\n    entrypoint: {a: b}\n", want: "services.web.entrypoint: must be a shell command line"},
		{name: "fsGroup string", src: "services:\n  web:\n    fsGroup: staff\n", want: "services.web.fsGroup: must be an integer"},
		{name: "file content and source", src: "services:\n  web:\n    files: [{path: /a, content: x, source: a}]\n", want: "stack.yaml:3:13: services.web.files[0]: needs exactly one of content and source"},
		{name: "file neither", src: "services:\n  web:\n    files: [{path: /a}]\n", want: "needs exactly one of content and source"},
		{name: "file unknown key", src: "services:\n  web:\n    files: [{path: /a, content: x, owner: me}]\n", want: `services.web.files[0].owner: unknown field "owner"`},
		{name: "init not a list", src: "services:\n  web:\n    init: {name: a}\n", want: "services.web.init: must be a list"},
		{name: "sidecar unknown key", src: "services:\n  web:\n    sidecars: [{name: a, replicas: 2}]\n", want: `services.web.sidecars[0].replicas: unknown field "replicas"`},
		{name: "null key", src: "services:\n  ~: {}\n", want: "keys must be strings"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := stack.Decode("stack.yaml", []byte(tc.src))
			if err == nil {
				t.Fatalf("Decode succeeded: %+v", s)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not contain %q", err, tc.want)
			}
			problems(t, err) // and it is typed
		})
	}
}

func TestBlockDecode(t *testing.T) {
	src := `services:
  db:
    image: postgres:17
    kubernetes:
      kind: StatefulSet
      volumeClaim:
        size: 5Gi
        zone: east
      extra: 1
`
	s, err := stack.Decode("stack.yaml", []byte(src))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	b := s.Services["db"].Blocks[stack.Kubernetes]
	if b.Kind() != stack.Kubernetes || b.Location().Line != 5 {
		t.Errorf("kind, location = %q, %v", b.Kind(), b.Location())
	}

	type claim struct {
		Size  string `yaml:"size"`
		Class string `yaml:"class"`
	}
	var strict struct {
		Kind        string `yaml:"kind"`
		VolumeClaim claim  `yaml:"volumeClaim"`
	}
	got := problems(t, b.Decode(&strict))
	want := []string{
		`stack.yaml:8:9: services.db.kubernetes.volumeClaim.zone: unknown field "zone"`,
		`stack.yaml:9:7: services.db.kubernetes.extra: unknown field "extra"`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	var loose struct {
		VolumeClaim map[string]string `yaml:"volumeClaim"`
		Kind        string            `yaml:"kind"`
		Extra       int               `yaml:"extra"`
	}
	if err := b.Decode(&loose); err != nil {
		t.Fatalf("Decode into a type that defines every key: %v", err)
	}
	if loose.Kind != "StatefulSet" || loose.VolumeClaim["size"] != "5Gi" || loose.Extra != 1 {
		t.Errorf("decoded %+v", loose)
	}

	var wrongType struct {
		VolumeClaim map[string]string `yaml:"volumeClaim"`
		Kind        int               `yaml:"kind"`
		Extra       int               `yaml:"extra"`
	}
	got = problems(t, b.Decode(&wrongType))
	if len(got) != 1 || !strings.HasPrefix(got[0], "stack.yaml:5:") {
		t.Errorf("type error problems = %q, want one located on line 5", got)
	}

	if err := b.Decode(strict); err == nil {
		t.Errorf("Decode into a non-pointer succeeded")
	}
	var zero stack.Block
	if err := zero.Decode(&loose); err == nil {
		t.Errorf("Decode of a zero Block succeeded")
	}
}

func FuzzDecode(f *testing.F) {
	f.Add([]byte(full))
	f.Add([]byte("services:\n  a: {image: x, dependsOn: {a: {}}}\n"))
	f.Add([]byte("services: {web: {ports: [{container: 1, host: 2}], readiness: {exec: []}}}"))
	f.Fuzz(func(t *testing.T, data []byte) {
		s, err := stack.Decode("fuzz.yaml", data)
		if err != nil {
			problems(t, err)
			return
		}
		if err := stack.Validate(s); err != nil {
			problems(t, err)
		}
	})
}
