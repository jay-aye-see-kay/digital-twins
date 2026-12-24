# 248: Design the merge queue

Depends on: 232.

## Goal

A design for GitHub's merge queue in the twin, as [rulesets](../../docs/rulesets.md) and [packages](../../docs/packages.md) were designed before they were built: a doc, the scope move, and a list of cards.

## Context

[The idea](../backlog/merge-queue.md) says what is known. It waited on rulesets, whose `merge_queue` rule is how an API turns a queue on, and which are now built (cards 224 to 238). [Auto-merge](../done/222-auto-merge.md) shows how the twin makes an event of its own.

## In scope

- `docs/merge-queue.md`: the model (causes, what is derived, what the twin does by itself and when on the simulated clock), the group's branch and its merges, required checks on a group, `merge_group` and the pull request's queue webhooks, how it reads over REST and GraphQL, refusals, open questions numbered Q1 on, sources.
- The `merge_queue` rule's parameters, and what turning the queue on by branch protection (UI only) means for a seed.
- The scope move for milestone 6 in `internal/scope` and the generated lists.
- `tasks/backlog/merge-queue-cards.md`: the cards in order, with dependencies and which can run in parallel. A capture idea.

## Out of scope

Building any of it.

## Done when

- [ ] Every rule in the doc is labelled with its source, and nothing is called captured.
- [ ] Decisions that are the human's are listed at the top of the report, not made silently.
- [ ] `mise run verify` passes.
