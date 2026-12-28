# The stack file

A stack is `stack.yaml`, optionally with `stack.local.yaml` over it: the services of one
environment. `stack.Load` reads and merges the files under a root the caller names; `stack.Decode`
reads one; `stack.Validate` checks the result. Decoding is strict, an unknown field is an error,
and every problem is reported at once, located by file, line and column.

```yaml
apiVersion: v1alpha1   # optional; the only version
name: shop             # optional; a DNS label
services:
  api:
    image: example.dev/api:1
    build: { context: ./api, dockerfile: Dockerfile, target: release, args: { VERSION: "1.2" } }
    entrypoint: [/bin/api]
    command: [serve, --port, "8080"]
    environment:
      LOG_LEVEL: info
    secrets:
      DB_PASSWORD: { ref: db-password }
      tls: { ref: tls, key: cert, file: /run/tls/cert.pem, mode: 0o440 }
    ports:
      - { name: http, container: 8080, host: 18080, protocol: tcp }
    volumes:
      - { type: volume, source: data, target: /var/lib/api }
      - { type: bind, source: config, target: /etc/api, readOnly: true }
      - { type: tmpfs, target: /tmp, tmpfs: { size: 64Mi } }
    dependsOn:
      db: { condition: ready }
    readiness:
      http: { port: http, path: /healthz }
      interval: 5s
      timeout: 3s
      retries: 10
      startPeriod: 10s
    resources: { cpuRequest: 250m, cpuLimit: "1.5", memoryRequest: 128Mi, memoryLimit: 512Mi }
    replicas: 2
    fsGroup: 1000
    files:
      - { path: /etc/api/app.conf, content: "listen 8080\n", mode: 0o444 }
      - { path: /etc/api/ca.pem, source: certs/ca.pem }
    init:
      - { name: migrate, command: "api migrate up && api seed" }
    sidecars:
      - name: proxy
        image: example.dev/proxy:1
        command: [proxy, --upstream, "127.0.0.1:8080"]
        ports: [9090]
        readiness: { tcp: { port: 9090 } }
  db:
    image: postgres:17
    readiness:
      exec: [pg_isready]
```

## Services

| Field | |
|---|---|
| `image` | The image to run. At least one of `image` and `build` is set; when both are, `build` produces `image`. |
| `build` | `context` (relative to the stack's root), `dockerfile` (relative to the context; default `Dockerfile`), `target`, `args`. |
| `entrypoint`, `command` | Replace the image's entrypoint and command. A list runs as written; a string is a shell command line, run as `/bin/sh -c "<string>"`, so the image needs `/bin/sh`. `[]` clears what the image sets. |
| `environment` | Plain environment values. Secret values never go here. |
| `secrets` | An environment variable or file mapped to a secret **reference**: `ref`, and optionally `key` (one key of a multi-key secret), `file` (mount as a file at this absolute path) and `mode` (its permission bits). The model never holds a value. |
| `ports` | A port number, or `name`, `container`, `host` (zero means the engine picks one or exposes none) and `protocol` (`tcp` or `udp`, default `tcp`). |
| `volumes` | `type` `volume` (named storage that outlives the service; anonymous scratch with no `source`), `bind` (a path under the root) or `tmpfs` (memory scratch, with `tmpfs.size`); `target` is an absolute path; `readOnly`. |
| `dependsOn` | Service name to `condition`: `started` (the default), `ready` or `completed`. |
| `readiness` | Exactly one of `http` (`port` number or name, `path`), `tcp` (`port`) or `exec` (a command; exit zero is ready), plus `interval`, `timeout`, `retries`, `startPeriod`. |
| `resources` | `cpuRequest`, `cpuLimit`, `memoryRequest`, `memoryLimit`, in Kubernetes quantity notation. |
| `replicas` | The number of copies; default one, never negative. |
| `fsGroup` | A group every process of the service, its init steps and sidecars joins, and that owns its volumes and files, so an image that runs as a non-root user can write its storage. |
| `files` | Files written into the service, its init steps and sidecars: `path` (absolute), exactly one of `content` and `source` (a file under the root, read by `stack.Load`, at most 1 MiB), and `mode` (permission bits; default the engine's). |
| `init` | Steps run to completion, in order, before the service starts. Each mounts the service's volumes, files and secrets. Fields as for `sidecars`, without `ports` and `readiness`. |
| `sidecars` | Containers that start and stop with the service and share its network: the service reaches a sidecar on `127.0.0.1`, and a sidecar's `ports` cannot repeat the service's. Each has a `name` (unique among the service's init steps and sidecars, and not the service's), `image` (default the service's, built the same way), `entrypoint`, `command`, `environment` (set over the service's), `ownEnvironment` (only its own environment, not the service's environment and secrets), `ports` (no `host`), `readiness` (the service is ready once its sidecars with readiness are), `resources` and `files` (its own, beside the service's). |

### What an engine does with a field it cannot honor

`files`, `init`, `sidecars` and `fsGroup` are engine features (`files`, `init`, `sidecars`,
`fs-group`). An engine that lacks one refuses the stack in `Check`, before anything runs, with a
`*engine.CapabilityError` naming the feature and the service; it never ignores the field. A
shell-string command needs no feature.

## Engine blocks

A `kubernetes:` or `compose:` block, at the top level or in a service, holds what only that kind of
engine can honor. Its contents belong to the engine that claims the kind; this module keeps them,
located, and decodes them only when the engine asks. An engine refuses, with a typed error before
anything runs, any block it cannot honor: a block is never silently ignored. Any other key is a
decoding error.

## Merging

`stack.Load` merges its files in order (default `stack.yaml`, then `stack.local.yaml` if it
exists), a later file over an earlier one. Merging goes by name: services, and within a service its
`environment`, `secrets`, `dependsOn` and engine blocks, merge key by key. Every other field a later
file sets replaces the earlier value as a whole, lists and nested mappings such as `build` and
`readiness` included. Every path in a stack, the files themselves included, is relative to the root
and cannot leave it.

YAML anchors, aliases and merge keys are refused, so every tool sees exactly what is written.
