# digital-twins

> Digital twins of the services dev-tooling pipelines read, starting with GitHub: deterministic, high-fidelity behavioural clones for testing.

Experimental. Start with [AGENTS.md](AGENTS.md) for the goal and architecture rules, and the [initial brief](docs/initial-brief.md) for the original intent.

## Running the GitHub twin

Alpha binaries for linux and macOS are on the [releases page](https://github.com/jay-aye-see-kay/digital-twins/releases) ([releasing](docs/releasing.md)). Upgrading with your own seed or a saved log? Read the [upgrade notes](docs/releasing.md#upgrade-notes): v0.0.5 refuses some that v0.0.4 loaded. Or run the [multi-platform image](docs/releasing.md#container-images) with Git and the example world included:

    docker run --rm -p 127.0.0.1:8080:8080 ghcr.io/jay-aye-see-kay/github-twin:edge

Use a release tag or digest in tests. Keep the unauthenticated control plane on a trusted network. To load your own readable JSONL file:

    docker run --rm -p 127.0.0.1:8080:8080 -v "$PWD/seed.jsonl:/seed.jsonl:ro" ghcr.io/jay-aye-see-kay/github-twin:edge -seed-file /seed.jsonl -clock wall

Or from source:

    go run ./cmd/github-twin -seed-file internal/world/base.jsonl

It serves GraphQL (`/graphql`) and REST (everything else) on one host like `api.github.com`, and the `/_twin` control plane, on `127.0.0.1:8080`. The twin models organisations, issues, Git data, pull requests, checks, branch protection with rulesets and the merge queue, webhooks and packages, with [different levels of coverage](docs/milestones-scope.md). Unsupported operations and fields say so explicitly. [Archives and raw files](docs/domain-git.md#contents) download locally by default. Use only fixture credentials. For a private download, send the fixture token on the download request too.

With the supplied seed, try:

    curl -s localhost:8080/_twin/status
    curl -s -H 'Authorization: Bearer fake-token-alice' localhost:8080/users/alice    # REST: the profile, with URLs back to this twin
    curl -s -H 'Authorization: Bearer fake-token-alice' localhost:8080/graphql \
      -d '{"query":"{ viewer { login } organization(login: \"acme\") { repositories(first: 5) { nodes { name } } } }"}'
    curl -s -X POST localhost:8080/_twin/clock -d '{"advance":"1h"}'
    curl -s localhost:8080/_twin/events                                         # the log, as a seed

A repository's workflow files start their runs, and rules say how the jobs go ([how](docs/actions.md#rules-that-run-jobs)), so a push has its checks with nobody playing CI:

    curl -s localhost:8080/_twin/runners -d '{"start_after":5,"run_for":90,"outcome":{"conclusion":"success","log":"ok\n"}}'

It serves `git clone` too, at GitHub's paths, with a token as the password ([docs/git.md](docs/git.md)):

    git clone http://x-access-token:fake-token-alice@localhost:8080/acme/api.git

Flags (each also an environment variable) choose the listen address, the seed file, the clock (`step`, `manual` or `wall`), its start and step, the random seed, and where the served repositories are written. `github-twin -h` lists them, and [docs/server.md](docs/server.md) explains them and the control plane. Point a consumer at it by setting its API base URL (Octokit's `baseUrl`, for example).

## Running the Buildkite twin

`buildkite-twin` is a second twin, of Buildkite Pipelines' REST API. It is younger: people, tokens, clusters, queues, pipelines, builds and jobs that can be retried, unblocked and cancelled and that time out, their logs and artifacts, agents as a test tells them, rules that run jobs, and webhooks are there, and [the list of what is served](internal/buildkite/rest/served.txt) is exact. Every other documented endpoint answers a 501 that names it. All of it is written from Buildkite's documentation, or [believed where that says nothing](docs/buildkite.md#what-is-built): **nothing has been compared with the real Buildkite yet**.

It has binaries on the same [releases page](https://github.com/jay-aye-see-kay/digital-twins/releases), from v0.0.9 on, and an image with [an example world](docs/buildkite.md#the-example-world):

    docker run --rm -p 127.0.0.1:8081:8081 ghcr.io/jay-aye-see-kay/buildkite-twin:edge

Or from source:

    go run ./cmd/buildkite-twin -seed-file internal/buildkite/world/base.jsonl

It serves what `api.buildkite.com` does, and the `/_twin` control plane, on `127.0.0.1:8081`, so both twins can run. With the example world, try:

    curl -s localhost:8081/_twin/status
    curl -s -H 'Authorization: Bearer fake-token-alice' localhost:8081/v2/user
    curl -s -H 'Authorization: Bearer fake-token-alice' 'localhost:8081/v2/organizations/acme/builds?state=failed'

Say that every job runs for a second and passes, ask for a build, and read what became of it:

    curl -s localhost:8081/_twin/runners -d '{"run_for":1,"outcome":{"exit_status":0,"log":"--- Docs\nok\n"}}'
    curl -s -H 'Authorization: Bearer fake-token-alice' localhost:8081/v2/organizations/acme/pipelines/docs/builds \
      -d '{"commit":"HEAD","branch":"main","message":"Try the twin"}'
    curl -s -H 'Authorization: Bearer fake-token-alice' localhost:8081/v2/organizations/acme/pipelines/docs/builds/3

Such [a rule](docs/buildkite.md#rules-that-run-jobs) can also fail the first try, upload the rest of a pipeline or leave artifacts, and without one a job waits, or [a test says what became of it](docs/buildkite.md#running-it).

A token has Buildkite's 50 requests a minute, and the minute is the twin's: a consumer that polls needs [the clock moved, or a higher limit](docs/buildkite.md#rate-limits). [The Buildkite twin](docs/buildkite.md#running-it) has its flags, events and rules.

### With a backend, a report and `bk`

[`examples/buildkite`](examples/buildkite/main.go) is two programs to copy, written with Buildkite's own Go client: one starts a build and waits for it [by webhook](docs/buildkite.md#webhooks), and one reads a month of builds for its flaky tests, slow steps and waits. They need a twin that sends its webhooks and runs its jobs by itself, which one on a wall clock does. Stop the twin above, and start:

    go run ./cmd/buildkite-twin -clock wall -seed-file internal/buildkite/world/base.jsonl

In another terminal, have the next tests fail and every other job pass, then run a build of `web`. The backend hears that it failed, retries what did, opens the block before the deploy, and says how it ended:

    export BUILDKITE_API_TOKEN=fake-token-owen BUILDKITE_WEBHOOK_SECRET=a-secret
    curl -s localhost:8081/_twin/runners -d '{"name":"tests","times":1,"run_for":1,"outcome":{"exit_status":2,"log":"FAIL\n"}}'
    curl -s localhost:8081/_twin/runners -d '{"run_for":1,"outcome":{"exit_status":0,"log":"ok\n"}}'
    go run ./examples/buildkite run -api http://localhost:8081 -org acme -pipeline web -open approve -field version=2.3.0

And the report, of [the example world's](docs/buildkite.md#the-example-world) June. It asks for more than 50 requests, so raise the limit first, or it waits for the next minute, as it would for Buildkite's:

    curl -s localhost:8081/_twin/limits -d '{"organization":"acme","rest":10000,"rest_user":10000}'
    go run ./examples/buildkite report -api http://localhost:8081 -org acme -from 2025-06-01 -to 2025-07-01

Buildkite's `bk` works too, [for what the twin serves](docs/buildkite.md#buildkites-own-clients). Give it both addresses, or what it asks of GraphQL goes to Buildkite:

    export BUILDKITE_REST_API_ENDPOINT=http://localhost:8081/ BUILDKITE_GRAPHQL_ENDPOINT=http://localhost:8081/v1 BUILDKITE_ORGANIZATION_SLUG=acme
    bk build list --pipeline shop --state failed

## What can I exercise?

Run `mise run contracts` in the dev shell for [offline workflow checks](docs/contracts.md). Each example names a source and its limits. This is a count of working examples, not a percentage of GitHub's API.

| Workflow | What the examples check | Limits |
| --- | --- | --- |
| App startup | Discover installations, obtain a token, list private repositories and read PRs and files | No token renewal |
| App review gate | A [whole consumer](docs/app-writers.md#a-review-gate): check runs, one marker comment, reviews, a blocking thread, a push, a new base, and a person's merge | Believed, no recording has an App writing. An App merges, and its verdict counts, only with `contents:write` |
| Ingestion | Page through PRs as a user or installation, resume at a tied timestamp and refresh comments independently of the PR | Seeded changes, not live sync timing |
| Review threads | Follow independent cursors for threads and replies at 100 and 101 items | No concurrent edits |
| PR automation | Open, edit, close and reopen a PR; switch between draft and ready; read through REST and GraphQL | User writes; an App can't open or edit a PR |
| Review comments | Post a standalone comment and reply to a published thread through REST; read through both APIs | Current diff; no replies to replies |
| Code review | Request and remove reviewers; submit directly, publish or discard a pending review, and dismiss an approval | Current diff; no team request clearing |
| Downloads | Follow archive and private file links locally | Local routing, not GitHub's redirect host |

These checks exercise a seeded twin, not a production integration. Unsupported cases such as converting an issue into a pull request are explicit, not simulated successes.

## Measuring fidelity

Run `mise run fidelity` in the dev shell to replay real GitHub recordings offline. Compare [whole requests, individual values and coverage](docs/fidelity.md#whole-requests-and-regressions) separately. An implemented field need not have been observed on GitHub; a matching redirect alone doesn't test a download. Use `MILESTONE=4 go run ./cmd/fidelity graphql-coverage` to see the pull request evidence gaps.

## Layout

| Path | What |
| --- | --- |
| `cmd/github-twin/` | The binary: flags, seed file, graceful shutdown |
| `cmd/buildkite-twin/`, `internal/buildkite/` | The Buildkite twin on the same engine: its binary, and its domains, API and example world |
| `internal/server/` | HTTP routing, the lock around API requests, `/_twin` |
| `internal/engine/` | What any twin stands on: log, clock, projection and the one mutex, and the `/_twin` every twin has |
| `internal/twin/` | The GitHub twin on the engine: its domains, webhooks, events feed and budgets |
| `internal/github/` | The generated GraphQL and REST APIs, git serving, and authentication |
| `internal/eventlog/`, `internal/projection/` | The event log and the SQLite projection, one package per domain (organisations, pull requests, packages, webhooks) |
| `internal/gitmodel/` | The git the pull request domain needs: commits with real SHAs, merge bases, diffs, merges |
| `internal/gitrepo/` | Writes a repository's commits and refs into a real bare repository for git to serve |
| `internal/story/`, `internal/world/` | The story builder, and the base world it tells |
| `examples/` | Consumers to copy: a GitHub App that reviews, and a backend and a report for Buildkite |
| `docs/` | Design notes; `initial-brief.md` |
| `tasks/` | Task cards; see [tasks/README.md](tasks/README.md) |

## Developing

The tools come from a Nix flake: `nix develop` (or direnv, `.envrc`), then [mise](https://mise.jdx.dev) runs the tasks ([tools and shipping](docs/tools-and-shipping.md)).

    mise run check    # report-only
    mise run verify   # may auto-fix
