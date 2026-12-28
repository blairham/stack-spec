# stack-spec

[![CI](https://github.com/blairham/stack-spec/actions/workflows/ci.yml/badge.svg)](https://github.com/blairham/stack-spec/actions/workflows/ci.yml)
[![CodeQL](https://github.com/blairham/stack-spec/actions/workflows/codeql.yml/badge.svg)](https://github.com/blairham/stack-spec/actions/workflows/codeql.yml)
[![OpenSSF Scorecard](https://api.securityscorecards.dev/projects/github.com/blairham/stack-spec/badge)](https://scorecard.dev/viewer/?uri=github.com/blairham/stack-spec)
[![Go Reference](https://pkg.go.dev/badge/github.com/blairham/stack-spec.svg)](https://pkg.go.dev/github.com/blairham/stack-spec)
[![Go version](https://img.shields.io/github/go-mod/go-version/blairham/stack-spec)](go.mod)
[![License: Apache-2.0](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)

The contract shared by tools that run multi-service development environments. A Go module that
depends on nothing else in its family, so every engine, cluster provider and tool on top of them can
agree on one description of what runs and one interface for running it.

> **Status: pre-release.** All four parts are implemented and released as `v0` versions. Until
> `v1`, breaking changes are allowed.

```yaml
# stack.yaml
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
  db:
    image: postgres:17
    kubernetes:            # honored by a Kubernetes-native engine, refused by any other
      kind: StatefulSet
```

## Why

A tool that runs a development environment needs three answers: what runs, where it runs, and how
to run it there. When each tool invents its own, a stack written for one cannot run on another,
and every engine re-learns the same edge cases. stack-spec is those answers as one small,
slow-moving module: a neutral service model, the interface an engine implements, the backends that
choose a cluster and an engine at run time, and a conformance suite that holds engines to it.

## What works

| Part | What it is | Package |
|---|---|---|
| the service model | `stack.yaml` (and `stack.local.yaml`): services with an image or build, command (an argument list or a shell string), ports, environment, secrets as references, volumes, files, init steps, sidecars, fsGroup, dependencies, readiness, resources and replicas, plus typed engine blocks such as `kubernetes:` and `compose:` | `stack` |
| the engine contract | the Go interface every engine implements: up, down, status, describe, endpoints, and operations on running services, with typed capabilities, errors and progress events | `engine` |
| backends | `backends.yaml`: named choices of cluster provider, engine and options, with flag binding and a record of which layer set each value | `backends` |
| conformance | a test suite engines and providers run against themselves | `conformance` |
| engine plugins | the `stack-engine` plugin protocol: serve an engine as a plugin binary (`stack/engine/<name>`) and dial one from a tool; its own module | `plugin` |

Decoding is strict: an unknown field is an error, and every problem in a stack or a backends file
is reported at once, located by file, line and column.

## Quick start

```sh
go get github.com/blairham/stack-spec@latest
```

```go
s, err := stack.Load(ctx, stack.LoadOptions{Root: os.DirFS(dir)}) // stack.yaml, then stack.local.yaml
if err != nil { /* ... */ }
if err := stack.Validate(s); err != nil { /* every problem, located */ }

file, err := backends.Load(ctx, os.DirFS(dir), backends.FileName())
r, err := backends.Resolve(backends.Input{Project: file, Flags: &backends.Flags{Backend: "staging"}}, reg)
```

[Getting started](docs/getting-started.md) has the whole program; its output:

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

## How it runs

stack-spec runs nothing itself. A tool loads the stack and its backends, resolves which cluster
provider and engine to use, gets a session from the provider and hands the stack to the engine:

1. `stack.Load` and `stack.Validate` read the model.
2. `backends.Resolve` (and `backends.Override` for `--set` and `<TOOL>_SET`) choose the provider,
   the engine and their options, recording which layer set each value.
3. An `engine.Registry` opens the chosen engine; `engine.CheckStack` and the engine's `Check`
   refuse, before anything runs, a block or a feature the engine cannot honor.
4. The engine's `Up`, `Status`, `Endpoints`, `Down` and service operations act on an
   `engine.Ref` through an `engine.Session`, never through the process environment.

The library never touches the process: no environment reads, standard streams, exits, working
directory or home directory. Callers pass everything in.

## Documentation

| | |
|---|---|
| [Getting started](docs/getting-started.md) | load a stack and resolve a backend with a small Go program |
| [The stack file](docs/reference/stack.md) | every field of `stack.yaml`, and how files merge |
| [Backends and tool conventions](docs/reference/backends.md) | `backends.yaml`, precedence, `--set` and `<TOOL>_SET`, plugin versions |
| [Engine plugins](docs/reference/engine-plugins.md) | the `stack-engine` protocol: writing, publishing and hosting an engine plugin |
| [Go reference](https://pkg.go.dev/github.com/blairham/stack-spec) | the package documentation |

### Known gaps

- The module is `v0` until two engines and a consumer pass its conformance suite; until then
  breaking changes are allowed.
- `plugins:` entries are checked for shape only; parsing the address and constraint and pinning a
  version is the tool's plugin host's job.
- A value that contains `;` cannot be given through `<TOOL>_SET`; use `--set`.
- YAML anchors, aliases and merge keys are refused, so every tool sees exactly what is written.
- The only `apiVersion` is `v1alpha1`.

## Tests

```sh
make test   # go test -race ./...
```

No cluster and no docker. The conformance suite is run against an in-memory fake engine, once
conforming and once per fault it must catch, and a check of a feature the engine lacks skips,
never passes. `TestREADMEExample` keeps the first YAML block of this README a valid stack.

## Contributing

Contributions are welcome; read [CONTRIBUTING.md](CONTRIBUTING.md) first. Every engine and tool in
the family imports this module, so open an issue before changing its public API. Contributions
require a signed [CLA](CLA.md). This project follows a [Code of Conduct](CODE_OF_CONDUCT.md).

## Security

Report vulnerabilities privately, never in a public issue; see [SECURITY.md](SECURITY.md).

Releases are signed with cosign; see [Verifying a release](SECURITY.md#verifying-a-release).

## License

[Apache License 2.0](LICENSE). See [NOTICE](NOTICE).
