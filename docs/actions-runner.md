# Who runs a job's steps

> A decision, made for the owner on 2026-12-28 and his to overturn: what "a tag push deploys a release, with no mocking and no manual step" needs, the three ways a job's steps could really run against the twin, and why the one that is built is a small runner of our own, a program beside the twin; then that runner, `github-runner`: what it runs, what it asks of the twin, and what it refuses by name.

The requirement, in the owner's words: "We should be able to set up a repo so it deploys to a release using gha as realistic as possible, no mocking or manual steps."

[The twin plays GitHub's half of Actions, never the runner's](actions.md#decisions-to-make) (decision 1), and has "no runner protocol and bundles no runner" (decision 5). Until now a job ended by [a rule](runners.md) or by a harness's report, and nothing executed a step. This note answers the third of [what most needed an answer](actions.md#what-most-needs-an-answer): a separate program that executes workflows against the twin is wanted.

Labels are [those of Actions](labels.md): **P** a page of GitHub's documentation, **S** the source of `actions/runner` at `55f52e57`, [read on the day the sources give](#sources).

## What the sentence needs

```mermaid
sequenceDiagram
    participant D as Developer
    participant T as Twin
    participant R as Runner
    D->>T: git push origin v1.2.0
    T->>T: the run of release.yml, its job queued
    R->>T: takes the job, and is given its token and contexts
    R->>T: git fetch, with the token
    R->>R: the steps: a build
    R->>T: POST …/releases, and the assets, with the token
    R->>T: steps, logs and the outcome
    T->>T: the run is over: success
    T-->>D: release, push, workflow_run and workflow_job webhooks
```

| What | Whose half | State |
| --- | --- | --- |
| A tag pushed with git starts the runs of the files `on: push: tags:` | GitHub's | [Built](actions.md#what-a-workflow-file-starts) |
| `github.ref`, `ref_name`, `ref_type` of a tag | GitHub's | [Built](actions.md#what-the-twin-knows-of-a-run) |
| The job's token, by its `permissions` | GitHub's | [Built](actions.md#job-tokens) |
| Handing a runner its job: the contexts and the token | GitHub's, by a protocol of its own | [Built](actions.md#handing-a-job-to-a-runner), in the twin's own way |
| Releases and their assets, over the API, with `contents: write` | GitHub's | Another card's, being built beside this |
| Taking the job, checking out, running each step, reporting | The runner's | **Nothing did it** |
| The run's end, its checks, the webhooks | GitHub's | Built |

So the gap is one program, the runner, and what GitHub hands it.

## The three ways

### (a) GitHub's own runner, `actions/runner`

The real program would register with the twin and take jobs from it. It is the only way that runs every action unchanged, so it is the most faithful in what a job _does_.

What the twin would have to serve, by the runner's source (S; none of it is in GitHub's specs but the first row):

| Surface | What | Documented |
| --- | --- | --- |
| Registration tokens, lists of runners (`…/actions/runners/…`) | REST | D |
| `POST /actions/runner-registration` | Exchanges the token for the address and a credential of the service below | No (S, `ConfigurationManager.cs`) |
| The pool and agents (`_apis/connectionData`, `_apis/distributedtask/…`), an OAuth exchange with a key the runner makes | Azure DevOps' "distributed task" API, as GitHub adapted it | No |
| The broker (`session`, `message`, a long poll) and the run service (`acquirejob`, `renewjob`, `completejob`) | How a job reaches a runner today | No (S, `BrokerHttpClient.cs`, `RunServiceHttpClient.cs`) |
| The job's message: steps, contexts, variables, the token, the actions to fetch | One large document | No (S, `AgentJobRequestMessage`) |
| Action downloads: which archive each `uses:` is | The run service, then tarballs of the API | The tarball is D; the rest no |
| The results service: steps, logs, summaries (`twirp/results.services.receiver.Receiver/…`), and artifacts and caches beside it | Twirp, to signed links of a blob store | No (S, `ResultsHttpClient.cs`) |

- **Faithful to**: everything a runner does, because it is the runner.
- **Not honest today**: every rule of that surface would be read from one client's source at one commit, with no page and no capture behind it, for a service that GitHub owes nobody notice of changing (the source has two ways for a job to reach a runner, the pool's long poll and the broker, side by side). By [the labels](labels.md) it would all be **believed** at best, and most of it is nowhere a consumer could tell us that we got it wrong, until the runner stops talking.
- **Not buildable today**: the runner is a .NET program that isn't in the dev shell, wants TLS, and fetches `actions/checkout` and every other action from the server it is registered with, so the twin's world would need those repositories too.
- **Worth doing later**, as a domain of its own with captures: a real runner registered with the lab and a proxy between them is how its surface could be recorded. [The backlog](../tasks/backlog/actions-real-runner.md) has it.

### (b) A runner of our own, beside the twin

A small program that takes queued jobs, runs their steps on the machine it is on, and reports. It uses GitHub's API with the job's token for what a job does, and the twin's control plane for what GitHub's own protocol would carry: finding the job, its token and contexts, and reporting.

- **Faithful to**: GitHub's half entirely, which is the twin, unchanged. The steps really run, against the twin: real `git` fetches the commit with the job's token, real `gh` or `curl` makes the release, and what the token may not do is refused as on GitHub. Of the runner's half, what the pages specify: the shell of a `run:` step, the `GITHUB_*` and `RUNNER_*` variables, the files of `GITHUB_OUTPUT`, `GITHUB_ENV`, `GITHUB_PATH`, `GITHUB_STATE` and `GITHUB_STEP_SUMMARY`, a step's `if`, `env`, `working-directory` and `continue-on-error`, the expressions and the contexts of a step (P).
- **It fakes**: nothing of GitHub's. Of a runner's: the machine. `ubuntu-latest` is whatever it runs on, with the tools that are there. That is what a self-hosted runner is, and it is asked for by name: the runner takes only the labels it is started with.
- **`uses:`** is the hard part, as actions are programs of others. [What it does with each](#uses) is below: an action is run for real where GitHub's own runner could fetch it from the twin, and is refused by name otherwise, but for `actions/checkout`.
- **Buildable today**, in Go, with nothing new in the twin's binary.

### (c) `nektos/act`

`act` reads workflow files from a directory and runs their jobs in Docker containers. It plays both halves itself: it decides which jobs run, in what order and with which contexts, from an event file that the user writes.

- **Faithful to**: a runner's machine better than (b), as its images resemble GitHub's, and many actions run unchanged, fetched from github.com.
- **It fakes**: GitHub's half, which is the half the twin exists to get right. Pointed at the twin (`--github-instance`, a token) its steps would call the twin's API, but its run is none of the twin's: the twin's own run of the same push would stay queued, and nothing would report it. A bridge that starts `act -j` for each queued job and reports its outcome would fix that, and would then have two planners that can disagree, and `act`'s known differences from GitHub in every step.
- **Not offline**: it needs Docker and pulls images and actions from the network.
- **A later choice for the machine** under (b), if somebody wants containers: the bridge is (b)'s job loop with `act` in place of its own steps.

## The decision

**(b), as a command of its own, [`github-runner`](#the-runner).** It meets the sentence: with the twin and it running, a tag pushed with git becomes a release, with no step by hand and nothing canned. And it keeps the principle: the twin's binary still plays GitHub alone, and the runner is "a separate program", as decision 5 foresaw.

- **Why not in the twin's binary**: running arbitrary programs can't be deterministic or replayed, which is why decision 1 rejected it. A run that a runner of ours executed is told as any reported run is.
- **Why a command, and not an example**: an example [uses a service's public surface alone](../.golangci.yml), to be copied out. A runner has to work out a step's expressions as GitHub does, and the twin has that already: a copy of it in an example would be a second set of GitHub's rules. So it is `cmd/github-runner`, on [`internal/jobrunner`](../internal/jobrunner/runner.go), which imports the expressions and nothing else of the twin's, and speaks to it over HTTP alone.
- **Whether it ships** beside `github-twin` in a release is [the owner's](#for-the-owner). It is honest about a short list, and a consumer that needs GitHub's runner exactly needs (a).
- **Starting it is not a manual step** of the flow: it is started once, as a self-hosted runner is registered once.

### `uses:`

GitHub's runner fetches an action from the server it serves: `owner/repo@ref` as an archive of that repository, `./path` from the workspace (P, [metadata syntax](#sources)). Ours does the same from the twin, so an action is real code, or isn't there ([`actions.go`](../internal/jobrunner/actions.go)):

| A step that uses | Runs |
| --- | --- |
| `./path`, of the workspace | Its `action.yml`, as below. It needs a checkout before it (P) |
| `owner/repo[/path]@ref`, of a repository that the twin has | The same, of the repository's tarball over the API (`GET /repos/{owner}/{repo}/tarball/{ref}`), once a job. What is public is fetched with no credential, as GitHub's runner has one of its own whatever the job's token may do; else with the job's token, which reaches its own repository |
| `runs.using: composite` | Its steps, in the step that uses it, with `inputs`, a `steps` context and status functions of their own, `github.action_path` and `GITHUB_ACTION_PATH`, the env of the step that uses it, and its `outputs` worked out at the end. A script without a `shell` is refused, as the page says it must have one. Ten deep at most (twin) |
| `runs.using: node20`, `node24` | `main` with the machine's `node`, whatever its version, and `post` as the job ends, the last first, as a step `Post …`, by `post-if` or always. Inputs are `INPUT_` and the name in capitals, a default too; `GITHUB_STATE` of `main` is `STATE_…` for `post` |
| `actions/checkout`, where the twin has no such repository | The runner's own checkout (twin): the commit fetched with real git and the job's token, by the inputs `ref`, `repository`, `path`, `fetch-depth`, `fetch-tags`, `persist-credentials` and `token`. Any other input is refused by name |
| `actions/upload-artifact`, `actions/download-artifact`, where the twin has no such repository | The runner's own (twin): [artifacts between jobs](#artifacts-between-jobs) |
| `docker://…`, an action that `runs.using: docker`, one with `pre`, anything that the twin doesn't have | Refused by name: the step fails, and its log says which action, and to push a copy of it to the twin |

- **An input that the action doesn't declare** is given all the same, with the warning of GitHub's runner (remembered), and one that is `required` and missing isn't refused: "Actions using `required: true` will not automatically return an error if the input is not specified" (P).
- **The stand-in for `actions/checkout`** is there because nearly every workflow begins with it and it does one documented thing. It is the runner's, and never the twin's, and its log says that it ran in the action's place. A world that has a mirror of the real `actions/checkout` runs that. [The two for artifacts](#artifacts-between-jobs) are there for another reason: the real ones can't run here at all.
- **A world's actions are its repositories.** `softprops/action-gh-release` and its like run once the twin has a copy: `git clone --mirror` of the real one, pushed to a public repository of that name. Until then they are refused by name, and a release workflow uses `gh release create`, or the REST calls. A JavaScript action reaches the twin if it honours the proxy variables, as GitHub's own toolkit does.

### What the twin hands a runner

GitHub hands a runner its job with the contexts worked out: `github`, `needs`, `matrix`, `strategy`, `inputs`. The twin works them out to plan a run, and keeps none. A runner that worked them out again would be a second implementation of GitHub's rules, outside the twin. So the twin gives them, in its own way, as it gives [the token](actions.md#job-tokens): [`GET /__control/runner/job`](actions.md#handing-a-job-to-a-runner).

## The runner

`github-runner` ([`cmd/github-runner`](../cmd/github-runner/main.go)) is started once, beside a twin whose clock runs, and from then on every job that asks for its labels runs by itself:

```sh
github-twin --clock-run --example-world
github-runner --twin http://127.0.0.1:8080 --labels ubuntu-latest
```

| Flag |  |
| --- | --- |
| `--twin` | The twin's address: its API, its git and its control plane |
| `--labels` | Those it has. It takes a job whose `runs-on` are all among them, without their case (P, of a self-hosted runner). By default `self-hosted` and the machine's system and architecture, so that standing for `ubuntu-latest` is asked for by name |
| `--name` | Its name in a job, `twin-runner` |
| `--work` | Where it works: a folder for each job, with the workspace, `RUNNER_TEMP` and the tools' cache |
| `--https-proxy` | Where a step's HTTPS goes: by default a port that nothing listens on, so that no step reaches GitHub itself by accident. Empty leaves it |
| `--once` | Run what waits, and what comes of it, and end: for a twin whose clock a harness moves |

Everything it does is as [a harness that plays a runner](actions.md#where-other-things-meet-it) would: reports by `github-actions[bot]`. A [rule](runners.md) that matches a job takes it first, and [the clock](actions.md#what-the-clock-does) ends a job that takes too long, here too.

### A worked example

[`examples/release`](../examples/release/release.yml) is a workflow that releases by a tag: a checkout, a build, and `gh release create` with the two files that were built, by the job's own token with `contents: write`. The [README](../README.md#with-a-runner-a-release-by-a-tag) has the commands to try it, which a test runs as they are written (`TestREADMERelease`), and `TestTagPushReleases` is the same as a developer has it, step by step: the real `github-twin` on a clock that runs, `github-runner` a process of its own, real `git` and `gh`, and an App that hears of the push, the run, its job and the release. Nobody tells the twin of a run, a job, a step or a release.

- **The notes are generated** (`--generate-notes`): gh sends `generate_release_notes` with the draft it makes, and the twin writes [what GitHub would](domain-releases.md#generated-notes), here a first release's: the pull requests that the repository has merged, who wrote them, and the link to its commits. The title is given.
- **With the REST calls** in place of gh, a token that may not, and what a release then starts, is `TestReleasesAndWorkflows`: [`on: release`](actions.md#releases).

### What it asks of the twin

```mermaid
sequenceDiagram
    participant R as github-runner
    participant T as Twin
    R->>T: GET /__control/status: whether anything was written
    R->>T: GET /__control/runners: the jobs that wait
    R->>T: GET /__control/runner/job: the file and the contexts
    R->>T: POST /__control/runner/job: the job starts, on this runner
    R->>T: POST /__control/runner/token
    R->>T: git and GitHub's API, as the steps say, with the token
    R->>T: POST /__control/runner/job: the steps, their logs, the outputs, the conclusion
```

All of it is the twin's own (twin), in place of GitHub's protocol for its runners, and each piece is [described with Actions](actions.md#where-other-things-meet-it). A report has `repo` and `run`, with a `status`, a `conclusion`, `steps`, `outputs`, a `log`, a `runner` and an `environment_url`, as far as the runner knows them. **`/__control/runner/` changes with the runner, and is no promise to anybody else.** It looks for work five times a second. One job runs at a time.

### What a job has

By the pages (P), but where marked.

| Of a job | The runner |
| --- | --- |
| **Its steps**, between `Set up job` and `Complete job` | In order. A step without a `name` is called `Run ` and its script's first line, or its action (remembered, of GitHub's logs) |
| **`if`** | [GitHub's expressions](actions.md#expressions), with `success()` unless it has a status function. `success()` and `failure()` are of the steps before, `job.status` too |
| **`continue-on-error`** | A step that fails has `outcome` `failure` and `conclusion` `success`, and the job goes on |
| **`run`** | The script in a file, by `bash -e {0}` unless `shell` says: `bash` (`--noprofile --norc -eo pipefail`), `sh`, `python`, or a command with `{0}`. `pwsh`, `powershell` and `cmd` are refused by name |
| **`working-directory`, `defaults.run`** | The step's, the job's, then the workflow's; from the workspace |
| **`env`** | The workflow's, the job's, what `GITHUB_ENV` got, the step's, each with its expressions |
| **`timeout-minutes`** of a step | It is stopped, and failed, by the machine's own time |
| **The contexts** in a step's expressions | Those [the twin hands](actions.md#handing-a-job-to-a-runner), `vars` and `secrets` among them, `github.token`, `env`, `steps` (`outcome`, `conclusion`, `outputs`), `job.status`, `runner` (`name`, `os`, `arch`, `temp`, `tool_cache`, `environment`: `self-hosted`), and `secrets.GITHUB_TOKEN`. A variable or a secret that isn't set is an empty text (P) |
| **The default variables** | `CI`, `GITHUB_ACTIONS`, `GITHUB_ACTION` (`__run`, `__run_2` for scripts without an `id`), each `GITHUB_…` of a property of `github` that is known, `GITHUB_WORKSPACE`, `GITHUB_EVENT_PATH`, and `RUNNER_NAME`, `_OS`, `_ARCH`, `_TEMP`, `_TOOL_CACHE` and `_ENVIRONMENT` |
| **The environment files** | `GITHUB_OUTPUT`, `GITHUB_ENV` and `GITHUB_PATH`, with `name=value` and `name<<delimiter`. `GITHUB_STATE` and `GITHUB_STEP_SUMMARY` are there to be written, and nothing reads them |
| **`jobs.<id>.outputs`** | Worked out as the job ends well, and reported, for [the jobs that need it](actions.md#outputs-of-a-job) |
| **The log** | Each step's own: the script and its `shell` and `env` in a group, what it wrote, and `##[error]Process completed with exit code N.` (remembered). `::group::`, `::endgroup::`, `::error::`, `::warning::` and `::notice::` become `##[…]`, and a `::debug::` is left out, as without `ACTIONS_STEP_DEBUG`. The token is `***`, and so are the job's secrets and what a step names with `::add-mask::`, from then on |

- **`GITHUB_TOKEN` isn't in a step's environment** unless the workflow puts it there, as on GitHub: `env: GH_TOKEN: ${{ github.token }}`.
- **A step knows the twin as `github.localhost`** (twin), where GitHub is `github.com`: `GITHUB_SERVER_URL` and `github.server_url` are `http://github.localhost`, `GITHUB_API_URL` is `http://api.github.localhost`, and the checkout's remote is `http://github.localhost/acme/api`. A step's `HTTP_PROXY` and `http_proxy` are the twin, which answers for both names, and `NO_PROXY` is empty. So `curl "$GITHUB_API_URL/repos/$GITHUB_REPOSITORY/releases"`, git and gh reach the twin as they reach GitHub, by a name. A tool that ignores the proxy variables finds nothing at that name, and fails.
- **`gh` needs nothing more** than `GH_HOST=github.localhost`, which the runner sets for every step with a `GH_CONFIG_DIR` of the job's (twin, by what [points gh at the twin](server.md#pointing-gh-at-the-twin)): it takes that host as plain HTTP, and knows the repository by the checkout's remote. On GitHub a step has no `GH_HOST`, and gh goes to github.com.
- **git's and gh's own files are the job's** (twin): `GIT_CONFIG_GLOBAL` is a file of the job's, and the machine's own `GITHUB_TOKEN`, `GH_TOKEN`, their enterprise ones, `GH_HOST` and `GH_REPO` are taken out of what a step inherits.

### Artifacts between jobs

A job builds, and the job that needs it releases what was built: the first uploads an artifact, and the second downloads it. GitHub's two actions speak to a service of its own that [no page describes](actions.md#artifacts), so a mirror of them couldn't run against the twin. The runner has its own for each ([`artifacts.go`](../internal/jobrunner/artifacts.go)), by the actions' own inputs (their `action.yml` and README, [read](#sources)); what they leave is [an artifact as any](actions.md#artifacts), listed and downloaded over GitHub's API.

| `actions/upload-artifact` | The runner's own |
| --- | --- |
| `path` | Each line a file, a folder with all in it, or a pattern with `*`, `?`, `[…]` and `**`. A line that excludes, with `!`, is refused by name |
| What the archive has | The files by their place under "the least common ancestor of all the search paths", a pattern's being what is before its first wildcard. Neither their permissions nor their times, as the action's hasn't |
| Hidden files | Left out, "any file beginning with `.` or files within folders beginning with `.`", unless `include-hidden-files` |
| `name` | `artifact` unless it says. One that the run's attempt has is refused [by the twin](actions.md#artifacts), and fails the step |
| `if-no-files-found` | `warn`, with the action's warning, `error` or `ignore` |
| `retention-days` | Given to the twin. `compression-level` is taken, and changes nothing that is read |
| `overwrite: true`, `archive: false` | Refused by name |
| Outputs | `artifact-id`, `artifact-digest` and `artifact-url` |

| `actions/download-artifact` | The runner's own |
| --- | --- |
| `name` | That artifact of the run, the newest of the name, into `path`, which is the workspace unless it says. None of the name fails the step |
| No `name` | All of the run's, or those whose name `pattern` matches, each into a folder of its name, or all into `path` with `merge-multiple` |
| The archive | Checked against its digest, and unpacked |
| `repository` and `run-id` of another, `artifact-ids`, `skip-decompress`, a `digest-mismatch` but `error`, a `path` in `~` | Refused by name |
| Output | `download-path` |

**The twin tells a job's runner what its run's jobs left** (twin), as GitHub does in its own protocol: `GET /__control/runner/artifacts?job=<ID>`, each with a link to its archive that needs no credential, [good for a minute](actions.md#artifacts). So a job needs no `actions: read` for it, as on GitHub. An upload is [the twin's own way](actions.md#artifacts) too, of 32 MB at most.

### A job that is stopped

A run is cancelled, or a job of its matrix fails, while the runner has a job ([`halt.go`](../internal/jobrunner/halt.go)). The runner hears of it from the twin without polling, and does what the page on cancelling says of a runner (P):

|  |  |
| --- | --- |
| The step that runs | Its `if` is asked again, as of a cancelled job. If it holds, as `always()` does, the step goes on. Else its process gets `SIGINT`, `SIGTERM` 7.5 seconds later, and is killed 2.5 seconds after that; the step is `cancelled`, with `##[error]The operation was canceled.` in its log (remembered) |
| The steps after it | Those whose `if` holds, `always()` or `cancelled()`, run. The others are skipped. `job.status` is `cancelled` |
| The job | `cancelled`, with no outputs |
| After 5 minutes, or a forced cancel | [The twin ends the job](actions.md#cancelling). The runner stops what runs, and its report isn't taken |

**The twin is asked as each step starts** whether the job was asked to stop, beside what the runner hears meanwhile: so a step never starts as if nothing had happened, though the word of it was still on its way.

**The steps are told as each starts** (twin): those before it with their logs, and it `in_progress`, so a job that runs reads with its steps, and each has a time of its own on a clock that steps.

### What it doesn't do

Each is refused by name: the step fails, and `##[error]not implemented by this runner: …` in its log says what.

| What | Why |
| --- | --- |
| An action whose repository the twin hasn't got, but `actions/checkout`; one that runs by an image, or has `pre`; `docker://…` | [Above](#uses) |
| An input of `actions/checkout` beyond `repository`, `ref`, `token`, `path`, `fetch-depth`, `fetch-tags`, `persist-credentials`, `clean`, `show-progress`, `set-safe-directory`: `submodules`, `lfs`, `sparse-checkout`, `filter`, `ssh-key` | Its stand-in does the one thing |
| A checkout of a pull request's run | `github.sha` is its test merge, which [the twin doesn't know](actions.md#what-the-twin-knows-of-a-run) |
| An expression that reads what isn't known: a secret that [nobody can read](actions-config.md#what-a-job-has), `github.event.compare` | The twin kept no value for it, and its payloads [lack some members](actions.md#other-events) |
| `hashFiles()` | Not built |
| A job with `container` or `services`; a step with `background`, `wait`, `wait-all`, `cancel` or `parallel` | It runs steps on its own machine, one after the other |
| `pwsh`, `powershell`, `cmd` | Not built |

**What can't be refused**, and so differs silently from GitHub:

- **The machine.** `ubuntu-latest` is whatever it runs on, with the tools that are there, as a self-hosted runner's is.
- **A variable that isn't known is unset**, and a member of the event's file that the twin doesn't know is missing: a script reads nothing where GitHub has a value. `GITHUB_REF_PROTECTED` of a tag and `GITHUB_RETENTION_DAYS` are such.
- **The other workflow commands**, `::stop-commands::`, the old `::set-output` and an annotation's file and line, are written to the log as they are.
- **The node** is the machine's, and not the version that the action names.

## For the owner

1. **The choice of (b)**, above. Overturning it for (a) keeps everything of the twin's that this builds.
2. **The stand-in for `actions/checkout`.** The strict alternative is to refuse it by name, and to have every workflow of a twin's world begin with `git clone`, or the world carry a mirror of the action.
3. **Shipping**: a command to `go run` from this repository, as now, or a second binary in a release.
4. **The real runner** (a), as a milestone: it needs captures of a protocol that the lab has no tool for yet.

## Sources

- **P**, read 2026-12-28, under `docs.github.com/en/actions`: `reference/workflows-and-actions/workflow-syntax` (`jobs.<job_id>.steps`, the shells), `…/variables` (the default variables), `…/workflow-commands` (the environment files), `…/metadata-syntax` (`runs`), `…/contexts`, `concepts/security/github_token`.
- **S**: `github.com/actions/runner` at `55f52e57985ab40b2bce0e5747564787525abaae`: `src/Runner.Listener/Configuration/ConfigurationManager.cs`, `src/Sdk/WebApi/WebApi/ResultsHttpClient.cs`, `src/Sdk/WebApi/WebApi/BrokerHttpClient.cs`, `src/Sdk/RSWebApi/RunServiceHttpClient.cs`, `src/Sdk/DTPipelines/Pipelines/AgentJobRequestMessage.cs`, `src/Sdk/DTWebApi/WebApi/ActionDownloadInfo.cs`. Read for which surfaces there are, and for nothing that is built.
- `nektos/act`: its README, from memory: nothing built rests on it.
- `actions/upload-artifact` at `cf430e03` and `actions/download-artifact` at `9000827c`: `action.yml` and `README.md` of each, for the inputs, what an archive has and where a download goes.
- `actions/checkout` at `f548e57e`: `action.yml` for its inputs and their defaults, `src/git-auth-helper.ts` for how it gives git the token (`http.<origin>/.extraheader`), `src/ref-helper.ts` for what it fetches.
