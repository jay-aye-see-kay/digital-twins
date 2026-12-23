# 229: A branch's rules, and history

Depends on: 227.

## Goal

A branch's rules, and history, as [the design](../../docs/rulesets.md) has it.

## Context

[Rulesets](../../docs/rulesets.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number (R1 to R19), registers a [contract](../../docs/contracts.md) for the workflow it serves, and takes what it builds off `ErrRulesetUnmodelled`'s one list and nothing else. Everything about rulesets is believed, not captured. In this card's text a bare card number below 16 that was missed in renumbering is the design's own numbering: add 223.

## In scope

`GET …/rules/branches/{branch}`, for a branch that isn't there too; `…/history` and `…/history/{version_id}`, from the ruleset's events.

## Out of scope

What the design gives to another card.

## Done when

- [ ] The list has every matching ruleset's rules uncombined, and no disabled one's or protection's.
- [ ] Each version reads as it stood.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
