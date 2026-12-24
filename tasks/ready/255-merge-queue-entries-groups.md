# 255: The rule, entries and groups

## Goal

Merge queue card 2 of [the list](../backlog/merge-queue-cards.md), as [the design](../../docs/merge-queue.md) has it. Card N of that list is ready card 253 + N.

## Context

The design is what this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number and registers a [contract](../../docs/contracts.md) if it serves a workflow. Everything about the merge queue is believed, not captured. A ruleset with the `merge_queue` rule stays refused until card 3 (256), so this card is tested beneath that gate.

## In scope

Depends on: none.

The rule's parameters in the ruleset model and in both APIs, with GitHub's 422s, still on the refused list. `pr_enqueued` and `pr_dequeued`, readiness from the layers, the pure plan: which entries have a group, on which parent, `ALLGREEN`, conflicts, failures, positions and states. The groups' commits by the queue's method, and their branches. Projection tables; the story builder's `Queue` with a way to report on a group without knowing its SHA. What is held while queued: pushes to the head (GH006), and Q13's by name.

Done when: a table test of the plan has each of the docs' three worked examples; the domain and the projection agree after every event; a clone has the group's branch, at the commit the API gives.

Files: `prdomain` (new files, `ruleset*.go`), `prproj` (new files, `ruleset*`), `rulewrite`, `story`, `gitmodel` if a merge there can't take a parent.

## Out of scope

What the list gives to another card.

## Done when

- [ ] What "Done when" above says.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

Parallel: 254 with 255.
