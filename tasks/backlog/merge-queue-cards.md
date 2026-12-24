# Merge queue cards

[The merge queue](../../docs/merge-queue.md) is the design each of these builds and updates: a card turns its part from "will" to "does", and says there what it found otherwise. In order, for the main session to number. Card 248 made the list. Card N here is ready card 253 + N. 1 to 8 are done; [9](#9-protections-own-queue) waits for a consumer that needs it.

Every card also: takes its refusals from the design's open questions by number, registers a [contract](../../docs/contracts.md) for the workflow it serves, and ends with `mise run verify`. A ruleset with the rule stays refused until card 3, so 1 and 2 are tested beneath that gate.

```mermaid
flowchart LR
    c1[1 deadlines] --> c3[3 landing]
    c2[2 rule, entries, groups] --> c3
    c3 --> c4[4 GraphQL]
    c3 --> c5[5 webhooks]
    c4 --> c6[6 REST and auto-merge]
    c4 --> c7[7 jump and HEADGREEN]
    c5 --> c8[8 end to end]
    c6 --> c8
    c3 --> c9[9 protection's queue]
```

**Pairs that share no files** but the lists every card appends to and `docs/merge-queue.md` (different sections): 1 with 2, 4 with 5, 6 with 7. 5 can also run beside 6 or 7. 3 is alone: it touches the merge in the domain and the projection. 8 and 9 are alone, or with a card from another milestone.

## The first slice

### 1. Deadlines in the log

Depends on: none.

`eventlog.Waker` ([the decision](../../docs/merge-queue.md#time)): the log releases a domain's next deadline in time order with the schedule, at its own time, on a clock move, an append, a read, a load and a dry run; `next_due`, and the wall clock's background sender. No domain implements it yet: a made-up one in the tests does.

Done when: under each clock mode a deadline is made once, at its own second; one jump over several makes each in order, and those they bring on; an event before the deadline cancels or moves it; a saved log loads to the same bytes, and a seed without the deadline's event gets it; batches and rehearsals agree; `event-log.md` has the mechanism, moved from the design.

Files: `eventlog`, its tests, `internal/server`'s status, `event-log.md`.

### 2. The rule, entries and groups

Depends on: none.

The rule's parameters in the ruleset model and in both APIs, with GitHub's 422s, still on the refused list. `pr_enqueued` and `pr_dequeued`, readiness from the layers, the pure plan: which entries have a group, on which parent, `ALLGREEN`, conflicts, failures, positions and states. The groups' commits by the queue's method, and their branches. Projection tables; the story builder's `Queue` with a way to report on a group without knowing its SHA. What is held while queued: pushes to the head (GH006), and Q13's by name.

Done when: a table test of the plan has each of the docs' three worked examples; the domain and the projection agree after every event; a clone has the group's branch, at the commit the API gives.

Files: `prdomain` (new files, `ruleset*.go`), `prproj` (new files, `ruleset*`), `rulewrite`, `story`, `gitmodel` if a merge there can't take a parent.

### 3. Landing and removal

Depends on: 1, 2.

`merge_group_merged` through `Follow` and `Wake`, `merge_group_timed_out`, the minimum, the maximum and the wait, removals with their reasons, requirements asked again at the landing, the built-in App. The merge by hand refused at every door, a bypass's direct merge and the rebuild after it. `merge_queue` off the refused list, for `ALLGREEN` without `jump`.

Done when: two entries land with one move of the base; a failed one in front is removed and the one behind passes on a new commit; a group nobody reports on times out when the clock is moved, and not before; a queue without required checks lands at once; a saved log of each loads the same.

Files: `prdomain`'s and `prproj`'s merge, auto-merge and rules; `pullwrite`; `orgproj`'s built-in Apps.

### 4. The queue over GraphQL

Depends on: 3.

The two mutations with their refusals; `mergeQueue`, its entries and configuration, `mergeQueueEntry`, `isInMergeQueue`, `isMergeQueueEnabled`; the two timeline events; the rule's parameters in `RuleParameters` and the input; `node(id:)`. Not the two estimates.

Done when: every field in scope resolves or is refused as the design says. The agreement suite's selection changes: say so in the Outcome.

### 5. The webhooks

Depends on: 3.

`merge_group` with its permission, `pull_request`'s `enqueued` and `dequeued`, `push` for the groups' branches and one for a landing, senders and order; `merge_queue_enforcement_level` stays `off` until card 9.

Done when: every payload passes GitHub's schemas; an App that tests on `checks_requested` and reports on `head_sha` sees its pull request land, with no other help.

### 6. REST's way in, and auto-merge

Depends on: 4.

`merge-async` with `merge_action`, its results; the timeline's two events; the words of `PUT /merge`; the branch's rules. Auto-merge that enqueues, `autoMergeRequest` after it, and its refusals on such a branch.

Done when: `gh pr merge`'s calls work on a branch with a queue, ready or not; `merge-async` enqueues, answers queued already, and never reports the later merge.

### 7. Jumping, and HEADGREEN

Depends on: 4.

`jump`, by admins, with every group built again. `HEADGREEN`, and with it a failed entry that lands with a passing one. Both refused by name until then.

Done when: the plan's table test has both, with a maximum smaller than what is built.

### 8. The slice end to end

Depends on: 5, 6. After 7 if that is done.

A CI and a merge bot, both Apps, over both APIs, git and webhooks: five pull requests, one that conflicts, one that fails, one that never reports; the bot repairs and queues again. A consumer that reads the base's pushes sees one for each landing.

## After it

### 9. Protection's own queue

Depends on: 3. Only if a consumer needs it: a ruleset gives the same queue.

`merge_queue` in a protection rule's event, from a seed or `/_twin/events` only; who gets past (Q5); an API's write of such a rule refused by name (Q4); `merge_queue_enforcement_level` in the webhook.

## Not carded, and why

- **`estimatedTimeToMerge`** and the queue's own: GitHub's forecast, whose rule no document gives. `later` in scope.
- **A delay before a group is built**: a [consistency setting](../../docs/consistency.md), when a consumer is seen to trip on it.
- **Stacked pull requests** in a queue: no stacks here.
- **[The capture](capture-merge-queue.md)**: when the lab's admin is back.
