# Releasing

> How `github-twin` is released as alpha `v0.0.N` binaries on GitHub Releases: a local `mise run release` tags a commit, and a tag-triggered workflow gates, builds and publishes it. CI runs nothing else.

Checks run locally while working (`mise run check`, `verify`). GitHub Actions runs only when a version tag is pushed, and only to gate and publish that release. Not every commit to main is released: you choose which, by tagging it.

```mermaid
flowchart LR
  A["mise run release"] --> B["checks: clean, on main, pushed"]
  B --> C["release gate (local)"]
  C --> D["tag v0.0.N, push the tag"]
  D --> E["workflow: release gate (CI)"]
  E --> F["build 4 platforms"]
  F --> G["GitHub pre-release"]
```

## Cutting a release

In `nix develop`, on main, with HEAD pushed:

    mise run release              # the next patch: v0.0.N+1 after the latest v0.0.N (v0.0.1 first)
    mise run release -- v0.0.7    # a given version

`scripts/release/tag.sh` refuses a dirty tree, a branch other than main, a HEAD that isn't on `origin/main`, and a tag that exists. It runs the release gate, then makes an annotated tag and pushes it. `SKIP_GATE=1` skips the local gate (the workflow still runs it).

## The gate

`scripts/release/gate.sh` (`mise run release:gate`), report only:

1. `mise run gen` must leave the tree unchanged: generated code, seeds and recordings are up to date.
2. golangci-lint, its format check, and oxfmt, as in `check`.
3. `go test ./...` in full, not `check`'s `-short`, with `TWIN_GH_REQUIRED=1` so the gh CLI tests run against the flake's gh.
4. `mise run fidelity`.

`mise run mutants` isn't part of it: it takes about 50 minutes, and the main session runs it every 10 to 20 cards ([agreement meters](mutation.md#the-rule-for-cards)).

The workflow runs the same script in the flake's dev shell on Linux, so the release is checked on Linux as well as on the machine that tagged it.

## The workflow

`.github/workflows/release.yml`, on a pushed `v*.*.*` tag:

- `gate`: installs Nix, then `nix develop -c scripts/release/gate.sh`.
- `publish` (only if `gate` passed): `scripts/release/build.sh` cross-compiles with `CGO_ENABLED=0` for linux and darwin, amd64 and arm64, stamping `-X main.version=<tag>`, into `dist/github-twin_<tag>_<os>_<arch>.tar.gz` (binary, LICENSE, README) and `SHA256SUMS`. Then `gh release create` publishes them with generated notes. A `v0.*` tag is marked a pre-release.

A failed gate leaves only the tag: delete it (`git push --delete origin vX.Y.Z && git tag -d vX.Y.Z`), fix, and release again, or release the next number.

## The binary

`github-twin -version` prints the version it was built as (`dev` from `go build`), and startup logs it. It needs `git` on `PATH` at runtime for clones and pushes, and degrades without it ([tools and shipping](tools-and-shipping.md)). There is no Docker image or Nix package yet.
