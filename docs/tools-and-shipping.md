# Tools and shipping

> The 2026-12-10 decision (card 104): development tools come from one Nix flake, and the twin is a single binary that runs as best it can with what it finds.

## Development tools

Every tool development and capture work uses comes from the `devShell` in `flake.nix`, pinned by `flake.lock`: go, golangci-lint, gh, git, jq, nodejs (for its npm), curl, openssl, shellcheck, mise and oxfmt, all from nixpkgs-unstable. Enter it with `nix develop`, or with direnv (`.envrc` is `use flake`; run `direnv allow` once).

- Exact versions don't matter. One pinned set that is updated on purpose (`nix flake update`) and can be rolled back (revert `flake.lock`) does.
- [mise](https://mise.jdx.dev) is only the task runner: `mise.toml` has tasks and no `[tools]`. Run `mise run check`, `verify` and the rest inside the dev shell. Nothing here uses `mise install`.
- Nix fetches by content hash, which also avoids the Sigstore attestation round trip that stopped mise installing gh on macOS ([jdx/mise#16409](https://github.com/jdx/mise/issues/16409)).
- Go's version is the one nixpkgs has; `go.mod` says the minimum.

### After `nix flake update`

The gh CLI is a consumer the twin is checked against (`TestGhCLI`, `TestGhDifferential`, `TestValidationAcceptsGhQueries`), and another gh version sends other queries, so the tests name the version they were written for (`ghPin` in `cmd/github-twin/gh_test.go`) and fail, under `mise run check` and `verify`, if the flake's gh differs. To re-pin:

1. In `nix develop`, run `gh --version` and set `ghPin` to it.
2. Regenerate the queries gh sends: start a twin as `scripts/gh-queries.sh`'s header says, and run it. It talks only to the twin.
3. Run the tests and update what the new gh changed (as card 104 did for advanced search). A command that now differs from its recording against real GitHub is declared in `declaredGhDiffs` with its cause; the recording is not edited, and is re-recorded when the test org is available ([fidelity](fidelity.md)).

npm is another consumer the twin is checked against (`TestNPM…` in `internal/github/registry/npm`, `internal/server`, `internal/npmdoc/npmtest` and `internal/npm`), pinned with its node the same way: `Pin` and `NodePin` in `internal/npmdoc/npmtest`. The flake has nixpkgs' `nodejs`, whose npm comes with it. To re-pin:

1. In `nix develop`, run `npm --version` and `node --version`, and set both.
2. Take the body of a publish again, which the tests compare with what npm sends: `TWIN_NPM_CAPTURE=$PWD/internal/github/registry/npm/testdata/publish.body mise run t -- ./internal/github/registry/npm -run 'TestNPMPublishes$'`. It talks only to the twin.
3. Take what its commands ask npm's registry for again, which [the description of npm's API](npm.md#what-holds-it-to-the-evidence) is held against: `TWIN_NPM_SENT=1 mise run t -- ./internal/npm/spec -run 'TestNPMSends$'`.
4. Read what changed in both, run the tests, and fix what the new npm does otherwise: what it retries, its error codes, and the members of a manifest it normalises, which decide a webhook's [`npm_metadata`](packages.md#webhooks).

Without the pinned gh or npm the tests that need it are skipped, and say why; `TWIN_GH_REQUIRED`, which `check`, `verify` and the release gate set, makes them fail for either.

### Buildkite's clients

They are Go modules, so Go pins them, with checksums, and the flake has neither. What each asks the twin and is answered is a file, [read as a list](buildkite.md#buildkites-own-clients), that its test holds it to.

| Client | Pinned in | To upgrade |
| --- | --- | --- |
| `go-buildkite` | `go.mod`, for tests and [`examples/buildkite`](../examples/buildkite/main.go); lint keeps it out of the twins | `go get github.com/buildkite/go-buildkite/v5@<version>`, then `TWIN_GO_BUILDKITE_UPDATE=1 mise run t -- ./cmd/buildkite-twin -run 'TestGoBuildkite$'` |
| `bk` | `cmd/buildkite-twin/testdata/bk/go.mod`, a module of its own, as it brings some hundred others with it. The test builds it, which takes a minute the first time | There, `go get github.com/buildkite/cli/v3@<version>` and `go mod tidy`; then `TWIN_BK_UPDATE=1 mise run t -- ./cmd/buildkite-twin -run 'TestBK$'` |

Then read what changed in the file. A machine that can't fetch `bk`'s modules skips its test, or fails it under `TWIN_GH_REQUIRED`.

### Docker

`TestRealDockerPushesAndPulls` (`internal/server`) runs the machine's own `docker` against the twin's container registry. It isn't in the flake: most of what it sends is the daemon's, which a flake can't pin, and `nix develop` keeps the `docker` that is on `PATH`. So the test names no version, and logs both.

- **Skipped, with the reason**, without a `docker`, without a daemon that answers, or where the daemon can't reach this machine's loopback, under `TWIN_GH_REQUIRED` too: `check`, `verify` and the release gate pass without one. To have it fail instead: `TWIN_DOCKER_REQUIRED=1 mise run t -- ./internal/server -run TestRealDocker -v`.
- **It isn't in the [contract registry](contracts.md)**, whose rows can't be skipped.
- **It fetches nothing and leaves nothing.** Its images are made from nothing with `docker import`, named by the twin's address and `twin-test-`, and removed; its logins are in a [configuration of its own](packages.md#a-real-docker). A test that is killed can leave images: `docker images | grep twin-test-`.

## How the checks run

Measured on 2026-12-23, on a 10-core laptop, after agents' test runs were seen to keep every core busy.

- **Tests run on 2 cores a binary** (`go test -cpu 2`): `mise run t -- <packages and flags>` for a narrow run, and [`scripts/test.sh`](../scripts/test.sh) for `check`, `verify` and the release gate. With every core, the tests contend for locks under the pure-Go SQLite: the same tests of `internal/server` took 19 s and 104 CPU-seconds, against 13 s and 28 on 2. Don't run a bare `go test ./...`.
- **The recordings are replayed once.** `scripts/test.sh` runs `internal/fidelity` verbosely beside the other packages, on 4 cores since its replays run in parallel, and prints the report that `TestReplay` logs. That test fails on what `mise run fidelity` fails on, so neither `verify` nor the gate runs the command as well.
- **Tests that only read share a world.** Building the base world is most of what a small test of `internal/github/rest` or `internal/github/graphql` costs, so `readBase(t)` gives the one world its package's reading tests all ask, and `newBase(t)` a world of the test's own. A test that writes, replaces the handler, or depends on what was asked before (budgets, random draws) takes `newBase`; `readBase` fails a test during which the shared world gained an event or its clock moved. In `internal/fidelity`, `replayed(scenario)` is the one replay of a recording against the twin as it is, shared the same way.
- **Tests that write copy a world.** A world of a test's own is built from its whole seed only the first time a test binary asks for it. After that `twintest.SeededOn` starts each twin from an image of the base world its seed begins with (`twin.Image`: the saved log, and SQLite's serialisation of the projection; `twin.Config.From`): the log is loaded as ever, the projection starts as the image has it, and only the seed's events after the base's are ticked. Such a twin is the twin a load of the seed makes, row for row, and through the same writes their saved logs are the same bytes (`TestACopyIsAFreshLoad`, `TestAnImageUnderASeed`); nothing is shared, so what one test writes no other sees. The base world is 13 ms from its image against 277 ms from its seed. An image carries nothing the log caused outside the projection, so a twin with webhooks or the events feed starts from one only when the image's events leave both empty (no webhook yet, and all before the feed's window), which the base world's do; one with a blob store or a wall clock is built from its seed. An image is about a megabyte, kept for the life of the binary, and no flag of the command starts from one.
- **Tests reuse a copied world's database.** `twintest.SeededOn`'s images are `Reusing` (`twin.Image.Reusing`, [`reuse.go`](../internal/projection/reuse.go)): closing such a twin puts its database back as the image has it, and the next twin from the image starts on it, its schema read and its statements prepared. The connection holds one transaction from the image on, a tick is a savepoint in it, and closing rolls it back.
  - What is handed on is the connection under `database/sql`. Each twin has a `*sql.DB` of its own, so what a finished test still holds fails, and rows it left open keep the connection from the next.
  - A connection is closed instead of handed on when a statement ran that a rollback doesn't undo (anything but a query or a change to rows, so a pragma or a commit), when a statement is still open, when the outer transaction has ended, or when the database's bytes after the rollback aren't the image's.
  - At most 12 idle connections are kept a binary, about 10 MB each.
  - Only tests ask for it. No command starts from an image, so its ticks are SQLite's own transactions. A test must close its twin for the next to have its database.
- **A sound webhook payload is checked once.** `webhooktest.Checked` validates every payload a test renders, and remembers the ones with nothing wrong by name and body, so the next test to render the same bytes doesn't validate them again; `webhooktest.At` takes the server's port out of the comparison. One with something wrong fails every test that renders it.
- **Lint leaves out the generated servers** ([`scripts/lint-packages.sh`](../scripts/lint-packages.sh)): gqlgen's `exec` and `model`, and ogen's `oas`. Their issues are dropped as generated code anyway, the compiler still checks them, and analysing them takes minutes each time they are regenerated. `verify` lints before it tests, so a lint failure stops it in under a minute.
- **Checkouts share Go's cache.** The dev shell sets `GOFLAGS=-trimpath`, which keeps a checkout's directory out of the cache's keys, so a new git worktree doesn't compile the module again. A failing test's file names are then relative to the module, not absolute.
- **One temporary directory per checkout.** `nix develop` gives every shell a new `TMPDIR`, which `t.TempDir` reads, so Go would never reuse a result of a package that calls it. The dev shell sets `/tmp/digital-twins-<a number from the checkout's path>` instead.
- **A test that runs a script says what the script reads.** Go reuses a package's test result while the Go code and the files the test binary itself opened are unchanged; it sees nothing of what a child process opened. So such a test names the script and what it reads with `testinput.Files` (a directory stands for every file directly in it), and the packages the script builds or runs with `go` with `testinput.Built`.
- **What a large world costs** is `internal/scale`: a repository told to any number of events, with a commit, five workflow runs and their jobs for every fifty and a pull request left open for every five hundred, and the CPU time of a start, a push, a report and the reads that matter. The suite runs it at 700 events, to show that it works; `TWIN_SCALE=5000,50000 mise run t -- ./internal/scale -run TestScale -v -timeout 60m` measures. It is the process's CPU time, as the machine is shared.
- **The race detector** isn't in `verify`. Use it with `-run` on new concurrent code; whole packages (`internal/server`, `internal/github/rest`) take 15 to 30 minutes under it.

## How the twin ships

The plan is a **single binary** that people run however they like: in Docker, or with Nix with its dependencies bundled. The container image bundles Git.

It runs as best it can with what it has. If it finds a `git` binary of a suitable version, it uses it. If not, the parts that need git (clones, and anything else that shells out) answer with errors, and the rest keeps working. The same goes for any other runtime dependency.

Today that means:

- `gitserve` looks `git` up on `PATH` once. Without it, git's endpoints answer 500 (`ErrNoGit`); the APIs, the control plane and everything else work.
- Startup logs what was found (`github-twin: git: git version 2.56.1 at /path/git`, or that there is none).
- Pushes need git 2.31 or later: the startup log says when the git found is older, and pushes then answer 500 while clones work (card 114). The twin doesn't pin git's version; the dev shell's git is what its tests run against.

Releases are binaries of each twin for linux and darwin (amd64, arm64) on GitHub Releases, tagged `v0.0.N` while alpha ([releasing](releasing.md)). GHCR also serves a Linux image of each for both architectures. There is no Nix package.
