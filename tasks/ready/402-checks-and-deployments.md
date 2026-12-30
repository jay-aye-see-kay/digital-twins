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

- [ ] The area's tests are green, over REST and GraphQL.
- [ ] None of its state is left in Go maps.
