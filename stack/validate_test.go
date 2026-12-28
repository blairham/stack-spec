// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package stack_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/blairham/stack-spec/stack"
)

func mustDecode(t *testing.T, src string) *stack.Stack {
	t.Helper()
	s, err := stack.Decode("stack.yaml", []byte(src))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	return s
}

func TestValidateAcceptsMinimal(t *testing.T) {
	s := mustDecode(t, "services:\n  web: { image: example.dev/web }\n")
	if err := stack.Validate(s); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

func TestValidateRejects(t *testing.T) {
	for _, tc := range []struct {
		name, services, path, want string
	}{
		{name: "no image or build", services: "web: {}", path: "services.web", want: "needs an image or a build"},
		{name: "service name", services: "Web: {image: x}", path: "services.Web", want: "not a valid service name"},
		{name: "image whitespace", services: "web: {image: 'a b'}", path: "services.web.image", want: "whitespace"},
		{name: "build no context", services: "web: {build: {target: x}}", path: "services.web.build.context", want: "is required"},
		{name: "build escapes", services: "web: {build: {context: ../other}}", path: "services.web.build.context", want: "cannot leave"},
		{name: "build absolute", services: "web: {build: {context: /src}}", path: "services.web.build.context", want: "must be relative"},
		{name: "dockerfile escapes", services: "web: {build: {context: ., dockerfile: ../../Dockerfile}}", path: "services.web.build.dockerfile", want: "cannot leave"},
		{name: "port range", services: "web: {image: x, ports: [70000]}", path: "services.web.ports[0]", want: "out of range"},
		{name: "port zero", services: "web: {image: x, ports: [{host: 80}]}", path: "services.web.ports[0]", want: "out of range"},
		{name: "host range", services: "web: {image: x, ports: [{container: 80, host: -1}]}", path: "services.web.ports[0].host", want: "out of range"},
		{name: "protocol", services: "web: {image: x, ports: [{container: 80, protocol: sctp}]}", path: "services.web.ports[0].protocol", want: "unknown protocol"},
		{name: "duplicate container", services: "web: {image: x, ports: [80, {container: 80, protocol: tcp}]}", path: "services.web.ports[1]", want: "listed twice"},
		{name: "port name", services: "web: {image: x, ports: [{name: HTTP, container: 80}]}", path: "services.web.ports[0].name", want: "not a valid port name"},
		{name: "duplicate port name", services: "web: {image: x, ports: [{name: http, container: 80}, {name: http, container: 81}]}", path: "services.web.ports[1].name", want: "used twice"},
		{name: "host port taken", services: "a: {image: x, ports: [{container: 80, host: 8080}]}\n  b: {image: x, ports: [{container: 81, host: 8080}]}", path: "services.b.ports[0].host", want: "already taken by services.a.ports[0]"},
		{name: "env name", services: "web: {image: x, environment: {1BAD: v}}", path: "services.web.environment.1BAD", want: "not a valid environment variable"},
		{name: "secret ref", services: "web: {image: x, secrets: {TOKEN: {key: k}}}", path: "services.web.secrets.TOKEN.ref", want: "is required"},
		{name: "secret mode no file", services: "web: {image: x, secrets: {TOKEN: {ref: r, mode: 0400}}}", path: "services.web.secrets.TOKEN.mode", want: "only a secret mounted as a file"},
		{name: "secret mode range", services: "web: {image: x, secrets: {tls: {ref: r, file: /k.pem, mode: 01000}}}", path: "services.web.secrets.tls.mode", want: "permission bits"},
		{name: "secret file relative", services: "web: {image: x, secrets: {tls: {ref: r, file: cert.pem}}}", path: "services.web.secrets.tls.file", want: "absolute"},
		{name: "secret env name", services: "web: {image: x, secrets: {tls-cert: {ref: r}}}", path: "services.web.secrets.tls-cert", want: "set file to mount"},
		{name: "secret and env", services: "web: {image: x, environment: {TOKEN: v}, secrets: {TOKEN: {ref: r}}}", path: "services.web.secrets.TOKEN", want: "both as a secret and in environment"},
		{name: "volume type", services: "web: {image: x, volumes: [{type: nfs, target: /d}]}", path: "services.web.volumes[0].type", want: "unknown volume type"},
		{name: "volume no type", services: "web: {image: x, volumes: [{target: /d}]}", path: "services.web.volumes[0].type", want: "is required"},
		{name: "volume name", services: "web: {image: x, volumes: [{type: volume, source: -d, target: /d}]}", path: "services.web.volumes[0].source", want: "leave it out for an anonymous volume"},
		{name: "size not tmpfs", services: "web: {image: x, volumes: [{type: volume, target: /d, tmpfs: {size: 1Gi}}]}", path: "services.web.volumes[0].tmpfs.size", want: "only a tmpfs volume"},
		{name: "size quantity", services: "web: {image: x, volumes: [{type: tmpfs, target: /d, tmpfs: {size: lots}}]}", path: "services.web.volumes[0].tmpfs.size", want: "not a quantity"},
		{name: "size zero", services: "web: {image: x, volumes: [{type: tmpfs, target: /d, tmpfs: {size: 0}}]}", path: "services.web.volumes[0].tmpfs.size", want: "more than zero"},
		{name: "bind escapes", services: "web: {image: x, volumes: [{type: bind, source: ../../etc, target: /d}]}", path: "services.web.volumes[0].source", want: "cannot leave"},
		{name: "tmpfs source", services: "web: {image: x, volumes: [{type: tmpfs, source: s, target: /d}]}", path: "services.web.volumes[0].source", want: "takes no source"},
		{name: "target relative", services: "web: {image: x, volumes: [{type: tmpfs, target: d}]}", path: "services.web.volumes[0].target", want: "absolute"},
		{name: "target twice", services: "web: {image: x, volumes: [{type: tmpfs, target: /d}, {type: tmpfs, target: /d/}]}", path: "services.web.volumes[1].target", want: "mounted twice"},
		{name: "depends on missing", services: "web: {image: x, dependsOn: {db: {}}}", path: "services.web.dependsOn.db", want: `no service named "db"`},
		{name: "depends on self", services: "web: {image: x, dependsOn: {web: {}}}", path: "services.web.dependsOn.web", want: "itself"},
		{name: "condition", services: "web: {image: x, dependsOn: {db: {condition: healthy}}}\n  db: {image: x}", path: "services.web.dependsOn.db.condition", want: "unknown condition"},
		{name: "ready needs readiness", services: "web: {image: x, dependsOn: {db: {condition: ready}}}\n  db: {image: x}", path: "services.web.dependsOn.db.condition", want: "needs service \"db\" to declare readiness"},
		{name: "two probes", services: "web: {image: x, readiness: {tcp: {port: 80}, exec: [true]}}", path: "services.web.readiness", want: "exactly one"},
		{name: "no probe", services: "web: {image: x, readiness: {interval: 1s}}", path: "services.web.readiness", want: "found 0"},
		{name: "empty exec", services: "web: {image: x, readiness: {exec: []}}", path: "services.web.readiness.exec", want: "needs a command"},
		{name: "http path", services: "web: {image: x, readiness: {http: {port: 80, path: healthz}}}", path: "services.web.readiness.http.path", want: "start with /"},
		{name: "probe port name", services: "web: {image: x, readiness: {tcp: {port: admin}}}", path: "services.web.readiness.tcp.port", want: `no port named "admin"`},
		{name: "probe port range", services: "web: {image: x, readiness: {tcp: {port: 0}}}", path: "services.web.readiness.tcp.port", want: "out of range"},
		{name: "negative retries", services: "web: {image: x, readiness: {tcp: {port: 80}, retries: -1}}", path: "services.web.readiness.retries", want: "negative"},
		{name: "negative interval", services: "web: {image: x, readiness: {tcp: {port: 80}, interval: -1s}}", path: "services.web.readiness.interval", want: "negative"},
		{name: "quantity", services: "web: {image: x, resources: {cpuLimit: lots}}", path: "services.web.resources.cpuLimit", want: "not a quantity"},
		{name: "request above limit", services: "web: {image: x, resources: {memoryRequest: 2Gi, memoryLimit: 1024Mi}}", path: "services.web.resources.memoryRequest", want: "above limit"},
		{name: "replicas", services: "web: {image: x, replicas: -1}", path: "services.web.replicas", want: "negative"},
		{name: "blank shell", services: "web: {image: x, command: '  '}", path: "services.web.command", want: "cannot be blank"},
		{name: "fsGroup", services: "web: {image: x, fsGroup: -1}", path: "services.web.fsGroup", want: "negative"},
		{name: "file relative", services: "web: {image: x, files: [{path: etc/a, content: x}]}", path: "services.web.files[0].path", want: "absolute"},
		{name: "file root", services: "web: {image: x, files: [{path: /, content: x}]}", path: "services.web.files[0].path", want: "not /"},
		{name: "file twice", services: "web: {image: x, files: [{path: /a, content: x}, {path: //a, content: y}]}", path: "services.web.files[1].path", want: "already written by services.web.files[0]"},
		{name: "file mode", services: "web: {image: x, files: [{path: /a, content: x, mode: 01000}]}", path: "services.web.files[0].mode", want: "permission bits"},
		{name: "file source escapes", services: "web: {image: x, files: [{path: /a, source: ../secret}]}", path: "services.web.files[0].source", want: "cannot leave"},
		{name: "container file over service's", services: "web: {image: x, files: [{path: /a, content: x}], init: [{name: i, files: [{path: /a, content: y}]}]}", path: "services.web.init[0].files[0].path", want: "already written by services.web.files[0]"},
		{name: "container name", services: "web: {image: x, init: [{name: Init}]}", path: "services.web.init[0].name", want: "not a valid name"},
		{name: "container named as service", services: "web: {image: x, sidecars: [{name: web}]}", path: "services.web.sidecars[0].name", want: "the service's own name"},
		{name: "container name twice", services: "web: {image: x, init: [{name: a}], sidecars: [{name: a}]}", path: "services.web.sidecars[0].name", want: "already used by services.web.init[0]"},
		{name: "container image", services: "web: {image: x, init: [{name: a, image: 'b c'}]}", path: "services.web.init[0].image", want: "whitespace"},
		{name: "container env", services: "web: {image: x, sidecars: [{name: a, environment: {1X: v}}]}", path: "services.web.sidecars[0].environment.1X", want: "not a valid environment variable"},
		{name: "container quantity", services: "web: {image: x, sidecars: [{name: a, resources: {cpuLimit: lots}}]}", path: "services.web.sidecars[0].resources.cpuLimit", want: "not a quantity"},
		{name: "init ports", services: "web: {image: x, init: [{name: a, ports: [80]}]}", path: "services.web.init[0].ports", want: "an init step has no ports"},
		{name: "init readiness", services: "web: {image: x, init: [{name: a, readiness: {exec: [true]}}]}", path: "services.web.init[0].readiness", want: "no readiness"},
		{name: "sidecar port taken by service", services: "web: {image: x, ports: [80], sidecars: [{name: a, ports: [80]}]}", path: "services.web.sidecars[0].ports[0]", want: "already taken by services.web.ports[0]"},
		{name: "sidecar port taken by sidecar", services: "web: {image: x, sidecars: [{name: a, ports: [81]}, {name: b, ports: [81]}]}", path: "services.web.sidecars[1].ports[0]", want: "already taken by services.web.sidecars[0].ports[0]"},
		{name: "sidecar host port", services: "web: {image: x, sidecars: [{name: a, ports: [{container: 81, host: 8081}]}]}", path: "services.web.sidecars[0].ports[0].host", want: "no host port"},
		{name: "sidecar probe port", services: "web: {image: x, sidecars: [{name: a, readiness: {tcp: {port: admin}}}]}", path: "services.web.sidecars[0].readiness.tcp.port", want: `no port named "admin"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := mustDecode(t, "services:\n  "+tc.services+"\n")
			err := stack.Validate(s)
			if err == nil {
				t.Fatalf("Validate accepted it")
			}
			for _, p := range problems(t, err) {
				if strings.Contains(p, tc.path+": ") && strings.Contains(p, tc.want) {
					return
				}
			}
			t.Errorf("no problem at %s containing %q in:\n%v", tc.path, tc.want, err)
		})
	}
}

func TestValidateStackLevel(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{name: "version", src: "apiVersion: v2\nservices: {web: {image: x}}\n", want: `apiVersion: unsupported version "v2"`},
		{name: "name", src: "name: My_Stack\nservices: {web: {image: x}}\n", want: "name: \"My_Stack\" is not a valid name"},
		{name: "no services", src: "name: demo\n", want: "services: a stack needs at least one service"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := stack.Validate(mustDecode(t, tc.src))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Validate = %v, want a problem containing %q", err, tc.want)
			}
		})
	}
}

func TestValidateReportsEveryProblemSorted(t *testing.T) {
	src := `services:
  web:
    image: x
    replicas: -1
    dependsOn: { db: {} }
  api:
    ports: [0]
`
	got := problems(t, stack.Validate(mustDecode(t, src)))
	want := []string{
		`stack.yaml:4:5: services.web.replicas: cannot be negative`,
		`stack.yaml:5:18: services.web.dependsOn.db: no service named "db"`,
		`stack.yaml:6:3: services.api: needs an image or a build`,
		`stack.yaml:7:13: services.api.ports[0]: container port 0 is out of range 1-65535`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestValidateCycles(t *testing.T) {
	src := `services:
  a: { image: x, dependsOn: { b: {} } }
  b: { image: x, dependsOn: { c: {} } }
  c: { image: x, dependsOn: { a: {} } }
  d: { image: x, dependsOn: { e: {} } }
  e: { image: x, dependsOn: { d: {} } }
  f: { image: x, dependsOn: { a: {} } }
`
	var cycles []string
	for _, p := range problems(t, stack.Validate(mustDecode(t, src))) {
		if strings.Contains(p, "dependency cycle") {
			cycles = append(cycles, p[strings.Index(p, "dependency cycle"):])
		}
	}
	want := []string{
		"dependency cycle: a -> b -> c -> a",
		"dependency cycle: d -> e -> d",
	}
	if !reflect.DeepEqual(cycles, want) {
		t.Errorf("cycles = %q, want %q", cycles, want)
	}
}

func TestValidateBuiltInCode(t *testing.T) {
	s := &stack.Stack{Services: map[string]stack.Service{"web": {}}}
	got := problems(t, stack.Validate(s))
	want := []string{"services.web: needs an image or a build"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems = %q, want %q", got, want)
	}
}

func TestValidateQuantitiesCompareExactly(t *testing.T) {
	for _, tc := range []struct {
		request, limit string
		ok             bool
	}{
		{request: "1", limit: "1000m", ok: true},
		{request: "1001m", limit: "1", ok: false},
		{request: "1Gi", limit: "1024Mi", ok: true},
		{request: "1G", limit: "1Gi", ok: true},
		{request: "1Gi", limit: "1G", ok: false},
		{request: "0.5", limit: "500m", ok: true},
	} {
		src := "services:\n  web: {image: x, resources: {cpuRequest: \"" + tc.request + "\", cpuLimit: \"" + tc.limit + "\"}}\n"
		err := stack.Validate(mustDecode(t, src))
		if (err == nil) != tc.ok {
			t.Errorf("request %s, limit %s: Validate = %v, want ok=%v", tc.request, tc.limit, err, tc.ok)
		}
	}
	for _, bad := range []string{"1e3", "-1", ".5", "5.", "1.2.3", "1Ki2", "m", "1mi"} {
		src := "services:\n  web: {image: x, resources: {cpuLimit: \"" + bad + "\"}}\n"
		if err := stack.Validate(mustDecode(t, src)); err == nil || !strings.Contains(err.Error(), "not a quantity") {
			t.Errorf("%q: Validate = %v, want not a quantity", bad, err)
		}
	}
}
