# Security Policy

## What stack-spec can do

stack-spec is a library: it runs **as the program that embeds it**. What it does:

- **It reads only the files and values it is given.** It never reads the environment, the working
  directory or the home directory; the caller passes paths in, and a stack's relative paths are
  resolved inside the root the caller names.
- **It never holds a secret's value.** The stack file carries secrets as references; resolving
  them is the engine's job, and no error, event or output of this library contains a value.
- **It runs nothing itself.** Engines registered with it do the running, with their own
  credentials.

## Supported versions

stack-spec is pre-stable (`v0.x`). Only the latest release receives fixes.

## Verifying a release

Releases are signed with [cosign](https://github.com/sigstore/cosign) keyless signing: the signature is tied to the
GitHub Actions workflow that built the release, not to a key someone could leak. `.github/workflows/release.yml`
runs the shared workflow in [blairham/.github](https://github.com/blairham/.github)
(`.github/workflows/go-release.yml`), so the signing identity is that shared workflow; the certificate also names this
repository. A release is built by a workflow running on `main` (release-please merges and tags, then calls it), so
the certificate names `main` as its ref and the release's commit as its SHA: pin the SHA, which ties the signature to
exactly that tag.

`checksums.txt` is signed; it lists the digest of the source archive. Verify the signature, then the archive against
it:

```sh
VERSION=v0.0.0
SHA=$(gh api "repos/blairham/stack-spec/commits/$VERSION" --jq .sha)
cosign verify-blob \
  --certificate-identity-regexp '^https://github\.com/blairham/\.github/\.github/workflows/go-release\.yml@' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --certificate-github-workflow-repository blairham/stack-spec \
  --certificate-github-workflow-sha "$SHA" \
  --bundle checksums.txt.sigstore.json checksums.txt
sha256sum --check --ignore-missing checksums.txt
```

Go modules are also pinned by the [Go checksum database](https://sum.golang.org): `go get` refuses a tag whose
content changed.

## Reporting a vulnerability

Report it privately through
[Security → Report a vulnerability](https://github.com/blairham/stack-spec/security/advisories/new),
not in a public issue.
