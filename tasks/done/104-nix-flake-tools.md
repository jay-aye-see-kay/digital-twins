# 104: Development tools from a Nix flake, and how the twin ships

Depends on: none

## Goal

Every tool the repository's development and capture work uses comes from one Nix flake's `devShell`, pinned by `flake.lock`, with mise kept only as the task runner. The docs and comments describe how the twin ships and finds its runtime dependencies the way the human set it out on 2026-12-10 (below).

## Context

- `mise.toml` pins go, golangci-lint, node, oxfmt (from npm) and gh, but git, jq, curl, openssl and shellcheck float on whatever is on `PATH`.
- gh 2.105.0 can't be installed: mise 2026.11.6 fetches Sigstore's TUF trust root through macOS's native TLS, which can't speak TLS 1.3, and `tuf-repo-cdn.sigstore.dev` now refuses anything older ([jdx/mise#16409](https://github.com/jdx/mise/issues/16409)). So `mise run check` stops at `TestGhCLI` and `TestGhDifferential`, and every card since has run lint and the formatters by hand. Nix fetches by content hash, so there is no attestation round trip.
- The human's view on pinning: exact versions don't matter. What matters is one pinned set of versions that is updated deliberately (`nix flake update`) and can be rolled back.
- Running the gh tests against gh 2.106.0 (the machine's Nix gh) on 2026-12-10, before this card, showed:
  - 2.106.0 uses advanced issue search: `search(type: ISSUE_ADVANCED)` in GraphQL and `advanced_search=true` on REST `/search/issues`, for `gh pr list --author` and `gh search prs`.
  - `TestGhCLI` still expects `gh issue list` to answer not implemented, but milestone 2 implemented `Repository.issues`.
  - `TestGhDifferential`'s `pr-status` fails for all four personas against its gh 2.105.0 recordings.

### How the twin ships (the human, 2026-12-10)

The plan is a **single binary** that people run however they like, for example in Docker, or with Nix with its dependencies bundled. The human may or may not publish such bundles.

It runs as best it can with what it has. If it finds a `git` binary of a suitable version, it uses it. If not, the parts of the program that need git (clones, and anything else that shells out) answer with errors, and the rest keeps working. The same goes for any other runtime dependency.

Shipping the twin as a Nix package is an idea, **not a plan**. Say so in a comment in the flake.

## In scope

- **The flake:**
  - A `flake.nix` with a `devShell` holding go, golangci-lint, gh, git, jq, curl, openssl, shellcheck, mise (from nixpkgs, not the system's), and oxfmt (from nixpkgs if it is there, otherwise the smallest pinned way to get it).
  - `flake.lock` committed, and an `.envrc` with `use flake` for direnv users.
  - The comment saying a Nix package for the twin is an idea, not planned.
  - Go's exact version may come from a `toolchain` line in `go.mod` if one is needed; otherwise nixpkgs' Go is fine.
- **mise:** remove `[tools]` from `mise.toml` and keep the tasks. Tasks that relied on mise installing tools now assume the devShell. Make `mise run check` and `verify` work inside `nix develop` with no `MISE_AUTO_INSTALL` workaround.
- **gh tests:**
  - They check gh's version against a pin that matches the flake's gh. On a mismatch they say to re-pin after `nix flake update`, and how.
  - They find gh on `PATH` (no `mise which gh`).
  - Regenerate `internal/github/graphql/testdata/gh-queries.json` with `scripts/gh-queries.sh` (offline, as card 039 describes).
  - Update the expectations: advanced search, and `gh issue list` now implemented.
  - `pr-status` can't be re-recorded without the test org. Find why it differs; if it's a gh 2.106.0 change, declare it in the test with that reason and leave the re-recording for the test org.
- **Runtime dependencies in the binary:** check how the server finds `git` today (`gitserve`, `docs/git.md`).
  - Make a missing or unsuitable `git` fail only the features that need it, with a clear error, not the whole server.
  - Log what was found at startup.
  - If that is more than a small change, do the documentation part here and file a backlog note for the code.
- **Documentation cleanup:** align AGENTS.md, the docs, card templates and code comments with the shipping description above and with the flake. In particular:
  - AGENTS.md's Goal sentence ("a single hermetic binary (shipped with the pinned git…)").
  - The Git section, `docs/git.md`'s decisions, and `docs/initial-brief.md` where it disagrees. The brief is history, so add a pointer rather than rewrite it.
  - The feedback loop section and every doc that says `mise install`, `mise exec`, `MISE_AUTO_INSTALL`, or that the gh pin tests are expected to fail.
  - `tasks/backlog/git-push-groundwork.md`'s "pinned git version".
  - Record the decision as a short note in `docs/` (how the twin ships and finds its dependencies; tools from a Nix flake) and link it from AGENTS.md.

## Out of scope

- Building a Nix package, Docker image or any release artefact.
- Recording anything on GitHub.
- Editing finished cards' Outcomes: they are history.

## Done when

- [ ] Inside `nix develop`, `mise run check` and `mise run verify` pass with no tests skipped or failing for a missing tool, `TestGhCLI` and `TestGhDifferential` included (bar a declared `pr-status` difference).
- [ ] `mise.toml` has no `[tools]`. No doc tells anyone to use `MISE_AUTO_INSTALL`, `mise install` or `mise exec` for tools, or to expect the gh tests to fail.
- [ ] AGENTS.md and the docs describe shipping as above, and none says the twin ships with a pinned git.
- [ ] The flake says a Nix package is an idea, not a plan.

## Outcome

- **The flake** (`flake.nix`, `flake.lock`, `.envrc` with `use flake`): a `devShell` with go 1.27.4, golangci-lint 2.15.0, gh 2.106.1, git 2.56.1, jq 1.8.2, curl 8.23.0, openssl 3.5.9, shellcheck 0.11.0, mise 2026.11.6 and oxfmt 0.80.0, all from nixpkgs-unstable (locked at 2026-12-08). A comment says a Nix package for the twin is an idea, not a plan.
- **mise** keeps its tasks and has no `[tools]`. `mise run check` and `verify` pass inside `nix develop` with nothing failing or skipped, `TestGhCLI` and `TestGhDifferential` included.
- **The gh tests** find gh on `PATH` (or `TWIN_GH`) and check it against `ghPin` (2.106.1) in `cmd/github-twin/gh_test.go`; on a mismatch they say to re-pin after `nix flake update` and point at `docs/tools-and-shipping.md`, which has the steps. `gh-queries.json` was regenerated offline with `scripts/gh-queries.sh` (243 queries). Expectations changed: gh 2.106's advanced search (`search(type: ISSUE_ADVANCED)`, `advanced_search=true`) is the declared not-implemented, and `gh issue list` now works.
- **`pr-status`**: it was not a gh 2.106 change. The declaration expected `Query.search` to be not implemented, which card 098 implemented, so it had been stale since then (nobody saw it: `mise run check` stopped earlier at the gh pin). The twin still fails `pr-status`, naming `PullRequest.baseRef`, `Commit.statusCheckRollup` and the `review-requested:` qualifier of `search(query:)`. The declaration now says that. The recordings are untouched and the 2.105.0 recordings still stand for the output; re-record with the test org.
- **Runtime git**: the code already answered only git requests with an error (500, `ErrNoGit`) when git is missing. Added `gitserve.Found` and a startup log line (`github-twin: git: git version 2.56.1 at ...`, or that there is none). A minimum version, to refuse an unsuitable git, is not done: it is in `tasks/backlog/git-push-groundwork.md`, reworded.
- **Docs**: new `docs/tools-and-shipping.md` (the decision; linked from AGENTS.md), AGENTS.md's Goal and feedback loop, README, `docs/server.md`, `docs/git.md`, `docs/initial-brief.md` (a pointer, not a rewrite), `tasks/backlog/git-push-groundwork.md`, and comments in `gh_test.go`, `gh_differential_test.go`, `validate_gh_test.go`, `mise.toml` and `scripts/capture/dry-run.sh`. Finished cards, captures and the 2.105.0 capture script comment are history and unchanged.
- The user must run `direnv allow` once (or use `nix develop`).
