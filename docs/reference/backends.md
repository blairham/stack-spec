# Backends and tool conventions

## backends.yaml

Backends choose where and how a stack runs: which cluster provider, which engine, whether to layer
a vcluster, and their options. They live in `backends.yaml`, never in the stack file: the stack
says what runs and is the same for everyone, while backends say where, and differ by person and
environment. There is a project-level file beside the stack and a user-level one for personal
backends and defaults; the tool passes both in, and the library reads nothing else.

```yaml
default: local
plugins:
  cluster/provider/eks: ">= 0.1, < 0.2"
defaults:
  engine: k8s
backends:
  local: { cluster: { provider: kind } }
  dev:
    cluster: { provider: eks, options: { name: dev, region: us-east-1 } }
    vcluster: true
    addons:
      - name: metrics
        options: { retention: 2d }
    blocks:
      sometool: { results: ./out }
  shared:
    cluster: { provider: existing }
    vcluster: { exposure: load-balancer }
```

| Key | |
|---|---|
| `default` | The backend used when no `--backend` flag chooses one. |
| `defaults` | Values under every backend's own; project defaults above user defaults. |
| `backends.<name>.cluster` | `provider` and its `options`, decoded strictly into the provider's registered options type. |
| `backends.<name>.engine`, `engineOptions` | The engine's registered name and its options. |
| `backends.<name>.vcluster` | `true`, `false`, or a mapping of the vcluster layer's options, which turns it on. |
| `backends.<name>.addons` | Add-ons to install: each a `name`, its `options` and `enabled` (default `true`). Lists layer rather than replace: a higher layer naming the same add-on merges its options in place, and `enabled: false` removes it. |
| `backends.<name>.blocks` | A tool's own settings, a typed, namespaced block decoded strictly into the type the tool registers. |
| `plugins` | Plugin address to version constraint; the project file's entry wins over the user file's, address by address. |

Options name their owner: cluster options sit beside their `provider` and `engineOptions` beside
their `engine`, so a default for one provider never applies to another.

## Precedence

`backends.Resolve` takes each setting from the highest layer that sets it, and records which:

| Layer | |
|---|---|
| `record` | how an existing environment was made; a flag that disagrees is an error |
| `flag` | the command line |
| `environment` | overrides from `<TOOL>_SET` |
| `backend` | the chosen backend |
| `project defaults` | the project file's `defaults` |
| `user defaults` | the user file's `defaults` |
| `built-in default` | provider `kind`, no vcluster, and the engine when exactly one is registered |

The backend is chosen by `--backend`, else the project file's `default`, else the user file's.
Options and tool blocks merge key by key across layers. An unknown provider, engine, backend or
block lists the known names, and an option nobody defines is a located error. Only the chosen
backend is checked, so a shared user file may hold backends for providers a program does not ship.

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
