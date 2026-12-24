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

- [ ] What "Done when" above says, and a [contract](../../docs/contracts.md) for the workflow.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

Parallel: 257 with 258.
