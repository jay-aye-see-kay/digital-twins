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

- [ ] The area's tests are green, over REST and GraphQL.
- [ ] None of its state is left in Go maps.
