# stack-spec

The contract shared by tools that run multi-service development environments. A Go module that
depends on nothing else in its family, so every engine, cluster provider and tool on top of them can
agree on one description of what runs and one interface for running it.

> **Status: pre-release.** All four parts are implemented and released as `v0` versions. Until
> `v1`, breaking changes are allowed.

## What it contains

| Part | What it is |
|---|---|
| the service model | `stack.yaml` (and `stack.local.yaml`): services with an image or build, command, ports, environment, secrets as references, volumes, dependencies, readiness, resources and replicas, plus typed engine blocks such as `kubernetes:` and `compose:` |
| the engine contract | the Go interface every engine implements: up, down, status, describe, endpoints, and operations on running services, with typed capabilities, errors and progress events |
| backends | `backends.yaml`: named choices of cluster provider, engine and options, with flag binding and a record of which layer set each value |
| conformance | a test suite engines and providers run against themselves |

## Example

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

## Conventions for tools

Every tool built on `backends` reads its settings the same way, so a person who knows one knows them
all.

### Overrides: `--set` and `<TOOL>_SET`

A tool takes overrides from two places and hands both to `backends.Override`:

- the command line: a repeatable `--set path=value` flag;
- the environment: **one** variable, `<TOOL>_SET`, holding `;`-separated assignments. `<TOOL>` is
  the tool's name upper-cased, with `-` turned into `_`, so a tool called `env-tool` reads
  `ENV_TOOL_SET`.

```sh
ENV_TOOL_SET="cluster.region=us-west-2;vcluster.exposure=slot" env-tool up --set engine.namespace=demo
```

The library never reads the environment itself. The tool splits the variable on `;`, drops empty
pieces and passes the rest as `env`:

```go
var env []string
for a := range strings.SplitSeq(os.Getenv("ENV_TOOL_SET"), ";") {
	if a = strings.TrimSpace(a); a != "" {
		env = append(env, a)
	}
}
err := backends.Override(resolved, reg, env, setFlags)
```

A flag wins over the environment, and the environment wins over the files. Paths are those
`Override` documents: `cluster.<key>`, `engine.<key>`, `vcluster.<key>`, `addons.<name>.<key>` and
`blocks.<name>.<key>`. A value is YAML, so a value that contains `;` cannot be given through the
variable; use `--set`.

### Plugin versions

`plugins:` in a backends file maps a plugin address to a version constraint, and
`Resolved.Plugins` holds both files' entries merged (the project's wins). stack-spec checks only
their shape. The tool passes them, unchanged, to its plugin host's requirements, which parse the
address and the constraint and pin the matching version in the tool's lock file:

```go
requires := map[string]string{}
for _, p := range resolved.Plugins {
	requires[p.Address] = p.Constraint
}
// for example: host.Host{Requires: requires, ...}
```

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Security issues go through [SECURITY.md](SECURITY.md).

## License

[Apache 2.0](LICENSE).
