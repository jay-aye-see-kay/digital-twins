# 304: The webhooks of workflow runs and jobs

Depends on: 300, 301

## Goal and scope

`workflow_run` and `workflow_job`, their rows in `WebhookEvents`, order and senders, to Apps and to repositories' and organisations' own webhooks.

## Context

Card 3 of [Actions cards](../backlog/actions-cards.md); the design is [GitHub Actions](../../docs/actions.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [x] Every payload passes GitHub's schemas.
- [x] A run of two jobs in a chain sends one `requested`, one `in_progress` and one `completed`, and each job its three.
- [x] The backlog note on webhooks loses its line.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**Built.** `workflow_run` (`requested`, `in_progress`, `completed`) and `workflow_job` (`queued`, `in_progress`, `completed`), to Apps with Actions: read and to repositories' and organisations' own webhooks. The rules, and how sure each is, are in [the design's Webhooks](../../docs/actions.md#webhooks). In code they are `family_workflow_run.go`, `family_workflow_job.go` and `payload_workflow.go`, with one read, `prproj.Reader.WorkflowRunState`. The bodies are card 300's functions.

**Decisions**

- **Once an attempt** needs no memory: `requested` is the run's event, `in_progress` is the report that gives a runner to the first of its jobs, and `completed` is the job's event after which the run is over, as a finished job takes no more reports.
- **A skipped job sends `completed` alone** (believed, A6), with nothing withheld for the `queued` that GitHub may send. The description's word for `queued`, a job that "was created", fits a skipped one too.
- **One report that starts and ends a job**: `completed` is sent and `in_progress` is withheld, naming what to do. The design had the whole job withheld.
- **`sender`** is who triggered the run, for jobs too (believed, A7). The same job's `check_run` is still the bot's.
- **Order** within an event: `workflow_job`, `check_run`, `check_suite`, `workflow_run` (twin, A23, new).
- **A run's `in_progress` can read `queued`**, when another job is queued: the payload is REST's at that moment (A25, new).
- **Private repositories** (twin, A24, new): an own webhook's payload is read as an owner, who may read a private fork that its receiver may not. Such a pull request is left out of `pull_requests`, and a run from such a fork is withheld. An App was safe already.

**Pages.** `workflow_job` and `workflow_run` on the webhooks page were read again, and "Events that trigger workflows". The page as served has the words of `completed` alone; those of the other actions are cited from the pinned description.

**Assertions changed.** None of an answer. Four tests that used `workflow_run` as an event the twin doesn't send use `workflow_dispatch`. `corrected.txt` has five fields that `in_progress`'s schema lacks and the other two actions' have.

**Nothing saved stops loading.** `v0.0.9.md` says that an own webhook subscribed to `*` gets the two events as well.

**The agreement suite**: nothing it selects, samples or skips changed. No mutants were run.

**For later cards**

- **Lists**: `workflowRunObj` takes the pull requests, not a flag.
- **Re-runs**: `WorkflowRunState.Started` looks at every job of the suite. It has to look at the attempt's own, as a job not run again is a copy that keeps its runner (A3), and those copies are no news. `TriggeredBy` is the first attempt's.
- **Cancelling**: a request to stop can itself end a run, so its event needs a row in both families. A job cancelled as it is made sends `completed` alone, as a skipped one does.
- **Waiting jobs**: `workflow_job` takes a job made without a conclusion to be queued.
- **A runner, end to end**: `workflow_job` `queued` has the labels and the ID that a report needs.
- `TestGhDifferential` failed once under the whole suite, as `scripts/gh-differential.sh` read its log before it was made: fixed on main.
