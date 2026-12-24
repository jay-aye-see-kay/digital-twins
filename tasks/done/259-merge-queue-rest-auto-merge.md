# 259: REST's way in, and auto-merge

## Goal

Merge queue card 6 of [the list](../backlog/merge-queue-cards.md), as [the design](../../docs/merge-queue.md) has it. Card N of that list is ready card 253 + N.

## Context

The design is what this card builds and updates. Cards [256](../done/256-merge-queue-landing.md) and [257](../done/257-merge-queue-graphql.md) say in their Outcomes what this card needs from them. Everything about the merge queue is believed, not captured.

## In scope

Depends on: 4.

`merge-async` with `merge_action`, its results; the timeline's two events; the words of `PUT /merge`; the branch's rules. Auto-merge that enqueues, `autoMergeRequest` after it, and its refusals on such a branch.

Done when: `gh pr merge`'s calls work on a branch with a queue, ready or not; `merge-async` enqueues, answers queued already, and never reports the later merge.

## Out of scope

What the list gives to another card.

## Done when

- [x] What "Done when" above says, and a [contract](../../docs/contracts.md) for the workflow.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

Parallel: 259 with 260.

## Outcome

REST and auto-merge add to a merge queue, and `gh pr merge` works on a branch with one. Everything about GitHub is believed; [the design](../../docs/merge-queue.md#getting-in-and-out) says how it works.

**Built**

- `merge-async` enqueues where `merge_action` is `merge_queue`, or `default` and the base has a queue (`pullwrite.EnqueueAsync`): the 202, a result that stays `enqueued` whatever the queue does, and the 200 for one queued already.
- Auto-merge on a branch with a queue: enabling waits for what the queue asks, and the twin then appends a `pr_enqueued` with `auto`, by the enabler. `autoMergeRequest` is null from then on.
- `pr_enqueued` has `async` and `auto`. A merge request without a merge commit is an enqueued one (`merge_requests.merge_commit_sha` may be null).
- The words of `PUT /merge`, the branch's rules and the timeline's two events were there from cards 256 and 257, and are now in this card's workflow.
- Tests: `TestConsumerEnqueuesOverREST` and `TestConsumerMergesIntoAQueueWithGh` (both contracts; the second runs the pinned CLI), `TestAutoMergeIntoAQueueGraphQL`, and the domain's `TestAutoMergeEnqueues`, `TestAutoMergeOutlivesItsQueue`, `TestAutoMergeBesideAQueueRefused` and `TestAsyncEnqueueChecks`.

**Decided, where the design didn't say**

- Enabling auto-merge on a ready one adds it to the queue at once (Q16), from the pinned `gh pr merge --help`. The design refused it by name.
- The asked method isn't held against the repository's settings or a linear history, as the queue ignores it.
- The queue turned off while one waits leaves an ordinary auto-merge (Q84). No timeline event and no webhook says auto-merge ended when it enqueues (Q83).
- The 202 echoes `merge_method` as sent (Q80).

**Refused by name**

- `merge-async`: `merge_queue` without a queue and any request that would fail (Q18), `bypass_rules` with one that would enqueue (Q81).
- Auto-merge on one queued already (Q82); a queue given to a branch that auto-merge waits for, or such a pull request given a base with a queue (Q52); enqueuing by hand a ready one that still has auto-merge (Q42).
- `mergePullRequest` on a queued one, as before (Q54).

**Agreement suite**: `TestMergeQueueWritesReadBackAcrossAPIs` has more steps, an asynchronous merge and auto-merge, each compared over both APIs. What the suite selects, samples and skips elsewhere is as it was. No mutation run was made.

**Concurrency**: no new concurrent code. `TestConsumerEnqueuesOverREST` passed once with `-race`.

**Capture**: added to the [merge queue's](../backlog/capture-merge-queue.md).
