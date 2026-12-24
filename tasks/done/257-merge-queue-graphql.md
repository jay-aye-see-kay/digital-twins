# 257: The queue over GraphQL

## Goal

Merge queue card 4 of [the list](../backlog/merge-queue-cards.md), as [the design](../../docs/merge-queue.md) has it. Card N of that list is ready card 253 + N.

## Context

The design is what this card builds and updates. [Card 256](../done/256-merge-queue-landing.md) says in its Outcome what this card needs from it. Everything about the merge queue is believed, not captured.

## In scope

Depends on: 3.

The two mutations with their refusals; `mergeQueue`, its entries and configuration, `mergeQueueEntry`, `isInMergeQueue`, `isMergeQueueEnabled`; the two timeline events; the rule's parameters in `RuleParameters` and the input; `node(id:)`. Not the two estimates.

Done when: every field in scope resolves or is refused as the design says. The agreement suite's selection changes: say so in the Outcome.

## Out of scope

What the list gives to another card.

## Done when

- [x] What "Done when" above says, and a [contract](../../docs/contracts.md) for the workflow.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

Parallel: 257 with 258.

## Outcome

- **Built.** `enqueuePullRequest` and `dequeuePullRequest`; `Repository.mergeQueue(branch:)`, `PullRequest.mergeQueue` and `mergeQueueEntry`, with the queue's configuration and its entries in pages; `AddedToMergeQueueEvent` and `RemovedFromMergeQueueEvent` on the timeline, with a reason for each way out that has a known word; `node(id:)` of a queue, an entry and both events. The rule's parameters, `isInMergeQueue` and `isMergeQueueEnabled` were there from cards 255 and 256. The contract is "Queue pull requests over GraphQL".
- **Refused in GitHub's words**: queued already, another head, a conflict, a rule that isn't met, an App without `contents:write`. **By name**: a draft, a closed one, no queue (Q17), `jump` (Q7), one not queued and the author without write (Q15), and what card 255 refuses (Q41 to Q43, Q50, Q51). Of a field alone: `enqueuer` where it was no user (Q19), `reason` for a queue turned off or a bypass (Q12), and the two estimates.
- **Decided, where the design didn't say**, each an open question now: an event's `mergeQueue` is that of the branch it was then, refused by name once that has none (Q60); `dequeuePullRequest` answers the entry as it last stood (Q61); a user without write is refused by name (Q62); an App reads a queue without a permission of its own (Q63). A removal's `enqueuer` is who took it out, as the schema describes it. A cursor of `entries` is of the entry, not its position. An entry that lands in its own request is still answered as `QUEUED`.
- **Projection.** The two timeline rows now have the queue's branch as their `name`. No event's shape changed, and no seed file.
- **The agreement suite selects more**: the pull request timeline entity asks for the two merge queue events, in every world and for every viewer; a writes test sends the two mutations and compares both pull requests, their timelines, and the repository's refs and pull requests after each step, an entry's commits with the refs of its group, and the queue's configuration with REST's `rules/branches`. `PullRequest.mergeQueue`, `PullRequest.mergeQueueEntry` and `Repository.mergeQueue` have reasons in the coverage lists, being GraphQL only. Nothing is skipped or sampled anew. The mutation gate hasn't been run.
- **For card 259**: the two mutations take what the domain refuses through `queueRefusals`; `merge-async` can read `prproj.Reader.PullQueueEntry`. **For card 260**: `QueueEntries` pages by the order of enqueuing, which is the queue's only while nothing jumps, so `jump` needs another key there; `MergeQueueEntry.jump` and `HEADGREEN` in `configuration` read back already.
- No new concurrent code. The workflow test passed once with `-race`.
