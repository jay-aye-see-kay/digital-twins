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

- [ ] What "Done when" above says, and a [contract](../../docs/contracts.md) for the workflow.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

Parallel: alone in the merge queue; with a card of another milestone.
