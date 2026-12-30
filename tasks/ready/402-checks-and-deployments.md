# 402: Checks, statuses and deployments

Depends on: 396

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

Commit statuses, check runs and suites, deployments and environments are checked on the one state.

## Context

The pattern is [396](../done/396-github-thin-path.md)'s, and [395's list](../done/395-red-tests.md) has the area's red tests. `prdomain`: `events_status`, `_check`, `_check_suite`, `_deployment`, `_environment`.

## In scope

- Every check, follow-up and deadline of the area over SQL, with the same refusals in the same order, folded with its change.
- Apps' check runs are checked since [396](../done/396-github-thin-path.md#for-the-later-cards).
- From [406](../done/406-actions-runs.md#for-the-later-cards): a new deployment turns the earlier ones `inactive`, as writes of the twin's own; check suites and their re-requests; `status_posted` with a job's token. The checks of a job's own deployment and environments' reviews are done. What `events_actions.go` still applies to the old check suites goes with yours.
- What it kept in the Go maps, deleted, with the callbacks between domains (`On…`, `Know…`) that it no longer needs.
- A handler that works out again what the check decides may ask the check's own function instead, where that is less code.

## Out of scope

- Another area's writes: where a check needs one's facts, read its rows.

## Done when

- [x] The area's tests are green, over REST and GraphQL.
- [x] None of its state is left in Go maps.

## Outcome

**All 14 types of write that were left are checked on the rows**: statuses, check suites and what is asked of them and their runs again, a check run's buttons, deployments with their statuses, environments with their name patterns. The area's 32 red tests are green. No expected answer of a test changed. As the last of the areas, it took out what was left of the old domains: **no index in Go maps is left, and no write is unchecked**.

### The shape

- **[`check_suites.go`](../../internal/projection/prproj/check_suites.go)** and **[`check_deployment.go`](../../internal/projection/prproj/check_deployment.go)**, which has environments too. A status's check is beside its change.
- **`grantAccess`** is who may write what an App needs one permission for, whatever its role, and a person write: for statuses, checks, deployments and Actions.
- **One function for each question**: `appSuite`, `suiteStatus` (the check and the webhooks), `latestStatuses` (the gate and a deployment), `reviewTeam` (a pull request's reviewers and an environment's).
- **Pure rules** stay with the content: `Valid`, `DeploymentCreated.Meets`, `DeploymentDeleted.Refuses`, `EnvironmentConfigured.PlanHas`.
- **An earlier deployment made inactive** is a follow-up, the last in `module.go`. The success marks the earlier ones with who is to say it (`deployments.inactive_by_id`), and any status takes the mark away. `deployments.state` is the latest status's.
- **A check run keeps its buttons**, as JSON: only the event had them.

### What went

The old checks; `prdomain.Domain` and `orgdomain.Domain` with every `apply`, the old git stores, queues, gate and suites, and the callbacks between them; `projection.Unchecked`; `domainstest.Old`, whose `NewOld` is `Told` and whose `Refusal` is `State`'s; all of `olddomain.go` but `Unscheduled`, which the catalogue reads. `Payloads()` is a function of each package.

### How we know

One random stream of writes sent to main's binary and to this one, compared by answer, number, clock and reads, with deployments, their statuses and environments over REST too: 270 runs of 150 writes or fewer, 10,028 taken and 20,787 refused, 61 of the runs with the last build. It found one difference, [mended](#behaves-otherwise-than-main); since then the script deletes no job's deployment, as main goes wrong there. Hardly reached: name patterns changed and deleted (23 taken) and reviews (3), which the tests have.

In ms, main and then now, on a machine with a load of 14: a status 0.4 and 0.6; a deployment, its success and the earlier one made inactive, all three, 0.8 to 1.0 and 1.5; an environment 0.3 and 0.5. A deployment of a commit with 300 statuses and 100 check runs is slower, 0.3 to 0.4 and 1.2: on [408's list](408-delete-the-log.md#slow-for-now).

### Behaves otherwise than main

**A job's deployment that somebody deletes** while the job runs: main asks for its next status, which is refused, and the run reads `in_progress` for ever. Nothing more is said of it now, and the run ends (twin, `TestJobsDeploymentDeleted`). Before this was mended, moving the clock past the run's 35 days asked for its cancel 50,000 times.

### Least sure of

- Two check runs of one name in the 409 of a deployment come newest first. Main has them in the order of a Go map.
- A reviewer who isn't there, of a public repository, is refused as one who can't read it. Main took it and broke. No API sends one.

### For the later cards

- **408**: nothing of `internal/eventlog` decides or keeps anything. `TestStoryCoversEveryEventType` is the one red test left: it wants five types that the twin or the harness writes (`workflow_runs_due`, `workflow_runs_dismissed` and a merge group's three) in one story, where "every cell is seen" of `TestNarrowSystemsMissNothing` asks every type of all stories. It can go. That test's last part was red behind the others' refusals: it compared after what a write brought on, which hid a wrong no, and now compares after the write itself.
- **408 and 412**: [event-log.md](../../docs/event-log.md) and [pull-request-events.md](../../docs/pull-request-events.md) still tell of the log. Comments of handlers say "the domain" for the check.
