# digital-twins

> Digital twins of the services dev-tooling pipelines read, starting with GitHub: deterministic, high-fidelity behavioural clones for testing.

Experimental. Start with [AGENTS.md](AGENTS.md) for the goal and architecture rules, and the [initial brief](docs/initial-brief.md) for the original intent.

## Running the GitHub twin

Alpha binaries for linux and macOS are on the [releases page](https://github.com/jay-aye-see-kay/digital-twins/releases) ([releasing](docs/releasing.md)). Upgrading? Read [what v0.0.10 has and what it changes](docs/releases/v0.0.10.md), and [the notes before it](docs/releasing.md#upgrade-notes). Or run the [multi-platform image](docs/releasing.md#container-images) with Git and the example world included:

    docker run --rm -p 127.0.0.1:8080:8080 ghcr.io/jay-aye-see-kay/github-twin:edge

Use a release tag or digest in tests. Keep the unauthenticated control plane on a trusted network. To load your own readable JSONL file:

    docker run --rm -p 127.0.0.1:8080:8080 -v "$PWD/seed.jsonl:/seed.jsonl:ro" ghcr.io/jay-aye-see-kay/github-twin:edge -seed-file /seed.jsonl -clock wall

Or from source:

    go run ./cmd/github-twin -seed-file internal/world/base.jsonl

It serves GraphQL (`/graphql`) and REST (everything else) on one host like `api.github.com`, and the `/_twin` control plane, on `127.0.0.1:8080`. The twin models organisations, issues, Git data, pull requests, checks, GitHub Actions, branch protection with rulesets and the merge queue, webhooks and packages, with [different levels of coverage](docs/milestones-scope.md). Unsupported operations and fields say so explicitly. [Archives and raw files](docs/domain-git.md#contents) download locally by default. Use only fixture credentials. For a private download, send the fixture token on the download request too.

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

### With a runner: a release by a tag

The twin plays GitHub's half of Actions. [`github-runner`](docs/actions-runner.md#the-runner) plays the other: started once beside a twin on a wall clock, it takes each queued job, really runs its steps on this machine with the job's own `GITHUB_TOKEN`, and reports them. [`examples/release`](examples/release/release.yml) is a workflow to try it with: a pushed tag is checked out, built, and released with what was built and with generated notes, by `gh release create --generate-notes`. In one terminal the twin, and in a second the runner:

    go run ./cmd/github-twin -clock wall -blob-dir /tmp/github-twin-blobs -seed-file internal/world/base.jsonl
    go run ./cmd/github-runner -twin http://localhost:8080 -labels ubuntu-latest

In a third, alice gives her repository the workflow and pushes a tag. Nothing else is done by hand:

    EXAMPLE=$PWD/examples/release && DIR=$(mktemp -d)
    git clone -q http://x-access-token:fake-token-alice@localhost:8080/acme/ops.git "$DIR" && cd "$DIR"
    mkdir -p .github/workflows && cp "$EXAMPLE/release.yml" .github/workflows/ && cp "$EXAMPLE/hello.sh" .
    git add -A && git -c user.name=Alice -c user.email=alice@example.com commit -q -m 'Release by a tag'
    git tag v1.2.0 && git push -q origin main v1.2.0
    SEQ=$(curl -s localhost:8080/_twin/webhooks/wait -d '{"until":{"type":"release_published","after":0},"timeout":60}' | jq .event.seq)
    curl -s localhost:8080/_twin/webhooks/wait -d '{"until":{"type":"check_run_updated","after":'$SEQ'},"timeout":60}' | jq -c .event.payload.conclusion
    curl -s -H 'Authorization: Bearer fake-token-alice' localhost:8080/repos/acme/ops/releases/tags/v1.2.0 | jq '{tag_name, author: .author.login, assets: [.assets[].name], body}'
    curl -s -H 'Authorization: Bearer fake-token-alice' localhost:8080/repos/acme/ops/actions/runs | jq -c '.workflow_runs[] | {name, event, head_branch, conclusion}'

The release is `github-actions[bot]`'s, with the two files of the build and [the notes GitHub would write](docs/domain-releases.md#generated-notes), which name the pull request that `acme/ops` has merged, and the run has succeeded. [What the runner runs, and what it refuses by name](docs/actions-runner.md), is short of GitHub's own: actions are run from the twin's repositories, and `actions/checkout` and the two for artifacts have stand-ins.

**A world of your own**, for this twin and the other two, is a file of events, or what you did over the API and saved: [how to make one](docs/your-own-world.md).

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

Say that every job runs for a second and passes, ask for a build, and read what became of it two seconds later:

    curl -s localhost:8081/_twin/runners -d '{"run_for":1,"outcome":{"exit_status":0,"log":"--- Docs\nok\n"}}'
    curl -s -H 'Authorization: Bearer fake-token-alice' localhost:8081/v2/organizations/acme/pipelines/docs/builds \
      -d '{"commit":"HEAD","branch":"main","message":"Try the twin"}'
    sleep 2
    curl -s -H 'Authorization: Bearer fake-token-alice' localhost:8081/v2/organizations/acme/pipelines/docs/builds/3

Such [a rule](docs/buildkite.md#rules-that-run-jobs) can also fail the first try, upload the rest of a pipeline or leave artifacts, and without one a job waits, or [a test says what became of it](docs/buildkite.md#running-it).

**It runs on the real time**, unlike the other two, as a user has Buildkite's 50 requests a minute, and a client that is told to wait has to see the minute end. So the example world is long over, and the builds it leaves open are past their time: failed, or being cancelled. For a test that has to replay, or to see each build as it was left, start it with `-clock step`: then no read moves the clock, and a consumer that polls needs [the clock moved, or a higher limit](docs/buildkite.md#rate-limits). [The Buildkite twin](docs/buildkite.md#running-it) has its flags, events and rules.

### With a backend, a report and `bk`

[`examples/buildkite`](examples/buildkite/main.go) is two programs to copy, written with Buildkite's own Go client: one starts a build and waits for it [by webhook](docs/buildkite.md#webhooks), and one reads a month of builds for its flaky tests, slow steps and waits. Stop the twin above, and from the root of this repository start another, without the rule:

    go run ./cmd/buildkite-twin -seed-file internal/buildkite/world/base.jsonl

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

## Running the npm twin

`npm-twin` is a third twin, of npm's own registry (`registry.npmjs.org`) and its downloads API (`api.npmjs.org`), for whoever publishes to npm and asks it about packages: a CI job, a bot, a dashboard. It is not a proxy or a cache: **nothing is fetched from npm, and a package that nobody published to the twin is a 404**. GitHub's npm registry is [in the GitHub twin](docs/packages.md#the-npm-registry).

- **It serves** publishing, public and restricted packages, dist-tags, deprecation, tarballs, who has access to what, `whoami`, and all of the download counts, by day and by version.
- **It refuses by name**, with a 501 that says which endpoint: provenance and signatures, one-time codes and signing in, search, unpublishing, staging and trusted publishing, `npm audit`, and changing owners, teams, organisations and tokens over the API. [What each command of npm's comes to](cmd/npm-twin/testdata/npm.txt) is a list that a test holds.

It is written from npm's documentation, its client's source and [78 anonymous reads of the public registry](docs/public-npm.md), or [believed where those say nothing](docs/npm.md): **no publish has been compared with the real npm yet**.

It has binaries on the same [releases page](https://github.com/jay-aye-see-kay/digital-twins/releases), from v0.0.9 on, and an image with [an example world](docs/npm.md#the-example-world), an organisation with a year of releases and downloads:

    docker run --rm -p 127.0.0.1:8084:8084 -p 127.0.0.1:8085:8085 ghcr.io/jay-aye-see-kay/npm-twin:edge

Or from source:

    go run ./cmd/npm-twin -seed-file internal/npm/world/base.jsonl

The registry and the `/_twin` control plane are on `127.0.0.1:8084`, and the downloads API on `127.0.0.1:8085`. Try:

    curl -s localhost:8084/@acme/web/latest
    curl -s localhost:8084/-/package/@acme%2fweb/dist-tags
    curl -s localhost:8085/downloads/range/last-week/@acme/web
    curl -s localhost:8085/versions/@acme%2fweb/last-week

npm finds a registry and its token in an `.npmrc`. In a directory of its own, publish a package, tag it and look at it:

    cd "$(mktemp -d)"
    printf '%s\n' registry=http://localhost:8084/ //localhost:8084/:_authToken=fake-token-ci fetch-retries=0 > .npmrc
    echo '{"name":"@acme/hello","version":"1.0.0"}' > package.json
    npm publish --access=public
    npm dist-tag add @acme/hello@1.0.0 stable
    npm view @acme/hello

**Your own packages and jobs**: a `publishConfig.registry` in a `package.json` beats the `registry` of an `.npmrc`, so a trial can go to the real npm. [Pointing npm at the twin](docs/npm.md#pointing-npm-at-it) has what keeps it here, `actions/setup-node`'s `registry-url`, and what a job or a dashboard trips on.

The time is the twin's: it stands at the first morning of 2026, a second later with each write. A day's downloads are there once it is over, so fetch a tarball, move the clock, and it is counted:

    curl -s -o hello.tgz localhost:8084/@acme/hello/-/hello-1.0.0.tgz
    curl -s localhost:8084/_twin/clock -d '{"advance":"24h"}'
    curl -s localhost:8085/downloads/point/last-day/@acme/hello

### With a CI job and a dashboard

[`examples/npm`](examples/npm/main.go) is programs to copy: a job that releases a version with npm's own client, and a dashboard's backend that watches packages and reads their downloads over plain HTTP. Stop the twin above, and from the root of this repository start another:

    go run ./cmd/npm-twin -seed-file internal/npm/world/base.jsonl

The job publishes under `next`, waits until the version is there, has `latest` move to it, and deprecates what is too old. Run it twice: the second time there is nothing to do.

    export NODE_AUTH_TOKEN=fake-token-ci
    go run ./examples/npm release -registry http://localhost:8084 -latest -deprecate '<2.2.0' -because 'Use 2.2.0 or later' examples/npm/package
    go run ./examples/npm release -registry http://localhost:8084 -latest -deprecate '<2.2.0' -because 'Use 2.2.0 or later' examples/npm/package

The report has a year by month and last week by version, and how much of that is of versions nobody should use. `watch`, with the same flags, says what is new until you stop it:

    go run ./examples/npm report -registry http://localhost:8084 -downloads http://localhost:8085 @acme/web @acme/charts acme-charts @acme/billing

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
| `cmd/github-runner/`, `internal/jobrunner/` | A runner beside GitHub's twin, which really runs the steps of its jobs |
| `cmd/buildkite-twin/`, `internal/buildkite/` | The Buildkite twin on the same engine: its binary, and its domains, API and example world |
| `cmd/npm-twin/`, `internal/npm/` | The npm twin on the same engine: its binary, and its domains, two APIs and example world |
| `internal/server/` | HTTP routing, the lock around API requests, `/_twin` |
| `internal/engine/` | What any twin stands on: log, clock, projection and the one mutex, and the `/_twin` every twin has |
| `internal/twin/` | The GitHub twin on the engine: its domains, webhooks, events feed and budgets |
| `internal/github/` | The generated GraphQL and REST APIs, git serving, and authentication |
| `internal/eventlog/`, `internal/projection/` | The event log and the SQLite projection, one package per domain (organisations, pull requests, packages, webhooks) |
| `internal/gitmodel/` | The git the pull request domain needs: commits with real SHAs, merge bases, diffs, merges |
| `internal/gitrepo/` | Writes a repository's commits and refs into a real bare repository for git to serve |
| `internal/story/`, `internal/world/` | The story builder, and the base world it tells |
| `examples/` | Consumers to copy: a GitHub App that reviews, a workflow that releases by a tag, a backend and a report for Buildkite, a CI job and a dashboard for npm |
| `docs/` | Design notes; `initial-brief.md` |
| `tasks/` | Task cards; see [tasks/README.md](tasks/README.md) |

## Developing

The tools come from a Nix flake: `nix develop` (or direnv, `.envrc`), then [mise](https://mise.jdx.dev) runs the tasks ([tools and shipping](docs/tools-and-shipping.md)).

    mise run check    # report-only
    mise run verify   # may auto-fix
