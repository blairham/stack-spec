# stack-spec docs

## Using it

| Doc | What it covers |
|---|---|
| [getting-started.md](getting-started.md) | **Start here.** Load and validate a stack, see located problems, and resolve a backend with overrides, in one small Go program |

## Reference

| Doc | What it covers |
|---|---|
| [reference/stack.md](reference/stack.md) | Every field of `stack.yaml`, engine blocks, and how `stack.local.yaml` merges |
| [reference/backends.md](reference/backends.md) | `backends.yaml`, the precedence of layers, `--set` and `<TOOL>_SET`, plugin versions |
| [reference/engine-plugins.md](reference/engine-plugins.md) | The `stack-engine` plugin protocol: serving an engine as a plugin, hosting one, what crosses the wire |
| [Go reference](https://pkg.go.dev/github.com/blairham/stack-spec) | The `stack`, `engine`, `backends` and `conformance` packages |
