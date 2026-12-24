# 256: Landing and removal

Depends on: 254, 255.

## Goal

Merge queue card 3 of [the list](../backlog/merge-queue-cards.md), as [the design](../../docs/merge-queue.md) has it. Card N of that list is ready card 253 + N.

## Context

The design is what this card builds and updates. Cards [254](../done/254-log-deadlines.md) and [255](../done/255-merge-queue-entries-groups.md) say in their Outcomes what this card needs from them: `Wake` must stop offering an event once it is recorded, the queue's check refuses a timeout before its deadline, the domain must keep a group's build time, removals need storing, and the test-only gate (`AllowMergeQueue`, `WithMergeQueue`, `Config.MergeQueue`) goes. Everything about the merge queue is believed, not captured.

## In scope

Depends on: 1, 2.

`merge_group_merged` through `Follow` and `Wake`, `merge_group_timed_out`, the minimum, the maximum and the wait, removals with their reasons, requirements asked again at the landing, the built-in App. The merge by hand refused at every door, a bypass's direct merge and the rebuild after it. `merge_queue` off the refused list, for `ALLGREEN` without `jump`.

Done when: two entries land with one move of the base; a failed one in front is removed and the one behind passes on a new commit; a group nobody reports on times out when the clock is moved, and not before; a queue without required checks lands at once; a saved log of each loads the same.

Files: `prdomain`'s and `prproj`'s merge, auto-merge and rules; `pullwrite`; `orgproj`'s built-in Apps.

## Out of scope

What the list gives to another card.

## Done when

- [x] What "Done when" above says, and a [contract](../../docs/contracts.md) for the workflow.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

Parallel: alone in the merge queue; with a card of another milestone.

## Outcome

- **Built.** `merge_queue` with `ALLGREEN` is off the refused list, and the test-only gate is gone. Three events the twin makes itself, by the built-in `github-merge-queue[bot]`: `merge_group_merged` (one move of the base for all it lands), `merge_group_timed_out`, and `merge_group_refused`, which the design didn't have: what is asked at the landing can change through an event of the organisation domain, or at a deadline, so no pull request event decides that removal. The head branches go after a landing by a `head_ref_deleted` each, by who enqueued it. Merges and pushes by hand are held over REST, GraphQL and git, a bypass gets past, and the groups are built again. `isMergeQueueEnabled` and `isInMergeQueue` are real.
- **Decided, where the design didn't say.** A force push is a push, and held as one (the design had it as not this rule's). A deadline's own second is still in time. The head's checks and `BEHIND` aren't asked at the landing (Q53). A queue that can't tell stands still rather than guess.
- **Refused by name.** Stacks (Q50), heads that can't be deleted (Q51), auto-merge beside a queue until card 259 (Q52), `mergePullRequest` of one queued (Q54), and `merge-async` on a branch with a queue, besides what the design refuses.
- **Events.** No change to an existing event's shape; three new types, which a seed may have only as the twin would make them. No seed file changed.
- **The agreement suite selects more**: `MergeQueueParameters`' seven fields in each ruleset's and rule's parameters, a `merge_queue` rule among the rulesets written, and bump cases for the three events, two of them brought by the clock. Nothing is skipped or sampled anew. The mutation gate hasn't been run.
- **Tests.** `prproj`'s replay now calls its check after each event the twin makes itself too, not only after what brought it on.
- **Webhooks** are as they must be for the twin to start: a landing's `closed` is withheld by name, as are the entries' and groups' own (card 258). The landing's `push` is delivered.
- No new concurrent code: the queue runs in the log's own tick, and the deadlines through card 254's. The workflow test passed once with `-race`.
