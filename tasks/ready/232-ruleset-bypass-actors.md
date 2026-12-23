# 232: Bypass actors

Depends on: 230.

## Goal

Bypass actors, as [the design](../../docs/rulesets.md) has it.

## Context

[Rulesets](../../docs/rulesets.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number (R1 to R19), registers a [contract](../../docs/contracts.md) for the workflow it serves, and takes what it builds off `ErrRulesetUnmodelled`'s one list and nothing else. Everything about rulesets is believed, not captured. In this card's text a bare card number below 16 that was missed in renumbering is the design's own numbering: add 223.

## In scope

`always` and `pull_request`, for each kind of actor: at the merge, at each door, beside protection's own exemptions; the notice after a bypassed push; `viewerCanMergeAsAdmin`; `merge-async`.

## Out of scope

What the design gives to another card.

## Done when

- [ ] One table test has each actor and mode against each block, at a merge and at an update, with one ruleset and with a second that doesn't list them.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
