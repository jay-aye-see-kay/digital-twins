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

- [ ] What "Done when" above says, and a [contract](../../docs/contracts.md) for the workflow.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

Parallel: 259 with 260.
