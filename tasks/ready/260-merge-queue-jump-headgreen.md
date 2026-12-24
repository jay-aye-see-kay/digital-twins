# 260: Jumping, and HEADGREEN

## Goal

Merge queue card 7 of [the list](../backlog/merge-queue-cards.md), as [the design](../../docs/merge-queue.md) has it. Card N of that list is ready card 253 + N.

## Context

The design is what this card builds and updates. Cards [256](../done/256-merge-queue-landing.md) and [257](../done/257-merge-queue-graphql.md) say in their Outcomes what this card needs from them. Everything about the merge queue is believed, not captured.

## In scope

Depends on: 4.

`jump`, by admins, with every group built again. `HEADGREEN`, and with it a failed entry that lands with a passing one. Both refused by name until then.

Done when: the plan's table test has both, with a maximum smaller than what is built.

## Out of scope

What the list gives to another card.

## Done when

- [ ] What "Done when" above says, and a [contract](../../docs/contracts.md) for the workflow.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

Parallel: 259 with 260.
