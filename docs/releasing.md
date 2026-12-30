# Releasing

> How the twins, `github-twin`, `buildkite-twin` and `npm-twin`, are released together as alpha `v0.0.N` binaries on GitHub Releases: a local `mise run release` tags a commit, and a tag-triggered workflow gates, builds and publishes it. Pushes to main also publish development images.

Checks run locally while working (`mise run check`, `verify`). Only version tags run the full release gate in Actions. Not every commit to main is released: you choose which, by tagging it.

**Which twins**: [`scripts/release/twins.txt`](../scripts/release/twins.txt), a line for each with its command and the seed in its image. The scripts and both workflows read it, and nothing else lists them. For another twin add its line, a `docker/<twin>/Dockerfile`, and its port and requests in `smoke-image.sh`; `TestEveryTwinIsReleased` fails until all are there, and for a `cmd/*-twin` that has no line.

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

`scripts/release/tag.sh` refuses a dirty tree, a branch other than main, a HEAD that isn't on `origin/main`, and a tag that exists. It runs the release gate, then makes an annotated tag and pushes it. The tag's message and the title of the release's page name every twin of `twins.txt`, by `scripts/release/title.sh`; `mise run t -- ./scripts/release` tries both, against a repository and a `nix` of its own. `SKIP_GATE=1` skips the local gate (the workflow still runs it).

## Upgrade notes

A release has a note in `docs/releases/<tag>.md` if it breaks something its users have (a seed, a saved log, an answer), or has something new to say to them. Commit it before the tag: the workflow puts it at the top of the release's page, so its links must be absolute. Its reader is whoever uses a twin today, and has five minutes: what is new, what changes under them with what to do, how to repair what no longer loads, and what is refused.

- [v0.0.10](releases/v0.0.10.md): releases, deployments and environments, Actions variables and secrets, commit comments, and a runner that really runs a job; a workflow file with an `environment` or a variable now starts its runs, and a log that v0.0.9 saved with such a push loads with other IDs.
- [v0.0.9](releases/v0.0.9.md): GitHub Actions in `github-twin`, and two new twins; workflow files start runs, and a log that v0.0.8 saved needs [a repair](releases/v0.0.9.md#saved-logs-and-seeds), and perhaps [another](releases/v0.0.9-blocks.md) if somebody is blocked in it.
- [v0.0.8](releases/v0.0.8.md): a seed that gives a member less than the base permission is refused; some answers changed, and a webhook subscribed to everything is told more.
- [v0.0.7](releases/v0.0.7.md): nothing to repair; a merge can come out differently, and an App subscribed to everything is told more.
- [v0.0.6](releases/v0.0.6.md): branch protection is enforced, so a seed's two old rule events become one, and a seeded push or merge is held to the rule.
- [v0.0.5](releases/v0.0.5.md): a seeded App needs its grant when it writes, so v0.0.4's example world and copies of it don't load.

## The gate

`scripts/release/gate.sh` (`mise run release:gate`), report only:

1. `mise run gen` must leave the tree unchanged: generated code, seeds and recordings are up to date.
2. golangci-lint, its format check, and oxfmt, as in `check`.
3. Every test in full ([`scripts/test.sh`](../scripts/test.sh)), not `check`'s `-short`, with `TWIN_GH_REQUIRED=1` so the gh CLI and npm tests run against the flake's gh and npm. Git gets no identity or settings from the machine, as on the workflow's runner, so a test that commits without naming who fails locally too. The fidelity replay is one of them, and its report is printed ([how the checks run](tools-and-shipping.md#how-the-checks-run)).

`mise run mutants` isn't part of it: it takes most of the machine, and the main session runs it every 10 to 20 cards ([agreement meters](mutation.md#the-rule-for-cards)).

To try it on GitHub's machines before there is a tag, `gh workflow run gate.yml --ref main` runs it alone.

The workflow runs the same script in the flake's dev shell on Linux, so the release is checked on Linux as well as on the machine that tagged it.

## The workflow

`.github/workflows/release.yml`, on a pushed `v*.*.*` tag:

- `gate`: installs Nix, then `nix develop -c scripts/release/gate.sh`.
- `image`: after the gate, publish the versioned image as below.
- `publish` (after the gate and image): `scripts/release/build.sh` cross-compiles with `CGO_ENABLED=0` for linux and darwin, amd64 and arm64, stamping `-X …/internal/engine.Version=<tag>`, into `dist/<twin>_<tag>_<os>_<arch>.tar.gz` (binary, LICENSE, README), with `SHA256SUMS` for `github-twin`'s and `<twin>_SHA256SUMS` for each other twin's, so that `sha256sum -c SHA256SUMS` never asks for another twin's files. Then `gh release create` publishes them with generated notes, below the version's [upgrade note](#upgrade-notes) if it has one. A `v0.*` tag is marked a pre-release.

A failed gate leaves only the tag: delete it (`git push --delete origin vX.Y.Z && git tag -d vX.Y.Z`), fix, and release again, or release the next number.

## The binary

`--version` prints the version a twin was built as (`dev` from `go build`), and startup logs it. `buildkite-twin` and `npm-twin` need nothing else. `github-twin` needs `git` on `PATH` at runtime for clones and pushes, and degrades without it ([tools and shipping](tools-and-shipping.md)). Its container includes Git.

## Container images

`.github/workflows/image.yml` builds and tests Linux amd64 and arm64 natively. Each job packages every twin's static binary with its example world (and, for `github-twin`, Git with the HTTP backend), checks its version, readiness, REST, shutdown and `github-twin`'s Git refs (`build-images.sh`, which runs on any machine with Docker), then pushes them by digest with provenance and an SBOM. Only after both jobs succeed does the workflow publish a multi-platform index for each, at `ghcr.io/jay-aye-see-kay/<twin>`:

- Push to main: `sha-<first 12 commit digits>` and, for the current tip, `edge`. These are smoke-tested, not release-gated.
- Release workflow: the version tag, e.g. `v0.0.3`. For reproducible builds pin the index digest (`@sha256:…`) from the workflow summary, not a movable tag.

The workflow uses its own token with `packages: write`. **A twin's first image is private**: after its first publication, check the package's settings and make it public for anonymous pulls. Verify with a clean Docker config and `docker buildx imagetools inspect ghcr.io/jay-aye-see-kay/<twin>:edge`.

A container runs as UID 10001, listens on all interfaces inside the container and uses temporary storage. Publish its ports on loopback only. `buildkite-twin` has one, 8081. `npm-twin` has two: 8084, npm's registry with `/_twin`, and 8085, its downloads API ([on which clock, and why](npm.md#the-example-world)). `github-twin`'s:

| Port | What                                                | Served                              |
| ---- | --------------------------------------------------- | ----------------------------------- |
| 8080 | The API, git and the control plane                  | Always                              |
| 8082 | The [container registry](packages.md#a-real-docker) | With `--container-addr 0.0.0.0:8082` |
| 8083 | The [npm registry](packages.md#reaching-it)         | With `--npm-addr 0.0.0.0:8083`       |

    docker run --rm -p 127.0.0.1:8080:8080 -p 127.0.0.1:8082:8082 ghcr.io/jay-aye-see-kay/github-twin:edge --container-addr 0.0.0.0:8082

The host's port may be another: what a client follows has the address it used. The registries' ports are a convention, not a default. Mount seeds read-only and readable by that UID. Pass `--seed-file=` for an empty world. The health check assumes the twin's own port, 8080, 8081 or 8084; override it if changing the internal port.
