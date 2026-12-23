# 228: Pull requests and updates

Depends on: 226.

## Goal

Pull requests and updates, as [the design](../../docs/rulesets.md) has it.

## Context

[Rulesets](../../docs/rulesets.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number (R1 to R19), registers a [contract](../../docs/contracts.md) for the workflow it serves, and takes what it builds off `ErrRulesetUnmodelled`'s one list and nothing else. Everything about rulesets is believed, not captured. In this card's text a bare card number below 16 that was missed in renumbering is the design's own numbering: add 223.

## In scope

`pull_request` with reviews, conversations, dismissers and `allowed_merge_methods`, and `update`, at the merge and at every update; `mergeStateStatus`, `reviewDecision`, auto-merge; the merge's words. Not `required_reviewers`.

## Out of scope

What the design gives to another card.

## Done when

- [ ] Two rulesets and a protection rule with different counts hold a merge until the highest is met.
- [ ] `update` alone blocks a merge and reads `BLOCKED`.
- [ ] The domain and the projection agree after every event.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
