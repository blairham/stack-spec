# AGENTS.md: stack-spec

Guidance for AI coding agents working in this repo. `CLAUDE.md` imports it.

## Project overview

The contract shared by tools that run multi-service development environments: the neutral
service model (`stack.yaml`), the engine contract every engine implements, the backends that pick
a cluster provider and an engine at run time, and a conformance suite. Module
`github.com/blairham/stack-spec`, Go 1.27. It depends on nothing else in its family; everything
else depends on it.

A second module, `plugin` (`github.com/blairham/stack-spec/plugin`, tags `plugin/vX.Y.Z`), is the
engine plugin protocol: the `stack-engine` family, gRPC `stackspec.engine.v1.Engine` (generated into
`plugin/enginev1` from `plugin/proto`), `serve.Engine` and `dial.Engine`. It imports plugin-registry
and gRPC, which is why it is its own module. Its `go.mod` replaces stack-spec with `../`, so it
builds against this tree; its `require` must still name a released stack-spec that has what it uses,
since consumers ignore the replace. `make build` and `make test` run in both modules (`MODULES`).
Its dial tests launch the test binary as a real plugin and run the conformance suite over the wire.

**Pre-release.** All four packages are implemented: `stack` (the model), `engine` (the
contract, its registry and `CheckStack`), `backends` (`backends.yaml`, go-flags binding, `--set` and environment overrides,
precedence and the record) and `conformance` (the engine and backends-entry suites). No engine
runs the engine suite yet; its own tests run it against an in-memory fake, once conforming and
once per fault it must catch. A check of a feature the engine lacks skips, never passes.

## Quick reference

| | |
| --- | --- |
| `make build` | `go build ./...` |
| `make test` | `go test -race ./...` (no cluster, no docker) |
| `make fmt` / `make vet` / `make tidy` | gofumpt, `go vet`, `go mod tidy` |

## Design decisions

- **Small and slow-moving.** Every engine and tool in the family imports this module, so its
  public surface stays small. It is `v0` (breaking changes allowed) until two engines and one
  consumer pass its conformance suite; from `v1` it only ever gains fields.
- **The library never touches the process.** No environment reads, standard streams, `os.Exit`,
  signals, working directory or `$HOME`. Callers pass paths and values in. `context.Context` is
  the only way to cancel.
- **No package-level mutable state.** Defaults are functions, never exported `var`s. Registries
  are values a caller creates, not globals.
- **Strict and complete.** Decoding rejects unknown fields. Validation reports every error, with
  its location, in a deterministic order, not only the first.
- **A block is never silently ignored.** An engine claims its own engine block and refuses, with
  a typed error before anything runs, any block it cannot honor.
- **Secrets are references, never values.**
- **Options name their owner.** In `backends.yaml`, cluster options sit beside their `provider`
  and `engineOptions` beside their `engine`, so a default for one provider never applies to
  another. go-flags `env` tags are refused: the library never reads the environment.
- **The YAML library stays out of the API.** `internal/strictyaml` walks the parsed node tree
  itself, so every problem is located and reading continues after one; anchors, aliases and merge
  keys are refused so every tool sees exactly what is written.

## Conventions

- Go, gofumpt, golangci-lint v2 via the pre-commit hook (never by hand); SPDX header on every
  `.go` file. American English, no em dashes in prose.
- No names of other tools, organizations or their services in code, comments, tests or history:
  examples use neutral names (`example.dev`, `web`, `api`).
- The baseline's synced files (`.golangci.yml`, `.pre-commit-config.yaml`, `.gitleaks.toml`,
  `.yamllint.yml`, `.editorconfig`, `.github/renovate.json5`, `.github/CODEOWNERS`, the Scorecard and
  CodeQL workflows) are rendered by `blairham/.github`'s `make sync REPO=stack-spec`; never
  hand-edit them. It is listed in `repos.yml` there, so the weekly drift check covers it.

## CI/CD

- `ci.yml` calls `blairham/.github`'s `go-ci.yml` (Pre-commit, Build and test, Fuzz); its checks
  report as `CI / <job>`.
- `pr-title.yml` requires a Conventional Commit title: it is the changelog entry and the bump.
- Releases are release-please's (`release-please.yml`): merging its `chore(main): release X.Y.Z`
  pull request tags and calls `release.yml`, which runs `go-release.yml`. It is a library, so
  nothing is built: the release is the tagged source archive, a signed `checksums.txt` and
  provenance. The first release is `v0.0.0`.
- The repository needs the same settings as the other release-please repos: the
  `RELEASE_APP_CLIENT_ID` variable, the `RELEASE_APP_PRIVATE_KEY` secret, private vulnerability
  reporting, and a `main` ruleset requiring the CI, CodeQL and PR title checks.

## Testing

- `go test -race ./...` needs no cluster and no docker. Files a test reads or writes live under
  `t.TempDir()`; tests never read the real home directory or environment.
- New functionality comes with tests in the same pull request; a bug fix with the test that would
  have caught it.
