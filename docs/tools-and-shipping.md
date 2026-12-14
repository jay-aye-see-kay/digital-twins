# Tools and shipping

> The 2026-12-10 decision (card 104): development tools come from one Nix flake, and the twin is a single binary that runs as best it can with what it finds.

## Development tools

Every tool development and capture work uses comes from the `devShell` in `flake.nix`, pinned by `flake.lock`: go, golangci-lint, gh, git, jq, curl, openssl, shellcheck, mise and oxfmt, all from nixpkgs-unstable. Enter it with `nix develop`, or with direnv (`.envrc` is `use flake`; run `direnv allow` once).

- Exact versions don't matter. One pinned set that is updated on purpose (`nix flake update`) and can be rolled back (revert `flake.lock`) does.
- [mise](https://mise.jdx.dev) is only the task runner: `mise.toml` has tasks and no `[tools]`. Run `mise run check`, `verify` and the rest inside the dev shell. Nothing here uses `mise install`.
- Nix fetches by content hash, which also avoids the Sigstore attestation round trip that stopped mise installing gh on macOS ([jdx/mise#16409](https://github.com/jdx/mise/issues/16409)).
- Go's version is the one nixpkgs has; `go.mod` says the minimum.

### After `nix flake update`

The gh CLI is a consumer the twin is checked against (`TestGhCLI`, `TestGhDifferential`, `TestValidationAcceptsGhQueries`), and another gh version sends other queries, so the tests name the version they were written for (`ghPin` in `cmd/github-twin/gh_test.go`) and fail, under `mise run check` and `verify`, if the flake's gh differs. To re-pin:

1. In `nix develop`, run `gh --version` and set `ghPin` to it.
2. Regenerate the queries gh sends: start a twin as `scripts/gh-queries.sh`'s header says, and run it. It talks only to the twin.
3. Run the tests and update what the new gh changed (as card 104 did for advanced search). A command that now differs from its recording against real GitHub is declared in `declaredGhDiffs` with its cause; the recording is not edited, and is re-recorded when the test org is available ([fidelity](fidelity.md)).

## How the twin ships

The plan is a **single binary** that people run however they like: in Docker, or with Nix with its dependencies bundled. Whether bundles are published is open.

It runs as best it can with what it has. If it finds a `git` binary of a suitable version, it uses it. If not, the parts that need git (clones, and anything else that shells out) answer with errors, and the rest keeps working. The same goes for any other runtime dependency.

Today that means:

- `gitserve` looks `git` up on `PATH` once. Without it, git's endpoints answer 500 (`ErrNoGit`); the APIs, the control plane and everything else work.
- Startup logs what was found (`github-twin: git: git version 2.56.1 at /path/git`, or that there is none).
- Pushes need git 2.31 or later: the startup log says when the git found is older, and pushes then answer 500 while clones work (card 114). The twin doesn't pin git's version; the dev shell's git is what its tests run against.

Releases are binaries for linux and darwin (amd64, arm64) on GitHub Releases, tagged `v0.0.N` while alpha ([releasing](releasing.md)). Shipping the twin as a Nix package or a Docker image is an idea, not a plan. Nothing builds one.
