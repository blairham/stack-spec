# Getting started

One small Go program that does what every tool on stack-spec does before it runs anything: load and
validate a stack, and resolve which cluster provider and engine to use, with which options. No
cluster and no docker.

## Prerequisites

- Go 1.27

## 1. A module and a project

```sh
mkdir quickstart && cd quickstart
go mod init example.dev/quickstart
go get github.com/blairham/stack-spec@latest
mkdir project
```

`project/stack.yaml`, the services:

```yaml
name: shop
services:
  web:
    image: example.dev/web:1.4
    ports: [8080]
    dependsOn:
      api: { condition: ready }
  api:
    build: { context: ./api }
    environment:
      LOG_LEVEL: info
    secrets:
      DB_PASSWORD: { ref: db-password }
    readiness:
      http: { port: 8080, path: /healthz }
```

`project/stack.local.yaml`, a personal override merged over it:

```yaml
services:
  api:
    environment:
      LOG_LEVEL: debug
```

`project/backends.yaml`, where it runs:

```yaml
default: local
defaults:
  engine: demo
backends:
  local:
    cluster: { provider: kind, options: { name: shop } }
  staging:
    cluster: { provider: kind, options: { name: staging } }
    engine: demo
    engineOptions: { namespace: shop-staging }
```

## 2. The program

A real tool registers the providers and engines it ships with; this one registers a `kind`
provider and a `demo` engine by their option types alone, which is all `backends` needs. Save it as
`main.go`:

```go
package main

import (
	"context"
	"fmt"
	"log"
	"maps"
	"os"
	"slices"

	"github.com/blairham/stack-spec/backends"
	"github.com/blairham/stack-spec/stack"
)

// The option types a tool registers for its provider and engine.
type kindOptions struct {
	Name string `yaml:"name" long:"name"`
}

type engineOptions struct {
	Namespace string `yaml:"namespace" long:"namespace"`
}

func main() {
	ctx := context.Background()
	project := os.DirFS(os.Args[1])

	// The stack: stack.yaml, then stack.local.yaml over it.
	s, err := stack.Load(ctx, stack.LoadOptions{Root: project})
	if err != nil {
		log.Fatal(err)
	}
	if err := stack.Validate(s); err != nil {
		log.Fatal(err)
	}
	fmt.Println("stack:", s.Name)
	for _, name := range slices.Sorted(maps.Keys(s.Services)) {
		svc := s.Services[name]
		fmt.Printf("  %s: image %q, build %v, LOG_LEVEL %q, secrets %v\n",
			name, svc.Image, svc.Build != nil, svc.Environment["LOG_LEVEL"], slices.Sorted(maps.Keys(svc.Secrets)))
	}

	// A broken stack: every problem at once, located.
	_, err = stack.Decode("broken.yaml", []byte("services:\n  web:\n    imag: web:1\n    ports: [http]\n"))
	fmt.Println("broken.yaml:", err)

	// The backends: which provider and engine, with which options.
	reg := backends.NewRegistry()
	if err := reg.AddProvider(backends.Entry{Name: "kind", Options: func() any { return &kindOptions{} }}); err != nil {
		log.Fatal(err)
	}
	if err := reg.AddEngine(backends.Entry{Name: "demo", Options: func() any { return &engineOptions{} }}); err != nil {
		log.Fatal(err)
	}
	file, err := backends.Load(ctx, project, backends.FileName())
	if err != nil {
		log.Fatal(err)
	}
	r, err := backends.Resolve(backends.Input{Project: file, Flags: &backends.Flags{Backend: "staging"}}, reg)
	if err != nil {
		log.Fatal(err)
	}
	show(r)
	// What a tool reads from --set and <TOOL>_SET.
	if err := backends.Override(r, reg, []string{"engine.namespace=from-env"}, []string{"cluster.name=from-flag"}); err != nil {
		log.Fatal(err)
	}
	show(r)
}

func show(r *backends.Resolved) {
	fmt.Printf("backend %q: provider %s (%s), engine %s (%s)\n",
		r.Backend.Value, r.Provider.Value, r.Provider.Layer, r.Engine.Value, r.Engine.Layer)
	fmt.Printf("  cluster.name = %q, set by %s\n", r.ProviderOptions.Value.(*kindOptions).Name, r.OptionLayers["cluster.name"])
	fmt.Printf("  engine.namespace = %q, set by %s\n", r.EngineOptions.Value.(*engineOptions).Namespace, r.OptionLayers["engine.namespace"])
}
```

## 3. Run it

```sh
go mod tidy
go run . ./project
```

```text
stack: shop
  api: image "", build true, LOG_LEVEL "debug", secrets [DB_PASSWORD]
  web: image "example.dev/web:1.4", build false, LOG_LEVEL "", secrets []
broken.yaml: broken.yaml:3:5: services.web.imag: unknown field "imag"
broken.yaml:4:13: services.web.ports[0]: must be an integer
backend "staging": provider kind (backend), engine demo (backend)
  cluster.name = "staging", set by backend
  engine.namespace = "shop-staging", set by backend
backend "staging": provider kind (backend), engine demo (backend)
  cluster.name = "from-flag", set by flag
  engine.namespace = "from-env", set by environment
```

What to notice:

- **`stack.local.yaml` merged by key**: `api`'s `LOG_LEVEL` is `debug`, and nothing else of `api`
  changed.
- **The secret is a reference**: the model knows `DB_PASSWORD` comes from `db-password`, never
  its value.
- **Every problem at once**: the broken stack reports both the misspelled field and the bad port,
  each with its file, line and column.
- **Every value says where it came from**: the backend's options, then an override from the
  environment and one from a flag, each recorded by layer. A flag wins over the environment, and
  the environment over the files.

## Next

An engine takes it from here: open one from an `engine.Registry`, get a session from a cluster
provider, and call its `Up`. [compose-rigging](https://github.com/blairham/compose-rigging)'s
getting started does that on a local Docker daemon.

- [The stack file](reference/stack.md): every field, engine blocks and merging.
- [Backends and tool conventions](reference/backends.md): precedence, `--set`, `<TOOL>_SET` and
  plugin versions.
