# 345: What the review of Actions found, first half

Depends on: 338, 343

## Goal

No check counts for a merge that wouldn't on GitHub, a loaded world works as the one that was saved, and no popular workflow makes a page of runs unreadable.

## Context

[The review](../ideas/actions-review-2026-12-27.md), findings 1, 2, 4, 9, 10 and 12, each with its reproduction. 1 and 2 must be in v0.0.9.

## Done when

- [x] 1: a check run made with a job's token doesn't meet a required check once its workflow has a newer run on the commit, nor in a dispatched run's suite, in the domain, the projection and every reader of what is required; the review's reproduction is a test over HTTP. Other ways for an older or foreign check to count are looked for: another App's, a status, a suite of a deleted run, a re-run's earlier attempt, a merge group's.
- [x] 2: tokens, IDs and secrets that the twin draws are never drawn again after a load, in any of the three twins; a test mints after each load in every random world.
- [x] 4: a job whose matrix or labels were never expanded is listed, with what GitHub is believed to say.
- [x] 9: a standing dismissal of missing runs, by repository and reason or file, told as an event, that ends when asked.
- [x] 10: deliveries that are withheld say why in a form a test can filter by, and each of those that ordinary workflows meet has a believed answer or stays withheld with its reason in the design.
- [x] 12: a loaded log's clock goes on from where the saved twin's was, or the docs say it doesn't beside "replays exactly".
- [x] `docs/actions.md`, `docs/checks.md` and `docs/releases/v0.0.9.md` say what changed. `mise run verify`, `gen:check` and `contracts` pass; `mise run fidelity` 0 unexplained, no recording changed. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**The six findings are fixed or said.** Seen over HTTP: 1 by its test before anything was changed; 2 by its test with the old draw put back, a 500 for the App's token as the review has it; 12 on the binary; 4, 9 and 10 by the fixes' tests, 4 and 9 run on main afterwards, where they fail with the review's 501s.

**1. A check that a job makes with its token** is read as its run's jobs are ([the rule](../../docs/actions.md#re-running)): one of an older or a dispatched run meets no required check, in `prdomain`, `prproj`, auto-merge, a merge queue's group, both merges and `isRequired`. `TestTokenChecksOfAnOlderRun` is the review's reproduction and 13 cases beside it over HTTP; `TestTokenCheckGate` and `TestTokenCheckInQueue` hold the domain against the projection after each event. Looked for besides:

- **An earlier attempt's**: it still counted while the job that made it was being run again. It doesn't until that job makes it anew (believed, A53). One whose job is copied counts on.
- **A job of the same name** in the run was hidden by the later check run. Both are read (believed, A10).
- **A run that is missing** (`WithMissing`) left older runs' token checks counting. It doesn't.
- **Sound already**: another App's check run and a status, which count whichever run they came from, as GitHub's page says; a deleted run's; and a merge group's, but for the same fault.

**2. A token's string is drawn for the sequence number that issues it**, and again while the log has it ([how](../../docs/event-log.md#clock-and-randomness)), so a loaded twin mints what the saved one would have. Nothing else that is drawn goes into a log: Buildkite's UUIDs and secrets and npm's `_rev` are made of their event. `controltest.SavedLogs` has both twins mint after every load, in the random worlds of all three.

**4. A matrix that was never expanded** has the labels its file has, `${{ matrix.os }}`, by `matrix_labels` in the plan (believed, A21). One told without them has what its jobs have in common. So no job of a run is refused any more, nor its `workflow_job`. A matrix that is certain to be skipped is never expanded now, so one from an output or a variable is planned.

**9. A standing dismissal**: `"standing": true` with a `path`, a `reason` or both, in `workflow_runs_dismissed` and at `POST /_twin/actions/dismiss`; `false` ends it ([the rules](../../docs/actions.md#a-run-that-isnt-started)). A reason is of the runs that nothing else keeps from being started. `GET /_twin/actions` has them, with how many runs each dismissed. Not for a whole repository, for which there is the switch, and not for a dispatch, whose caller asked for the run.

**10. `class`** of a withheld delivery: the number of its open question, `start-not-told`, `too-large` or `not-served`, the same after a load. W6 is answered: a check run created complete sends `completed` too, by the schema's words. A35, the copies of a re-run, stays withheld, as nothing says which way GitHub goes. So an ordinary workflow whose runner reports its starts has none, and a re-run only A35.

**12. Said, not changed**: the log doesn't have its twin's clock, and `-clock-start` with the `now` of `/_twin/status` goes on exactly ([a saved log](../../docs/server.md#a-saved-log), tested on the binary). Worse than the review found: loaded alone, a log with a scheduled event starts at that event's time. A line for the clock in the log was rejected, as every tool that reads the lines would meet one that is no event.

**Assertions changed**

- `isRequired` of an older run's own job is false, where card 338 kept it true by its name: the page says one thing of all that is in an older suite, and the gate already did. `TestDispatchedChecksAreNotRequired` and `TestConsumerRunsGhPrChecks` (the newer run's build alone) say so.
- A21's 501 is gone from `TestActionsJob`, `TestActionsJobs`, `TestActionsWebhookCounts` and `workflowplan`'s `TestRefusals` and `TestSkippedMatrix`; `plans.want` has `matrix_labels`.
- W6 is `owed`, not `withheld`, in `TestCheckWebhooksWithheld`, `TestOrganisationWebhookAudience` and the re-run's workflow test.
- `emptyIsAbsent` has `PlannedJob.MatrixLabels`.

**What no longer loads**: nothing that v0.0.8 saved, but for a log with a merge that only such a check allowed, which [v0.0.9](../../docs/releases/v0.0.9.md) has beside the like. A log saved since card 324 by a build of main, with a matrix on `runs-on: ${{ matrix.os }}` from a file, is refused, as its request has no `matrix_labels`. No release has made one. Token strings are others than before for the same `-random-seed`.

**For later cards**

- **346, and whoever finds another run that can't be started**: `rs.miss` is where one is kept, and a new reason's name goes in `missingReasons`.
- **A new twin's `SavedLogs.New`** gives a `Running` with `Mint`.
- **Environments and approvals**: `reason` has their names already, `unplanned-environment` and `approval-needed`.
- What a twin draws into the log is drawn for its event (`twin.Draws.Token`), not from the stream.
- Findings 3, 11 and 13 have no card.

**Least sure of**: whether a token's check still counts on GitHub once its job is run again (A53), where the twin now waits and GitHub may not; what `isRequired` says of an older run's (A36); the labels (A21); and that `completed` follows `created` (W6). Each has its step in a capture.

**The agreement suite**: nothing it selects, samples or skips changed. No mutants were run.

**Network**: two ordinary pages of `docs.github.com`, on required checks and on webhook payloads. No API, account or token.

`mise run verify`, `mise run gen:check` and `mise run contracts` exit 0, with main and cards 334, 339 and 344 merged in. With 334's refusals of the twin's own events, the saved and the loaded twin still mint alike. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained), unmoved; no recording changed.
