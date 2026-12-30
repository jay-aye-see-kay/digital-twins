# 405: Rules, merging and the merge queue

Depends on: 401, 402, 403

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

Branch protection, rulesets, merges, auto-merge and the merge queue are decided on the one state, timeouts included.

## Context

The pattern is [396](396-github-thin-path.md)'s, and [395's list](../done/395-red-tests.md) has the area's red tests. `prdomain`: `protection`, `events_rule`, `ruleset…`, `events_ruleset`, `layers`, `bypass`, `pattern`, `pushers`, `signatures`, `codeowners`, `gate`, `decide`, `merge…`, `auto_merge`, `queue…`, `events_queue`. Largest and most tightly bound of the areas: `prproj` already derives a gate and the rules in force, so ask those rows before writing a query.

## In scope

- Every check, follow-up and deadline of the area over SQL, with the same refusals in the same order, folded with its change.
- What it kept in the Go maps, deleted, with the callbacks between domains (`On…`, `Know…`) that it no longer needs.
- A handler that works out again what the check decides may ask the check's own function instead, where that is less code.
- One gate, not one for the check and one for the read.

- The example worlds without the lines of the twin's own that this area now makes, in the same order, so that no ID moves.

## Out of scope

- Another area's writes: where a check needs one's facts, read its rows.

## Done when

- [ ] The area's tests are green, over REST and GraphQL.
- [ ] None of its state is left in Go maps.
