# 406: Actions' runs

Depends on: 401, 402

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

Workflow runs, jobs, schedules, runner rules, artifacts and job tokens go by the one state.

## Context

The pattern is [396](396-github-thin-path.md)'s, and [395's list](../done/395-red-tests.md) has the area's red tests. `prdomain`: `actions_…`, `events_actions…`, `events_job_token`. Nearly all of it is follow-ups and deadlines. What a workflow file says is parsed once and may be cached, as text fixes it.

## In scope

- Every check, follow-up and deadline of the area over SQL, with the same refusals in the same order, folded with its change.
- What it kept in the Go maps, deleted, with the callbacks between domains (`On…`, `Know…`) that it no longer needs.
- A handler that works out again what the check decides may ask the check's own function instead, where that is less code.
- The order of what one write brings on stays: runs, deletions of merged heads, jobs, merges, then the queue.

- A long move of the clock leaves out surplus schedules, which `Omit` did. A `Deadline` isn't told how far the clock goes, so give it the time to look until, which [397](../done/397-buildkite-on-the-engine.md#outcome) wants for speed too. That Outcome has how the runner rules are used; a repository is a `Lane`.
- The example worlds without the lines of the twin's own that this area now makes, in the same order, so that no ID moves.

## Out of scope

- Another area's writes: where a check needs one's facts, read its rows.

## Done when

- [ ] The area's tests are green, over REST and GraphQL.
- [ ] None of its state is left in Go maps.
