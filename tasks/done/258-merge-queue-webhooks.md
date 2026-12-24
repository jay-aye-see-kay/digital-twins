# 258: The webhooks

## Goal

Merge queue card 5 of [the list](../backlog/merge-queue-cards.md), as [the design](../../docs/merge-queue.md) has it. Card N of that list is ready card 253 + N.

## Context

The design is what this card builds and updates. [Card 256](../done/256-merge-queue-landing.md) says in its Outcome what this card needs from it. Everything about the merge queue is believed, not captured.

## In scope

Depends on: 3.

`merge_group` with its permission, `pull_request`'s `enqueued` and `dequeued`, `push` for the groups' branches and one for a landing, senders and order; `merge_queue_enforcement_level` stays `off` until card 9.

Done when: every payload passes GitHub's schemas; an App that tests on `checks_requested` and reports on `head_sha` sees its pull request land, with no other help.

## Out of scope

What the list gives to another card.

## Done when

- [x] What "Done when" above says, and a [contract](../../docs/contracts.md) for the workflow.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

Parallel: 257 with 258.

## Outcome

An App is told of a merge queue, and can be the CI it waits for. Everything about GitHub here is believed: the pinned schemas and [the design](../../docs/merge-queue.md#webhooks), which says how it works.

**Built**

- `merge_group` `checks_requested` and `destroyed` (`webhook/family_merge_group.go`, `rest/payload_merge_group.go`), with Merge queues: read.
- `pull_request` `enqueued`, `dequeued` with its reason for every way out, and a landing's `closed`, which was withheld.
- A `push` for each group's branch made or deleted. A landing's one push of the base was there, and is now tested.
- `prdomain.MovesQueues`: the event types that can move a queue, which is most that move a branch, report a check or change a rule. The webhooks compare the queues before such an event and after (`prproj/read_queue_state.go`); the reasons are the removals on the timeline. `TestMergeQueueAgrees` and `TestMergeQueueLands` hold the list to what happens.
- `Notice.Sender`, for what the queue's bot does because of somebody else's event, and `also`, for a second rule of one family on one event type.
- Tests: `TestAppLandsAMergeQueue` (the contract, and the card's own test), `TestMergeQueueWebhooks` (each way out, step by step), `TestMergeQueueWebhookAudience`, `TestMergeQueueWebhookMethods`.

**Decided, where the design didn't say**

- **`merge_group` is an App's alone**: the description's `supported-webhook-types` has no other, so an own webhook that names it is refused, and `*` doesn't bring it (`WebhookEvent.AppsOnly`).
- The bot sends a group's `push` and every `dequeued` nobody asked for, whoever's report or merge brought it on (Q22).
- `destroyed` is `invalidated` whenever the pull request stays, a base moved by a bypass included, and `dequeued` whenever it leaves without landing (Q71).
- A landing's commits aren't `distinct` in its push (Q72).
- Several groups' branches made in one event are pushed one after another, so the second has commits the first brought.
- A group that comes and goes within one event sends nothing.

**Withheld, by name**

- `create` and `delete` of a group's branch (Q70).
- The push that makes a group's branch, where another branch had some of its commits: behind another group, and always with the method `MERGE`. That is the existing W51, so **a CI that builds pushes instead of `merge_group` hears only of the front group, with `SQUASH` or `REBASE`**.
- `check_suite` `requested` for a group's branch (W36), and the issues a landing closes (W88), as before.

**Webhook schemas.** `check_suite`'s own list of an App's permissions lacks `merge_queues`, which the description's `app-permissions` has: in `corrected.txt`.

**Agreement suite**: nothing it selects, samples or skips changed. No event's shape or seed file changed.

**Concurrency**: no new concurrent code. The new server tests passed once with `-race`.

**Capture**: added to the [merge queue's](../backlog/capture-merge-queue.md).
