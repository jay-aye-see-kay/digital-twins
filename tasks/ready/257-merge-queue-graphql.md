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

- [ ] What "Done when" above says, and a [contract](../../docs/contracts.md) for the workflow.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

Parallel: 257 with 258.
