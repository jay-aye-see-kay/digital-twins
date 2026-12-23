# 227: Rulesets over REST

Depends on: 224.

## Goal

Rulesets over REST, as [the design](../../docs/rulesets.md) has it.

## Context

[Rulesets](../../docs/rulesets.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number (R1 to R19), registers a [contract](../../docs/contracts.md) for the workflow it serves, and takes what it builds off `ErrRulesetUnmodelled`'s one list and nothing else. Everything about rulesets is believed, not captured. In this card's text a bare card number below 16 that was missed in renumbering is the design's own numbering: add 223.

## In scope

`GET` (list and one), `POST`, `PUT`, `DELETE`. The command handlers in `rulewrite`, for GraphQL to share. Who sees `bypass_actors`, disabled rulesets, `current_user_can_bypass`. An App's grants.

## Out of scope

What the design gives to another card.

## Done when

- [ ] A created ruleset reads back.
- [ ] A partial `PUT` keeps the rest.
- [ ] Every viewer of the base world is in a table test.
- [ ] Answers pass the schemas of both versions.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
