# 231: Rulesets over GraphQL

Depends on: 229.

## Goal

Rulesets over GraphQL, as [the design](../../docs/rulesets.md) has it.

## Context

[Rulesets](../../docs/rulesets.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number (R1 to R19), registers a [contract](../../docs/contracts.md) for the workflow it serves, and takes what it builds off `ErrRulesetUnmodelled`'s one list and nothing else. Everything about rulesets is believed, not captured. In this card's text a bare card number below 16 that was missed in renumbering is the design's own numbering: add 223.

## In scope

`Repository.ruleset` and `rulesets`, `Ref.rules`, `node(id:)`, the rule parameters, conditions and bypass actors in scope. Agreement with REST.

## Out of scope

What the design gives to another card.

## Done when

- [ ] Every field in scope resolves or is refused as [the design](../../docs/rulesets.md#reading-and-writing) says, and the agreement suite compares rulesets. Its selection changes: say so in the Outcome.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
