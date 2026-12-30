# 406: Actions' runs

Depends on: 396

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

Workflow runs, jobs, schedules, runner rules, artifacts and job tokens go by the one state.

## Context

The pattern is [396](../done/396-github-thin-path.md)'s, and [395's list](../done/395-red-tests.md) has the area's red tests. `prdomain`: `actions_…`, `events_actions…`, `events_job_token`. Nearly all of it is follow-ups and deadlines. What a workflow file says is parsed once and may be cached, as text fixes it.

## In scope

- Every check, follow-up and deadline of the area over SQL, with the same refusals in the same order, folded with its change.
- From [405](../done/405-rules-merges-queue.md#for-the-later-cards): call `missingChanged` wherever `runs_not_started` changes. The old `standingQueue`, `releases` and `movers` are for your triggers alone, and go with them.
- From [400](../done/400-issues-and-comments.md): once the old triggers go, the labels, milestones, assignees, comments, reasons and types in the Go maps go, with `OnUnassigned`. Its `checkedIssue` and your `issueNow` read one row: keep one.
- What it kept in the Go maps, deleted, with the callbacks between domains (`On…`, `Know…`) that it no longer needs.
- A handler that works out again what the check decides may ask the check's own function instead, where that is less code.
- The order of what one write brings on stays: runs, deletions of merged heads, jobs, merges, then the queue.

- A long move of the clock leaves out surplus schedules, which `Omit` did. A `Deadline` isn't told how far the clock goes, so give it the time to look until, which [397](../done/397-buildkite-on-the-engine.md#outcome) wants for speed too. That Outcome has how the runner rules are used; a repository is a `Lane`.
- **First, and merged by itself**: that change of `Deadline`. It is told until when to look, and offers a time with a function that makes the draft, for all three twins. A rule that has a job costs every write 0.12 ms on GitHub's twin without it.
- A push's runs, their jobs, ends and rules are done ([396](../done/396-github-thin-path.md#for-the-later-cards)). Left: the other triggers, runs that come later, environments (`RunNow` is where they go), reruns, artifacts, logs, and starting runs being there twice, about 1,000 lines. Comments that begin with `// 406:` are for you.
- Merge groups' runs: the queue's system runs before `run_starts`, and an entry's state is mended as it is read (`groupWaits`). Settle the order with 405.

## Out of scope

- Another area's writes: where a check needs one's facts, read its rows.

## Done when

- [x] The area's tests are green, over REST and GraphQL, but for six that wait for 402 and 403 ([below](#for-the-later-cards)).
- [ ] None of its state is left in Go maps: check suites with their jobs, and job tokens, are still there for the old checks of others.

## Outcome

Every check, follow-up and deadline of workflow runs goes by rows, in `internal/projection/prproj`. The change of `Deadline` came first, by itself: rules on Buildkite's twin take 34 to 48% less.

**The shape**

- **What starts runs is asked once a write, by one system** (`run_starts.go`): `happened.triggers` says what the write did, whatever its type (`run_triggers.go`, `run_triggers_other.go`), and each trigger looks at the workflow files of its commit. A run it can start is a row of `owed`, one it can't is one of `runs_not_started`.
- **What the rows no longer say after a write is kept during it**, as one row of `was_before` (`run_before.go`): the title before an edit, a label that is deleted.
- **What time brings on is a row with when**: `held_runs` (`run_held.go`), and `schedules` (`run_schedules.go`) with each file's next time.
- **A run keeps the contexts it started with**, as JSON (`workflow_runs.hand`), and hands them to a runner (`JobHandOff`).
- **Environments** (`run_environments.go`): `RunNow` has a job's environment and its reviews, and says when it may go on.
- **Order**: `run_steps`, `run_starts`, `schedules`, `landed_heads`, as a run that ends starts those of `workflow_run` in the same write. `workflow_files` comes before them.
- A run is planned after those owed before it, so that its number is right.

**What went**: the old triggers, schedules, held runs, groups, artifacts, logs and dispatches; `standingQueue`, `OnPublished`, `OnApplied`, `RunDelay`, `Omitter`, and `Follow` and `Wake`. `WorkflowRunsDismissed` is `prdomain`'s now. Of issues ([400](../done/400-issues-and-comments.md#for-the-later-cards)) the old domain only counts the numbers and has a pull request's own facts; labels, milestones, assignees, comments and `OnUnassigned` are gone, and `checkedIssue` is the one row that checks and triggers read.

**How it was checked**: beside the area's tests, the same random writes to main's binary and this one, comparing every answer, event count and what is read. It found two differences, both mended: the order in which unknown members of a dispatch's payload are named, and the number of a run planned beside another. A world was left at the first `inactive` deployment status that made the counts differ, as that is 402's.

### Behaves otherwise than main

- **A refused write takes back what fell due just before it**, as they are one transaction. What fell due is made by the next write or move of the clock. `TestRulesBesideAHand` moves the clock first for it.
- `github-runner` asks for `/_twin/status` five times a second in place of waiting for an event by its type.

### For the later cards

- **402** makes green: TestJobDeploys, TestConsumerDeploysByAWorkflow (an earlier deployment turns `inactive`), TestActionsRerequested, TestActionsRerequest, TestActionsMakesItsOwn, TestRunsWithAJobsCheckRun (suites and re-requests), TestJobTokenBounds (`status_posted` with a job's token). The checks of a job's own deployment are done (`checkJobsDeployment`, `madeForJob`), and environments' reviews.
- **402 can delete** what `events_actions.go` still applies to the old check suites, once suites, re-requests and the old `gate.go` ask the rows.
- **403**: TestConsumerSeesAPullMergedAnotherWay (reopening).
- **399**: TestJobTokenPermissions (Actions' settings). `movers`, `trackHeads` and `autoMergeEnded` stay for its `strandsAutoMerge`, and go with it.
- **The last card with an old check of an App's or a job's access** deletes `JobTokenIssued.apply` and what `orgdomain/job_token.go` keeps of tokens.
- **408**: what is slower than main is on its list.
- A card that adds a write that a workflow can listen for says so in `happened.triggers`, with what is gone after the write in `was_before`.
