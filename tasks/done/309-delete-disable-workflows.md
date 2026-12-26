# 309: Deleting a run, turning a workflow off

Depends on: 304, 305

## Goal and scope

`delete-workflow-run`, `disable-workflow`, `enable-workflow`.

## Context

Card 8 of [Actions cards](../backlog/actions-cards.md); the design is [GitHub Actions](../../docs/actions.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

Written on 2026-12-27, before the work, from the pages for deleting a run and for disabling a workflow.

A deleted run:

- [x] Is gone from every read, for every viewer: itself, its jobs, their check runs and annotations, its check suite and its artifacts are a 404 over REST in both versions, and not found by `node(id:)`; the lists of runs, of jobs, of the commit's suites and check runs, and `Workflow.runs` have neither it nor its count. A second delete is a 404.
- [x] Leaves its workflow, though it was the only run, and the numbers of the runs that come next: none is given twice.
- [x] Is no check any more: the commit's rollup, a required check it was, `mergeStateStatus` and the merge queue read as if it had never run, in the domain and the projection alike. A pull request it alone held merges by its auto-merge.
- [x] Sends no webhook, as no event has such an action, and changes none that was sent or is owed.
- [x] Was over, or requested more than two weeks before (documented). Any other is refused by name, with nothing recorded. One that wasn't over has no more jobs or deadlines, and a report on it is refused.

A disabled workflow:

- [x] Reads `disabled_manually`, by its ID and its file, in the list of workflows and as `Workflow.state`, with a later `updated_at`, and `active` once enabled. Its runs read as before.
- [x] Starts no run: one told of is refused by name. Its runs that aren't over go on: jobs are queued, reports and cancels taken, and they can be deleted.
- [x] Sends no webhook. Disabled twice, or enabled when it is active, it is answered as the first time and nothing is recorded.

Both:

- [x] Who can write to the repository may, and an App with `actions` at write; a reader is a 403, and who can't see it a 404; an archived repository takes neither.
- [x] A saved log loads to the same bytes, and replays to the same state.
- [x] `gh run delete`, `gh workflow disable` and `gh workflow enable` work. REST and GraphQL agree after each write.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**Built.** `delete-workflow-run`, `disable-workflow` and `enable-workflow` in both versions, each one event: `workflow_run_deleted`, `workflow_disabled`, `workflow_enabled`. The rules and how sure each is: [the design](../../docs/actions.md#deleting-a-run-turning-a-workflow-off). `Workflow.state` and `updatedAt` follow over GraphQL, which has no mutation for any of the three. Contracts: "Prune old workflow runs and turn a workflow off", and gh's row has `run delete`, `workflow disable` and `workflow enable`.

**Decisions**

- **A deleted run takes its check suite and check runs with it** (believed, A11). The page doesn't mention them. So deleting one changes the rollup, a required check, auto-merge and a merge queue: the event is in `gateScope` and `MovesQueues`, whose webhooks (`merge_group` and what follows a landing) are the only ones it can cause.
- **Deletable** is over, or more than two weeks old, as the page says. The design had refused every run that isn't over. Any other is a 501, as the API's answer isn't known.
- **A run of a disabled workflow is refused**, a 422 at `/_twin/events`, not dropped: a harness that tells one has got GitHub wrong.
- **The same switch twice** is a 204 with nothing recorded (believed).
- **Run numbers**: the workflow keeps its last (`workflows.last_run_number`). The projection counted the runs there are, and would have given a deleted run's number again.
- `public_repo` is enough to delete a public repository's run, as the page asks for `repo` only of a private one. Its row in the table can't say so, and is listed in `TestScopeChecksAgreeWithTheTable`.

**Nothing saved stops loading**, so `v0.0.9.md` has no new entry.

**Assertions changed.** None.

**For later cards**

- **Re-runs**: refuse one of a disabled workflow (P), `workflow.disabled` in the domain. Every attempt goes with a deleted run (its `DELETE` is by the run's one suite today).
- **Workflow files and triggers**: a push to a disabled workflow starts nothing and isn't refused, so the follow-up has to ask `disabled` before it makes the event. A file no run has named could then be turned off too. `workflows.state` needs `deleted` and `disabled_inactivity` in its `CHECK`.
- **Logs and artifacts** go with a deleted run.

**The agreement suite**: nothing it selects, samples or skips changed. One write test and three bump cases are new. No mutants were run.

**With card 310 merged**: a workflow's state is decided once, in `prproj.Workflow.State`, for both APIs. `deleted` wins over `disabled_manually`, which is kept beside it (`workflows.state`, `switched_at`) and holds again if the file comes back. A workflow can be turned off before it ever ran, by its file. A fork's that never ran can be turned either way, after which its state is known. A deleted one can't, by name. A fork's workflow whose runs were all deleted has still run. The note above on `workflows.state` needing `deleted` no longer holds.

**Least sure**: that the check runs go with the run.
