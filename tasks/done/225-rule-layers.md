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

- [x] No existing test changes but for the signatures it calls.
- [x] Unit tests give each function two layers and find [the strictest of each](../../docs/rulesets.md#how-they-combine).
- [x] The domain and the projection agree for them.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

A branch's requirements are a list of layers, with its protection rule the only one an event makes. No behaviour changed.

- **Domain** (`layers.go`): `Layer`, `RuleSource`, `RulesetExtras`, `layers(branch)`, `AsksOf` (the strictest of each), `Holding` (which layers hold an actor) and `RequiredOnce`. Every merge gate goes through `held`, which asks the block of all the layers, then of those that hold the actor. `Violations` works layer by layer and says `From`. A ruleset's own parts (`Creation`, `Update` and `ChecksNotOnCreate` in `Violations`, `Methods` in `MethodAllowed`, two bypass lists in `WhoPasses`) are there and tested; no event sets them.
- **Projection** (`apply_layers.go`, `read_layers.go`): the `branch_layers` system and table, the views `branch_asks` and `branch_layer_checks`, and `Reader.LayersFor` in place of `RuleFor`.
- **Tests**: each function with two made-up layers. For the projection, a module with one more system gives `main` a second rule as another layer; the domain and the tables are compared after every event under 81 pairs of rules.

Decided, and in [the design](../../docs/rulesets.md#what-the-decision-functions-need):

- `BranchChange.Checks` is a verdict for each source, not one: whose checks haven't passed decides `From` and who gets past them.
- `Violations` refuses by name as soon as one layer's passage isn't known, even if another refuses the change too, since the answer lists every violation.
- R30, new: whether a ruleset's bypass lets its actor dismiss a review.

Left to later cards:

- **226**: ruleset layers in `layers(branch)`, from `MatchingRulesets`, and their rows in `branch_layers`, only for a ruleset with rules (a layer that asks nothing would still let auto-merge be enabled). `effective_rules` only visits repositories with a protection rule, so the ruleset part needs its own list of branches, and `gateScope` the ruleset events.
- **228**: a merge gate for `BlockUpdate`, with its column in `branch_layers` for the merge state.
- **230**: the commit a branch is made at, for `checkCreation` to work out `BranchChange.Checks`; `isRequired` still reads protection's rule alone.
- **232**: roles and organisation owners in `LayerBypass`; the number of approvals in a refusal, which is the highest of all layers and not of those that hold the merger; `viewerCanMergeAsAdmin`, which is false, not refused by name (R17), for an admin a ruleset holds.

What the agreement suite selects, samples or skips didn't change. No contract: no workflow is new. No concurrent code. `mise run verify` passes; fidelity, as before: `total 95.8% (5258 steps, 562749 values, 23404 diverged, 0 unexplained)`.
