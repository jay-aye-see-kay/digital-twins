# 225: The layers

Depends on: none.

## Goal

The layers, as [the design](../../docs/rulesets.md) has it.

## Context

[Rulesets](../../docs/rulesets.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number (R1 to R19), registers a [contract](../../docs/contracts.md) for the workflow it serves, and takes what it builds off `ErrRulesetUnmodelled`'s one list and nothing else. Everything about rulesets is believed, not captured. In this card's text a bare card number below 16 that was missed in renumbering is the design's own numbering: add 223.

## In scope

A refactor with no change of behaviour. `Layer`, `RuleSource`, `layers(branch)` with protection's one layer; every gate, `held`, `WhoPasses`, `Violations`, `reviewAsks`, `gateRequirements`, `MayDismiss` and stale dismissal take the list; `Violation.From`. `LayersFor` for the APIs. In SQL `branch_layers` and `branch_asks`, which the decision and gate systems read. [What the functions need](../../docs/rulesets.md#what-the-decision-functions-need).

Files: `prdomain`'s `update`, `bypass`, `merge`, `decide`, `gate`, `signatures`, `conversations`, `dismissers`, `pushers`, `auto_merge`; `prproj`'s `decision`, `gate`, `read_protection`, `read_branch`; the callers of `RuleFor` in `pullwrite` and `graphql`.

## Out of scope

What the design gives to another card.

## Done when

- [ ] No existing test changes but for the signatures it calls.
- [ ] Unit tests give each function two layers and find [the strictest of each](../../docs/rulesets.md#how-they-combine).
- [ ] The domain and the projection agree for them.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
