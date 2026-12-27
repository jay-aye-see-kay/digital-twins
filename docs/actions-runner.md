# Who runs a job's steps

> A decision, made for the owner on 2026-12-28 and his to overturn: what "a tag push deploys a release, with no mocking and no manual step" needs, the three ways a job's steps could really run against the twin, and why the one that is built is a small runner of our own, a program beside the twin.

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

**(b), as an example program, [`examples/runner`](../examples/runner/main.go).** It meets the sentence: with the twin and it running, a tag pushed with git becomes a release, with no step by hand and nothing canned. And it keeps the principle: the twin's binary still plays GitHub alone, and the runner is "a separate program", as decision 5 foresaw.

- **Why not in the twin's binary**: running arbitrary programs can't be deterministic or replayed, which is why decision 1 rejected it. A run that a runner of ours executed is in the log as any reported run is, so a saved log replays without the runner.
- **Why an example, and not a product**: it is honest about a short list, and a consumer that needs GitHub's runner exactly needs (a). Whether to ship it beside `github-twin` in a release is [the owner's](#for-the-owner).
- **Starting it is not a manual step** of the flow: it is started once, as a self-hosted runner is registered once.

### `uses:`

GitHub's runner fetches an action from the server it serves: `owner/repo@ref` as a tarball of that repository, `./path` from the workspace (P, [metadata syntax](#sources)). Ours does the same from the twin, so an action is real code, or isn't there:

| A step that uses | Runs |
| --- | --- |
| `./path`, or `owner/repo[/path]@ref` of a repository that the twin has | Its `action.yml`: `composite`, whose `run:` steps are run as a job's are. **Not yet**: `node20` and `node24` with `node` on the machine, by name |
| `actions/checkout`, where the twin has no such repository | The runner's own checkout (twin): the commit fetched with real git and the job's token, by the inputs `ref`, `repository`, `path`, `fetch-depth`, `fetch-tags`, `persist-credentials` and `token`. Any other input is refused by name |
| `docker://…`, an action that `runs.using: docker`, anything else that the twin doesn't have | Refused by name: the step fails, and its log says which action, and how to give the twin a copy |

The one stand-in, for `actions/checkout`, is there because nearly every workflow begins with it and it does one documented thing. It is the runner's, and never the twin's. A world that has a mirror of the real `actions/checkout` runs that in its place.

So `softprops/action-gh-release` and its like are refused by name until node actions are built, and a world has a mirror of them. A release workflow that works today uses `gh release create`, or the REST calls.

### What the twin hands a runner

GitHub hands a runner its job with the contexts worked out: `github`, `needs`, `matrix`, `strategy`, `inputs`. The twin works them out to plan a run, and keeps none. A runner that worked them out again would be a second implementation of GitHub's rules, outside the twin. So the twin gives them, in its own way, as it gives [the token](actions.md#job-tokens): [`GET /_twin/actions/job`](actions.md#handing-a-job-to-a-runner).

## For the owner

1. **The choice of (b)**, above. Overturning it for (a) keeps everything of the twin's that this builds.
2. **The stand-in for `actions/checkout`.** The strict alternative is to refuse it by name, and to have every workflow of a twin's world begin with `git clone`, or the world carry a mirror of the action.
3. **Shipping**: an example to `go run`, or a second binary in a release, `github-twin-runner`.
4. **The real runner** (a), as a milestone: it needs captures of a protocol that the lab has no tool for yet.

## Sources

- **P**, read 2026-12-28, under `docs.github.com/en/actions`: `reference/workflows-and-actions/workflow-syntax` (`jobs.<job_id>.steps`, the shells), `…/variables` (the default variables), `…/workflow-commands` (the environment files), `…/metadata-syntax` (`runs`), `…/contexts`, `concepts/security/github_token`.
- **S**: `github.com/actions/runner` at `55f52e57985ab40b2bce0e5747564787525abaae`: `src/Runner.Listener/Configuration/ConfigurationManager.cs`, `src/Sdk/WebApi/WebApi/ResultsHttpClient.cs`, `src/Sdk/WebApi/WebApi/BrokerHttpClient.cs`, `src/Sdk/RSWebApi/RunServiceHttpClient.cs`, `src/Sdk/DTPipelines/Pipelines/AgentJobRequestMessage.cs`, `src/Sdk/DTWebApi/WebApi/ActionDownloadInfo.cs`. Read for which surfaces there are, and for nothing that is built.
- `nektos/act`: its README, from memory: nothing built rests on it.
