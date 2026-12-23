# stack-spec

The contract shared by tools that run multi-service development environments. A Go module that
depends on nothing else in its family, so every engine, cluster provider and tool on top of them can
agree on one description of what runs and one interface for running it.

> **Status: pre-release.** The repository is set up and the code is on its way; there is nothing to
> import yet. The first release, `v0.0.0`, is the first one with an API. Until `v1`, breaking
> changes are allowed.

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

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Security issues go through [SECURITY.md](SECURITY.md).

## License

[Apache 2.0](LICENSE).
