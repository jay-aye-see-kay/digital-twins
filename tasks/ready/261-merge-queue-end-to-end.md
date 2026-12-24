# 261: The slice end to end

## Goal

Merge queue card 8 of [the list](../backlog/merge-queue-cards.md), as [the design](../../docs/merge-queue.md) has it. Card N of that list is ready card 253 + N.

## Context

The design is what this card checks and updates. Cards 256 to 260 say in their Outcomes what this card needs from them, and what none of them tested: the `enqueued` webhook's sender when auto-merge enqueues, whether `auto_merge_disabled` should be withheld by name then (Q83), and the `merge_group` deliveries after a jump and under `HEADGREEN`. Everything about the merge queue is believed, not captured.

## In scope

Depends on: 5, 6. After 7 if that is done.

A CI and a merge bot, both Apps, over both APIs, git and webhooks: five pull requests, one that conflicts, one that fails, one that never reports; the bot repairs and queues again. A consumer that reads the base's pushes sees one for each landing.

## Out of scope

Protection's own queue (card 9 of the list, only if a consumer needs it).

## Done when

- [ ] What "Done when" above says, and a [contract](../../docs/contracts.md) for the workflow.
- [ ] The gaps named in Context are tested or given a question.
- [ ] `tasks/milestones.md` and the design's "built" statements agree with what is served.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
