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

- [x] The area's tests are green, over REST and GraphQL: 48 of 63. The other 15 stop at another area's write ([which](../done/395-red-tests.md)).
- [ ] None of its state is left in Go maps. Nothing of this area asks them any more, but the old checks and effects of 399, 401, 403 and 406 still read them (below).

## Outcome

**In short.** Protection rules, rulesets and the merge queue are checked on the rows, and the queue lands, throws out and times out by follow-up and deadline. No expected answer of a test changed.

### The shape

- **[`check_rule.go`](../../internal/projection/prproj/check_rule.go)**: who may write a rule or a ruleset, and what each may say. A ruleset asks protection's functions, and says a refusal as its own (`prdomain.AsRuleset`). What needs no facts is a `Valid` in `prdomain`. `namedIDs` finds whom a list names, for the check and the change.
- **[`check_queue.go`](../../internal/projection/prproj/check_queue.go)**: getting in and out, and `queueNow`, a queue with entries as it is. Its `landing` and `timeout` say what it calls for. The follow-up, the two deadlines and the checks of the queue's own writes all ask those two.
- **Pure rules** beside the merge's: `Merging.QueueRefuses` (may it be enqueued) and `Merging.StillMet` (may it still land), with `QueueFits` (may a branch have this queue).
- **Auto-merge** enqueues where the base has a queue. A landing owes the deletion of each head (`owed`). One that can't be deleted any more, as another's went first, is left out, as before.
- **Merge groups and runs** (with 406): the queue's system stays before `run_starts`. When that notes a run that it can't start, or forgets one, it calls `missingChanged`, which works out the queues and the gate again. So an entry's state in the rows is right, and `groupWaits` is gone.
- **At one second**: a landing, a runner rule's report, a group's timeout, a run's end.

### What went

The old checks of all 11 types, the queue's part of `Follow` and `Wake`, and the old domain's second copies of the decision, the gate, signatures, conversations and the test merge, with the fields of `PullInfo` that compared them. Tests ask the rows (`reads_test.go`, `ReplayEach`).

### Beside main

Card 396's script, with rules, rulesets, queues, timeouts and mistakes in each: 78 runs, 9,506 writes taken and 9,418 refused, compared by answer, number, `next_due` and reads. **None differed.** Not in it: workflows that listen for a merge group (406).

In ms, main and then now: a ruleset 3.0 to 3.6 and 2.9 to 6.3; a pull request enqueued, reported on and landed, beside 60 rulesets, 81 to 98 and 91 to 106; a comment while 30 are queued 21 to 41 and 25.

### Tests changed

Three tests wrote rules that name who can't write, which nothing refused: their worlds now give them write (`TestWholeRuleIsStored`, `TestWholeRulesetIsStored`, `TestRuleSettingsNoRuleHasYet`). `TestMergeGatesOfTwoLayers` asked made-up layers, and now writes the rules.

### For the later cards

- **All**: `UnmodelledRule`, `UnmodelledRuleset`, `UnmodelledQueue`, `AsRuleset` and `ValidPattern` have a capital now.
- **399**: `KnowRules`, `KnowQueues`, `KnowAutoMerges` and `strandsAutoMerge` go with the checks of settings, visibility and plan. Ask `branch_rules`, `rulesets`, `auto_merges` and `merge_queue_entries`. That another default branch would have two queues is asked of `layersOf` with that branch, which is `prproj`'s.
- **401**: `checkRuleQueue` on the rows is there for `branch_renamed`. The old one, `checkQueue`, `awaitsAutoMerge` and `noAutoMergeInto` go with it (the last with 403's `pr_edited`).
- **403**: `MayDismiss` is pure and waits for `review_dismissed`; closing, a draft and a new base of a queued pull request are `prdomain.WhileQueued`.
- **406**: call `missingChanged` wherever `runs_not_started` changes. `standingQueue` in the old domain is for `groupTriggers` alone.
- **408**: once those are in, `rules`, `rulesets`, `queue`, `waiting` and `latestStatus` go, with `layers`, `runQueues`, `setRule` and `setRuleset`.
