# What public repositories show of CI

> What an anonymous, read-only probe of public GitHub repositories showed, for the open questions of [GitHub Actions](actions.md#open-questions) and [Buildkite](buildkite.md#open-questions): the plan, what was seen and in which file, and how far to trust it.

The answers are in the two designs. This page is their evidence.

**It is observed, not captured.** The runs belong to other people: we set nothing, didn't isolate a cause, and often infer what somebody did. An observation can refute a rule and support one, never prove it. No recording is made from it, so [fidelity](fidelity.md) doesn't count it, and a test keeps it so.

**The files** are in `captures/20261226T113921Z-public-ci/`, cited here by number. They are [reduced](raw-captures.md#redactions-of-public-repositories): people are numbers, and what no question needs is left out.

## The plan

Written before the first request. At most 60 `GET`s of `api.github.com`, with no credential, by `scripts/capture/public.sh`, which stops at the first sign of a limit.

| Question | Requests | What an answer means |
| --- | --- | --- |
| A1: a re-run's check suite | A list of a busy repository's runs; for a run whose `run_attempt` is over 1, `attempts/1`, and the suites of its commit | The same `check_suite_id` in both: one suite for a run. Another: one for each attempt, and decision 6 is wrong |
| A2: a run's conclusion | Runs by conclusion (`failure`, `cancelled`, `timed_out`, `skipped`, `startup_failure`), and for one of each mixture its jobs, and its suite | A failure beside cancelled jobs that reads `failure` puts failure first, and so on for each pair. The suite's conclusion is the run's or isn't |
| A3: jobs of a re-run | `jobs?filter=all` and `filter=latest` of that run | Jobs not run again are in the new attempt, with new IDs or the old, or aren't |
| A6, A8, A20: when a job exists, and its times | A run in progress with `needs`, and the jobs above | A job absent before its needs are done is made then. `started_at` of a skipped or queued one is its `created_at` or isn't. A run's `updated_at` against its jobs' ends |
| A10: two jobs of one name | Any found above | Both listed, or not |
| A12: a run's first status | `status=requested` and `status=queued` | A hint only: the payload isn't public |
| A13, A15, A17: `path`, the hosted runner, node IDs | Any above | As read |
| A9, A11, A14, A18, A19 | None: pages of `docs.github.com` | As the page says |
| A4, A5, A7, A16 | None: they need a write or a webhook | They stay open |
| K10: Buildkite's status and check run | `commits/{ref}/statuses` and `check-runs` in repositories that use it, for a passed, a failed and a running build | The words, the link, the author and when `pending` comes first |
| K3, K6, K8 | The agent's upload client, `bk`'s source, and the licence of `buildkite/docs` | As the source says |
| K4, K5, K7, K12, K14, K15 | None: pages of `buildkite.com/docs` | As the page says |
| K1, K2, K9, K11, K13, K16 | None: they need an account | They stay open |

## Actions

| Seen | Files | Bears on |
| --- | --- | --- |
| A run of `pytorch/pytorch` failed, and its failed jobs were run again. Both attempts name one run and one check suite. `created_at` stayed, `run_started_at` moved, and `previous_attempt_url` appeared | 005, 013 | A1 |
| Two runs there read `completed`, `action_required` as attempt 1, with no time between their start and end, and ran as attempt 2 in the same suite. Somebody approved them, we suppose. Attempt 1 has no job in the list of all attempts | 005, 008, 009, 011 | A1, fork approvals |
| The suite of such a run reads the second attempt's conclusion and time | 010 | A1 |
| A `fail-fast` matrix of 24: 2 `failure`, 21 `cancelled`, 1 `success`. The run and its suite are `failure` | 025, 030, 031 | A2 |
| A run stopped on the way, we infer: 16 jobs `cancelled`, 6 `skipped`, 17 `success`, and a last job, made after the others were stopped, `failure`. The run and its suite are `cancelled` | 004, 019, 023 | A2 |
| `failure` with `success` and `skipped`: `failure`. `success` with `skipped`: `success`. A lone `skipped`: `skipped` | 002, 020, 009, 010, 006, 028 | A2 |
| Two repositories have no run whose conclusion is `timed_out` | 021, 029 | A2, A14 |
| A run of `astral-sh/ruff` is `failure` with no job at all, three hours after it was made. It has its workflow's name, `Release`, and names 19 workflows it calls, so its file was read. Why it failed isn't known | 022, 027 | Runs without a job |
| In the second attempt, the jobs that weren't run again are there with **new IDs**, `run_attempt` 2 and the re-run's `created_at`, and keep their `started_at`, `completed_at` and runner. A skipped one has the new time as `started_at` and the old one as `completed_at`. The first attempt's jobs keep theirs. One page of three wasn't read: GitHub answered 502 twice | 014 to 017 | A3 |
| A copy differs from its job in its ID, node ID, addresses, `run_attempt` and `created_at`; a skipped one in `started_at` too; and the two copies of jobs on GitHub's own runners have a null `runner_group_id`, where their jobs have 0. The copies were made 3 to 12 seconds after `run_started_at`, neither in the order of their jobs nor what is needed first | 005, 014, 016 | A3 |
| `triggering_actor` of the second attempt is another account than the first's, and `actor` the same | 005, 013 | Re-running |
| A finished suite of Actions' says `rerequestable: true` and `runs_rerequestable: false` | 010 | A4 |
| A job that needs another has the `created_at` of that one's end, to the second or one later, and isn't in the list before it. A skipped one is made then too | 009, 014, 019, 020, 056 | A6 |
| In a run that was stopped, the jobs still waiting were made not at one moment but each as others ended: running jobs ended from 12:48:13 to 12:48:27, and the eight came at :17 (three), :18 (three), :19 and :28, the last a second after the last to end. Four are `cancelled`, each with its labels, three `skipped`, all without labels, and one ran | 019 | A6, [cancelling](actions.md#cancelling) |
| In a matrix that fails fast, a job passed 61 seconds after the first failure, and the other running ones ended 3 to 88 seconds after it | 030 | `fail-fast` |
| Of the 43 cancelled runs of `ci.yaml` in `astral-sh/ruff`, 15 ended 33 to 45 seconds after the next that was cancelled had been made, by the same account in all but two: a new run ended the one before it, by a concurrency group we suppose, whose jobs took that long to stop. The branches are left out, so it isn't certain. No run seen is `pending` | 004 | [Concurrency](actions.md#concurrency) |
| `started_at` of a skipped job is its `created_at`, in all 50 of a first attempt. `completed_at` is the same second or the one before. It has no runner and no steps | 009, 014, 019, 020, 028, 033, 056 | A8 |
| A run lists the open pull requests whose head is its branch, in earlier commits too, **in whatever repository they are**: each run of `dev` in `home-assistant/core` has the same 44, with numbers from 1 to 2076 and many of them twice, so they are of forks that take `dev`. None of the 380 runs with a fork as `head_repository` lists one. `head_repository` is the fork | 002 to 006, 021, 022, 025, 026, 055, 065 | A run's `pull_requests` |
| Two runs of one workflow have names of their own, `PR reviewer: #199884` and `PR reviewer: #199712`: its `run-name`, we suppose. No run of the 721 is named by its file's path | 002 for the two; 002 to 006, 021, 022, 025, 026, 055, 065 for the rest | A30, A32 |
| Two jobs of one name in one run, both listed, each with its ID | 014 | A10 |
| A matrix that is skipped or cancelled before it is expanded is one job, whose name keeps its `${{ matrix.x }}` | 019, 020 | Matrices |
| 145 jobs are called `test (default, 5, 10, mt-l-x86iavx512-16-128)`, after the names of the workflows that call theirs: values in brackets, with a comma between two, of which the fourth is the job's label in each. It is a matrix's default name, we suppose: the files weren't read. A fifth value, `unstable`, is there in some | 014, 016, 056 | A40 |
| The jobs of one matrix are made in the same second, and their IDs aren't in its order: the shards of one follow each other as 5, 2, 3, 4, 6, 8, 7, 1 | 014, 016, 033, 056 | Matrices |
| `path` has no `@` and ref in any of 718 runs | 002 to 006, 021, 022, 025, 026, 055, 065 | A13 |
| On GitHub's own runners `runner_name` is `GitHub Actions <runner_id>`, the group's name `GitHub Actions` and its ID 0 | 009, 020, 030, 032 | A15 |
| A job's node ID starts `CR_k`, and its ID is its check run's. A run's is `WFR_` and the MessagePack array [2, repository, ID] in all 721, where a suite's and a job's start with 0 | 002 to 065 | A17 |
| `updated_at` of a finished run is its last job's end, or a second later. Of one in progress, the second after a job last started | 002, 004, 019, 020, 030, 055, 056 | A20 |
| **A run goes back to `queued`.** Run 51940603533 read `in_progress` at 11:50:00. At 11:50:17 it had 53 jobs: 26 in progress, 27 completed and none queued. At 11:51:23 it read `queued`, in the same attempt, with `updated_at` 11:51:00. Its build and test jobs that had finished took 8 to 25 minutes, so most of the 26 were very probably still running, beside a queued job that wasn't seen | 055, 056, 065 | A22, the run's status |
| Runs made on 2026-10-23 and 2026-10-29 still read `queued` on 2026-12-26. Whether they have a job isn't known | 065 | A14 |
| `total_count` of the runs with one `status` stops at 2,500, where the description says at most 1,000 results, and `Link`'s last page is of that count: 25 of 100 a page. One of 1,486 has all its 50 pages of 30 linked. No page after the first was read | 002 to 006, 022, 025, 026 | A26, lists of runs |
| Runs are listed by `created_at`, newest first, one that was run again too. Those of one second are in no order of their IDs: about half follow a lower one | 002 to 006, 022, 055, 065 | Lists of runs |
| Jobs are listed by ID, oldest first, in nine runs | 009, 014, 016, 019, 020, 028, 030, 032, 033, 056 | Lists of jobs |
| A page of 30 of the runs that are `queued` has 28, though more pages follow: GitHub leaves some out, we suppose ones that had moved on since they were found. The twin's pages are full | 065 | Lists of runs |

### Beside the twin's bodies

`TestActionsBodiesMatchPublic` compares a run and a job of the twin's with these, state by state: every fact of the twin's was seen, and every fact that all of these share is the twin's. The differences:

| Here | The twin | Why |
| --- | --- | --- |
| A lone skipped job's run has an `updated_at` a second after its `created_at` | The same second | It skips in the tick of the request |
| Six runs still `queued` in their first attempt have a `run_started_at` hours after `created_at` | Always `created_at` | What moved it isn't known |
| A skipped job's `completed_at` is sometimes a second before its `started_at` | The same second | [Chosen](actions.md#derived-state) |
| `referenced_workflows` has up to 15 | Empty | A plan has no reusable workflows |
| Each cancelled job with no runner was made after its run was stopped, and ends then | The same, and one that was queued for a while keeps its times | One queued and then stopped wasn't seen |

What the reduction took out isn't compared: the people, titles, messages, repositories' fields and the addresses for logs, artifacts, cancelling, re-running and the workflow. `TestActionsRerunsMatchPublic` compares a re-run: the run in its second attempt, its first asked for as one, the jobs that ran again, the copies, and what differs between the two.

## Buildkite, on GitHub

| Seen | Files | Bears on |
| --- | --- | --- |
| A build posts two `pending` statuses, `Build #16071 scheduled` and `Build #16071 started`, in the same second or up to 80 s apart, then one that ends it: `Build #16071 passed (5 minutes, 29 seconds)`, `success`; `Build #113215 failed (42 minutes, 16 seconds)`, `failure` | 035, 036, 037, 039, 044, 050 | K10 |
| A build that waits at a block step reads `success`, `Build #13974 passed and blocked (26 minutes, 56 seconds)` | 044 | K10 |
| The context is `buildkite/<pipeline slug>`, and the link `https://buildkite.com/<organisation>/<pipeline>/builds/<number>` | the same | K10 |
| The author is the App's bot, `buildkite-limited-access[bot]`, in four organisations | the same | K10 |
| A step's own status, asked for in the pipeline: a context the pipeline chose, `Passed in 20 minutes, 23 seconds`, and the build's link with `#<the job's UUID>`. One page of four of this commit wasn't read, so whether a step has a `pending` isn't known | 037, 040, 044 | K10 |
| A duration names hours, minutes and seconds, `1 second` in the singular, and leaves out what is zero: `6 minutes` | 036, 039, 044 | K10 |
| A build with `scheduled` and `started` and no end, where another build of the same commit came six minutes later | 035 | K10 |
| No check run by Buildkite in the two repositories asked | 038, 041 | K10 |
| `elastic/elasticsearch` posts its own statuses with a bot of its own and no description: nothing of Buildkite's | 051, 052 | K10 |
| All 272 job UUIDs begin with a time in milliseconds, in 48 bits, but have version 4 where version 7 would be expected | 037, 040, 044 | K2 |
| The agent uploads JSON, `uuid`, `pipeline` and an optional `replace`, to `jobs/<id>/pipelines?async=true`, then asks `jobs/<id>/pipelines/<uuid>` for a `state` and `message` | 062 | K3 |
| `buildkite/docs`, which has `schema.graphql`, is under the MIT licence | 061 | K8 |
| `bk` has five GraphQL operations in files of their own: a user by email, jobs by queue and by agent, a webhook made, a user invited. It has a GraphQL client too, and its commands' code wasn't read | 063 | K6 |

## Deployments and environments

Looked at by hand on 2026-12-28, for [deployments](domain-deployments.md#open-questions), twice: some thirty anonymous `GET`s of `cli/cli`, `github/docs`, `vercel/next.js`, `withastro/docs` and `actions/runner-images`. **No file was kept**, so this is weaker than the rest of the page: what was seen, and of what.

| Seen | Of | Answers |
| --- | --- | --- |
| A repository's deployments come newest first, a deployment's statuses too, and a deployment's `updated_at` is its newest status's `created_at` | all five | The lists' order, believed until then |
| A deployment's node ID begins `DE_`, an environment's `EN_`, a protection rule's `GA_` | `cli/cli` | DP9, DP16, but for a status's and a name pattern's |
| `GET …/environments` lists them by name, not by when they were made | `cli/cli`: six, made from 2021 to 2026 | The order |
| An environment's keys: `id`, `node_id`, `name`, `url`, `html_url`, `created_at`, `updated_at`, `can_admins_bypass`, `protection_rules`, `deployment_branch_policy`. One with no protection has `[]` and `null` | the same | `can_admins_bypass` isn't in the pinned description |
| A `required_reviewers` rule's keys: `id`, `node_id`, `type`, `prevent_self_review`, `reviewers`, each reviewer a `type` and a `reviewer` | the same | The order, which the description's example has otherwise |
| A job's deployment is made in the second its job is: `task` `deploy`, `description` null, `payload` `{}`, `ref` the branch's name, `transient_environment` and `production_environment` false, to an environment named `production` too | `cli/cli`, `github/docs` | [The design](domain-deployments.md#a-jobs-environment-the-design) |
| Its `creator` is who triggered the run, a person or an App's bot, and its `performed_via_github_app` GitHub Actions; its statuses have the same creator and no App | `cli/cli`, `vercel/next.js` | DP17 |
| Its statuses: `waiting`, then `queued` and `in_progress` as the job is let go and starts, then `success` or `failure`. One that waited 41 minutes for a review has `waiting` twice, in one second | `cli/cli` | DP17 |
| A job whose environment has a branch policy and nothing else has `waiting` and `queued` in one second, then `in_progress` and its end | `vercel/next.js` (`bot-autonomous`) | DP17 |
| A job whose environment has **no protection** has one status and no more: `failure` 19 seconds after the deployment was made (three), `error` six hours after (one), and for one that a later deployment to its environment followed, `inactive` alone, dated when the later one ended, with the older job's page as its `log_url` and the older run's actor as its creator (four). None has `waiting`, `queued`, `in_progress` or a `success` beside it | `github/docs` (`preview-env-…`), `cli/cli` (`staging`) | DP17: either such a deployment has one status that is replaced, or a success and what led to it are removed as it is made inactive. Not told apart |
| Each status has `description` `""`, `environment_url` `""`, and `log_url` and `target_url` the job's page, `https://github.com/{owner}/{repo}/actions/runs/{run}/job/{job}` | all three | The design |
| `GET …/runs/{id}/approvals` after the run: `user`, `state`, `comment`, and `environments`, each with `id`, `node_id`, `name`, `url`, `html_url`, `created_at`, `updated_at`. The user was an App's bot | `cli/cli` | An App may review |
| `GET …/runs/{id}/pending_deployments` of a run that waits for nothing is `[]` | `cli/cli` |  |

## What is left

The 56th request was refused by the rate limit (066), so none followed. Something else behind the same address had used some of the hour's allowance.

| Question | What it would take |
| --- | --- |
| A8, and when a run reads `queued`: a job that is queued beside others | Two requests: `runs?status=queued`, then the jobs of one of them at once |
| A26: what is after the 1,000th run of a list with a filter | One request: `runs?status=success&per_page=100&page=11` of a busy repository |
| K10: a cancelled build's status | Two requests: a pull request's commits, then the statuses of one replaced soon after it was pushed, in a repository that cancels intermediate builds |
| A2: a failed job with `continue_on_error`, a job that timed out, a job cancelled alone | A workflow of our own: [sitting C](test-org.md#runbook-milestone-5s-captures), with three more jobs |
| The rest | As the designs say |

## Sources

Pages read 2026-12-26, for what the designs' answers cite.

- Under `docs.github.com/en/actions/`: `reference/workflows-and-actions/workflow-syntax`, `…/events-that-trigger-workflows`, `…/workflow-cancellation`, `reference/limits`, `how-tos/manage-workflow-runs/re-run-workflows-and-jobs`, `…/delete-a-workflow-run`.
- Under `buildkite.com/docs/`: `apis/webhooks/pipelines` and its `job-events`, `apis/rest-api/builds`, `pipelines/configure/notifications`, `…/defining-steps`, `…/maximum-build-lifetime`, `…/workflows/controlling-concurrency`, `pipelines/source-control/github`, `platform/limits`, `agent/queues/managing`.
