# CI in both twins: a plan

> Accepted by the owner on 2026-12-26, nothing built yet: doing [GitHub Actions](actions.md) and a [Buildkite twin](buildkite.md) together. What the two really share, the link between the twins, every decision for the owner in one list, an order of work, what needs his hands, and what the documentation didn't settle.

The owner accepted every recommendation in [the list](#decisions) on 2026-12-26: both twins side by side, runs started by a pushed workflow as on GitHub, and everything built as believed from documentation and from what public repositories show. The first uses are backends beside Buildkite and GitHub: build logs for analytics, GitHub Apps that react to events and CI, review bots. So webhooks, logs and job tokens come before breadth, and long or heavy real pipelines aren't a goal.

Neither design has a capture behind it. This page adds nothing to either model: it says where they meet.

## The overlap

| Both have | Verdict | Why |
| --- | --- | --- |
| A run or a build made of jobs with dependencies | **Looks alike; separate** | Below |
| Jobs queued, skipped, cancelled and timed out by the twin | **Shared already** | The log's [follow-ups](event-log.md#an-event-the-twin-makes) and [deadlines](event-log.md#a-deadline). Neither twin needs a change to them |
| Somebody outside reporting starts, steps and outcomes | **The events separate; the rule that plays a runner shared** | Seam 3 |
| Logs and artifacts | **Shared already** | The [blob store](packages.md#the-blob-store), and the expiring links the [registries](packages.md#where-blobs-come-from) have: both services give a link good for a minute. Routes and words are each twin's |
| A YAML file with conditions, matrices and concurrency | **Looks alike; separate** | Below |
| Webhooks out | **One piece** | Seam 2 |
| Commit statuses and check runs into GitHub | **Looks alike; separate** | Actions writes check runs inside GitHub's log, as the service. Buildkite is a client of GitHub's API with a token. The second is an owed HTTP call, so it rides on seam 2 |
| The twin's shell: the lock, the append function, the clock, `/_twin`, faults | **One piece** | Seam 1 |

### What would be one piece of engine

**Seam 1: the shell.** `internal/twin` and the control plane, taking a factory of domains and their projections as arguments instead of importing GitHub's. Each twin supplies its domains, its projections, its routes and its harness actor. Buildkite can't start without it; Actions doesn't need it.

**Seam 2: the outbox.** What [webhooks](webhooks.md#the-decision) already are: a call owed because of an event, its bytes frozen in that event's tick, sent with the twin unlocked, each attempt recorded as an event, driven and waited for under `/_twin`. Today it is in one package with GitHub's payload rules. Apart, each twin supplies which events owe which calls, the body, the headers and signature (`X-Hub-Signature-256`; `X-Buildkite-Token` or `X-Buildkite-Signature`), and what a failure leads to. Buildkite uses it twice: its own webhooks, and its statuses to GitHub.

**Seam 3: runner rules.** A rule under `/_twin/runners`, kept as an event like a [fault](faults.md): "jobs matching this start after 5 s and end like so after 30 s", for the first match, the next N, or all. The shared part is the rule, its matching on a name and labels, and its two times as deadlines. Each twin supplies the jobs that are waiting, with their labels (`runs-on`; a queue and agent tags), and the events a start and an end are (`check_run_updated` by `github-actions[bot]`; `job_started` and `job_finished` by an agent). The outcome is the twin's own value (a conclusion; an exit status), which the rule carries without reading. It is the twin's invention on both sides, so one shape costs no fidelity. It is asked for, so it is no default.

### What only looks alike

**The plan of jobs.** Actions' design said to keep its function free of GitHub's types and share it when a second twin exists. With the second design written, the advice is not to:

|  | Actions | Buildkite |
| --- | --- | --- |
| The plan | Fixed when the run is requested | Grows while the build runs, by uploads, which can also replace it |
| Order | `needs` between named jobs | Wait and block steps as barriers over a list, or `depends_on`, which takes a step out of the barriers |
| A dependency that failed | `if:` with `success()`, `always()`, `failure()` | `allow_dependency_failure`, `allow_failure` for one dependency, `soft_fail`, `continue_on_failure` on a wait |
| What isn't run | `skipped`, a conclusion | `broken`, `waiting_failed` or `skipped`, by why |
| Gates | Environments, not modelled | Block and input steps, unblocked by a person, with a state for the build meanwhile |
| Across runs | Nothing, before concurrency | Concurrency groups across pipelines; trigger steps that wait on another build |
| A retry | A new attempt of the run | A new job in the same build |
| The whole's state | A status and a conclusion | One state, with `failing` and `blocked` |

What is common is "a node is ready when its dependencies are over", some thirty lines. Everything a consumer can observe is in the rows above, and a function general enough for both would have each twin's rules passed in as callbacks, so it would share nothing but its name.

**The file.** GitHub's service reads the workflow file from the repository, with `${{ }}` expressions, and a matrix of `include` and `exclude`. Buildkite's agent interpolates shell variables and uploads; the control plane evaluates `if` once, at upload, in a different small language, and a matrix has `setup` and `adjustments`. `concurrency` means one running and one pending in the first, and N at once in order in the second. Two readers and two evaluators. Shared: only the habit that a key the reader doesn't know is a refusal by name.

**A real runner and a real agent.** Each speaks its own service's protocol, neither of which is a public contract. Nothing to share.

## The link between the twins

```mermaid
flowchart LR
    subgraph P["one process, one simulated clock"]
        G["GitHub twin<br/>its log, its lock"]
        B["Buildkite twin<br/>its log, its lock"]
    end
    G -->|"HTTP: push, pull_request, merge_group"| B
    B -->|"HTTP: commit status, later a check run"| G
```

- **One process and one clock.** A merge queue's timeout and a job's timeout are deadlines in different twins. Two processes can't release them in time order: moving one twin's clock jumps it past the other's deadlines. In one process the clock moves to each next due time in either log.
- **Two event logs.** One log would put Buildkite's events between GitHub's, and GitHub's IDs are sequence numbers. Each twin replays alone from its own file ([decision 2](buildkite.md#decisions-to-make)).
- **Only real HTTP between them**, on loopback. Each then also works against the real other service, and the link is tested as any consumer.
- **What each needs** is [listed](buildkite.md#what-the-github-twin-must-have-first). GitHub's twin has nearly all of it. New: releasing two logs in order, one call that settles both outboxes, and Buildkite's webhook intake and status sender.
- **Actions isn't on the path.** A pull request can have a workflow's checks and a Buildkite status at once; they meet only in the rollup and the merge gate, which exist.

## Decisions

One list. **A*n*** is [Actions' decision](actions.md#decisions-to-make) _n_, **B*n*** [Buildkite's](buildkite.md#decisions-to-make). "First" means a first card waits for it.

|  | Decision | Recommended | Depends on it | When |
| --- | --- | --- | --- | --- |
| 1 | Each twin plays the service's half and never runs a job (A1, B5) | Yes | Everything | First |
| 2 | An Actions run is one event with its jobs planned in it (A2) | Yes | Actions card 1; stories and the base world change, and IDs after them | First |
| 3 | An Actions job stays a check run, queued by the twin as an event (A3) | Yes | Actions card 1 | First |
| 4 | Actions is a milestone of its own, in slices (A7) | Yes | Actions card 1 moves the scope lists | First |
| 5 | Buildkite in this repository, a binary of its own (B1) | Yes | Where every Buildkite file goes | First |
| 6 | Two event logs on one clock (B2) | Yes | The engine cards, and whether Buildkite's domains join GitHub's factory | First |
| 7 | The engine is opened by parameter; GitHub's packages stay (B4) | Yes: seams 1 and 2 as two cards | Every Buildkite card; the order of Actions card 3 | First |
| 8 | Buildkite's REST shape from a description we write from the documentation (B6) | Yes | Buildkite card 1 | First |
| 9 | The plan of jobs is not shared between the twins | Yes: two honest models | Nothing waits; it removes a line from `actions.md` | First, as it is cheap |
| 10 | Runner rules under `/_twin/runners`, one shape for both twins | Yes | Buildkite card 7; a new Actions card after 5 | Before those two |
| 11 | Buildkite jobs are derived, not events (B8) | Yes | Buildkite card 5 | Before it |
| 12 | REST first for Buildkite; GraphQL when the schema is pinned (B7) | Yes | The order after slice 1 | Can wait |
| 13 | Workflow files are read from Actions' third slice, by default (A4) | Yes | Actions cards 9 to 14 | Can wait |
| 14 | An Actions re-run is a new attempt in the same check suite (A6) | Build it on belief; correct it after sitting C | Actions card 7 | Can wait |
| 15 | An Actions runner finds work through GitHub's API and reports through `/_twin/events` (A5) | Yes | Actions card 5 | Can wait |
| 16 | A real executor: a `buildkite-agent` against the twin, from its source at one version (B9); a program that runs workflows (Actions' third question) | The agent: yes, as a late milestone. Workflows: not now | Nothing before the last slices | Can wait |
| 17 | One process for a linked story, and twins that talk only over HTTP (B1, B3) | Yes | The link's slice | Can wait |
| 18 | Statuses before check runs from Buildkite to GitHub | Yes | The link's slice | Can wait |
| 19 | A Buildkite account on the Free plan (B10) | When slice 1 is built, so that plans can be rehearsed on it first | Evidence only; no card waits | Can wait |
| 20 | Side by side, as below, or one twin's CI first | Side by side | The order | First |

## An order of work

Up to four at once. **A*n*** is a card of [Actions' list](../tasks/backlog/actions-cards.md), **E*n*** and **K*n*** of [Buildkite's](../tasks/backlog/buildkite-cards.md): E for the engine, K for the twin.

| Wave | Side by side | Notes |
| --- | --- | --- |
| 1 | A1, E1, K1 | A1 is alone among cards that touch stories and fixtures. E1 adds beside `internal/twin` and keeps its callers. K1 is new files only |
| 2 | A2, E2, K2, K4 | **E2 lands before A3**: both touch `internal/webhook` |
| 3 | A3, A4, K3, E3 | **E3 lands before K7 and the new Actions card** |
| 4 | A5, A6, A8, K5 | K5 is alone among Buildkite's: it is the state function |
| 5 | A7, A9, A15, K6 | A6 and A7 never together, as now |
| 6 | A10, the new Actions card for runner rules, K7, K9 | K7 and the new card both stand on E3, in different twins |
| 7 | A11, K8 | A11 is alone among Actions' cards, as its list says |
| 8 | A12, A14, A16, K10 | Buildkite's slice 1 ends |
| 9 | A13, A17, then the next slices | Buildkite's flow control beside the last of Actions; the link after both |

- **The mutation gate** is the main session's, once after wave 4 (A4 changes what the agreement suite selects) and once at the end.
- **If the owner wants one twin first**, the Actions column runs as its card list says, and E1 and E2 still go early: they are the only cards that get dearer by waiting.

### What would change in the Actions cards

Accepted with the plan; each is written into its card as that is numbered.

- **Card 3** gains "after E2", and its rules go where E2 puts GitHub's.
- **A new card after 5**, "runner rules": `/_twin/runners` for Actions' jobs, on E3. **Card 11's** "done when" could then use a rule in place of card 5's test runner.
- **Card 6** gains limits read today: a job waiting for a self-hosted runner is cancelled after 24 hours, a job is ended after 6 hours on a hosted runner and 5 days on its own, a run is cancelled after 35 days, and a run has at most 50 re-runs and 256 matrix jobs. Each is a deadline or a refusal.
- **Cards 15 and 17** say that links expire as the registries' do.
- **The list of what runs side by side** gains the waves above.
- **In `actions.md`**: the line about sharing the plan's function with a Buildkite twin becomes a link here. A14 is answered in part by the limits above. The 5 minutes a cancelled runner is given is confirmed, and the server asks each running job's `if` again before cancelling it, so `always()` jobs keep running: both now from a page, not memory.

## What needs the owner

| Needs his hands | For |
| --- | --- |
| The decisions marked "first" | Any card |
| A Buildkite account, an organisation, tokens ([the list](buildkite.md#evidence)) | Any Buildkite evidence. About an hour, once |
| An address on the internet that answers, or copying by hand from a settings page | Buildkite's webhook payloads: it has no API for past deliveries |
| An agent started on some machine, once | Real job states, logs and uploads |
| Buildkite's GitHub App on a GitHub organisation he owns | The link's evidence. The lab's owner account can't be used [for now](test-org.md#things-we-learned) |
| [Sitting C](test-org.md#runbook-milestone-5s-captures), and a repository with Actions on and a workflow file | Actions' A1 to A4, and most of the others |
| Someone who can make a webhook on GitHub | Actions' A5 to A7 and A12 |

| Needs none                                                                  |     |
| --------------------------------------------------------------------------- | --- |
| Every card of both lists, built on belief and labelled so                   |     |
| Reading again the pages `actions.md` marks M, card by card                  |     |
| Writing both twins' capture plans by role, and rehearsing them on the twins |     |
| Pinning Buildkite's `schema.graphql`, if its licence allows                 |     |

**Agreed on 2026-12-26**: a probe that reads, anonymously, the statuses and check runs Buildkite left on public GitHub repositories. It is traffic to GitHub from no account.

## Open questions

Not settled by any page read. Each twin's own are in [Actions](actions.md#open-questions) and [Buildkite](buildkite.md#open-questions).

1. **Is E1 as small as hoped?** The shell's imports were read, not its code. If `internal/twin` can't take its domains as arguments without touching its callers, wave 1 can't hold A1 and E1 together.
2. **Do runner rules fit Actions' jobs?** A job is matched by its `runs-on` labels, and a matrix's jobs share a key. If a rule needs to tell them apart by more than name and labels, the shared matching grows a callback, and seam 3 is worth less.
3. **What Buildkite sends GitHub**, exactly: a status's description, link and author, and when `pending` first appears. The link's design waits on it ([K10](buildkite.md#open-questions)).
4. **Whether a webhook from Buildkite is retried**, and how it is signed: the page contradicts itself ([K7](buildkite.md#open-questions)).
5. **What the Free plan refuses.** If a second user or a scope is missing, the evidence for who may do what needs a trial, which ends.
6. **Whether two clocks could ever be right.** A harness that drives both twins in separate processes and moves each to the same next time might be enough for some stories. One process is recommended because it is certainly right.

## Sources

- Buildkite: the pages listed in [its design](buildkite.md#sources), read 2026-12-25.
- GitHub, read 2026-12-25 for what bears on the overlap: `docs.github.com/en/actions/reference/limits` (the queue, execution and run limits, re-runs, the matrix) and `docs.github.com/en/actions/reference/workflows-and-actions/workflow-cancellation` (the steps of a cancellation, the 5 minutes). The other pages `actions.md` marks M weren't read again.
- This repository's import graph, for seams 1 and 2.
