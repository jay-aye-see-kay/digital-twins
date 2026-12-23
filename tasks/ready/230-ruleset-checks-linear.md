# 230: Required checks and a linear history

Depends on: 228.

## Goal

Required checks and a linear history, as [the design](../../docs/rulesets.md) has it.

## Context

[Rulesets](../../docs/rulesets.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number (R1 to R19), registers a [contract](../../docs/contracts.md) for the workflow it serves, and takes what it builds off `ErrRulesetUnmodelled`'s one list and nothing else. Everything about rulesets is believed, not captured. In this card's text a bare card number below 16 that was missed in renumbering is the design's own numbering: add 223.

## In scope

`required_status_checks`, with `strict` and `do_not_enforce_on_create`, and `required_linear_history`, at the merge, an update and a creation; `isRequired`; the words where a push is told of the pull request and the checks both.

## Out of scope

What the design gives to another card.

## Done when

- [ ] The union of two rulesets' and protection's checks holds a merge, words included.
- [ ] A new branch is held or not by `do_not_enforce_on_create`.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
