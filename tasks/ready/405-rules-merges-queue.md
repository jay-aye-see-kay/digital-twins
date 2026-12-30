# 405: Rules, merging and the merge queue

Depends on: 396

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

Branch protection, rulesets, merges, auto-merge and the merge queue are decided on the one state, timeouts included.

## Context

The pattern is [396](../done/396-github-thin-path.md)'s, and [395's list](../done/395-red-tests.md) has the area's red tests. `prdomain`: `protection`, `events_rule`, `ruleset…`, `events_ruleset`, `layers`, `bypass`, `pattern`, `pushers`, `signatures`, `codeowners`, `gate`, `decide`, `merge…`, `auto_merge`, `queue…`, `events_queue`. Largest and most tightly bound of the areas: `prproj` already derives a gate and the rules in force, so ask those rows before writing a query.

## In scope

- Every check, follow-up and deadline of the area over SQL, with the same refusals in the same order, folded with its change.
- What it kept in the Go maps, deleted, with the callbacks between domains (`On…`, `Know…`) that it no longer needs.
- A handler that works out again what the check decides may ask the check's own function instead, where that is less code.
- Merges, auto-merge without a queue, the head's deletion and one gate are done ([396](../done/396-github-thin-path.md#for-the-later-cards)). Left: the checks of protection and rulesets, and the queue with its groups, landings and timeouts. Comments that begin with `// 405:` are for you.
- Merge groups' runs: the queue's system runs before `run_starts`, and an entry's state is mended as it is read (`groupWaits`). Settle the order with 406.

## Out of scope

- Another area's writes: where a check needs one's facts, read its rows.

## Done when

- [ ] The area's tests are green, over REST and GraphQL.
- [ ] None of its state is left in Go maps.
