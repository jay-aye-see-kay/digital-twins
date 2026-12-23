# 224: The ruleset model

Depends on: none.

## Goal

The ruleset model, as [the design](../../docs/rulesets.md) has it.

## Context

[Rulesets](../../docs/rulesets.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number (R1 to R19), registers a [contract](../../docs/contracts.md) for the workflow it serves, and takes what it builds off `ErrRulesetUnmodelled`'s one list and nothing else. Everything about rulesets is believed, not captured. In this card's text a bare card number below 16 that was missed in renumbering is the design's own numbering: add 223.

## In scope

The three events ([causes](../../docs/rulesets.md#causes)), the state by ID, conditions and which branches match, limits, the plan, the refused list. Projection tables for what a ruleset says. The story builder's `Ruleset`. An `active` or `disabled` ruleset is refused until its rules' effects are built, so this card serves only one with no rules, and tests the rest beneath that gate.

Files: new ones in `prdomain` and `prproj`, their module lists, `story`.

## Out of scope

What the design gives to another card.

## Done when

- [ ] A table test has each condition form against each kind of name.
- [ ] Every refused rule, target, mode and pattern is refused by name from a seed.
- [ ] A rename of an actor keeps them listed.
- [ ] A seed rebuilds the same.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
