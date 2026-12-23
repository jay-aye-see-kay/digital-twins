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

- [x] A table test has each condition form against each kind of name.
- [x] Every refused rule, target, mode and pattern is refused by name from a seed.
- [x] A rename of an actor keeps them listed.
- [x] A seed rebuilds the same.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

Built as [the model](../../docs/rulesets.md#the-model) describes: the three events, the state by ID, conditions, limits, the plan, one refused list, five projection tables with their reads, and the story builder's `Ruleset` and `DeleteRuleset`. Only a ruleset without rules is taken; what rules say is tested beneath the gate (`export_test.go` for the domain, a rebuild for the projection). Contract: `TestHarnessSeedsARuleset`.

Decided, or found otherwise than the design had it:

- **Bypass actors with rules are a line of the refused list.** A card that builds a rule before card 232 builds bypass would otherwise hold someone the ruleset lets past.
- **The event's keys the design left open**: `org_admins`, `team`, `user` and `deploy_keys` for a bypass actor, `extra_approval`, and GitHub's own key for a rule with no model. Parameters GitHub's request may leave out are nil when it did (R16), `fetch_and_merge` among them.
- **Two new open questions**: a linear history with no merge method that keeps one (R20), and names that differ only in case (R21). R5 and R9 say more.
- **Someone listed who has lost what it takes stays through an edit**, as on protection's lists, so a write that changes something else isn't refused for them.
- **A change of plan, visibility or merge methods under a ruleset** is refused by `orgdomain`'s existing hooks. No card had it.
- GraphQL has rule types REST's description hasn't (`LOCK_BRANCH`, `MAX_REF_UPDATES`, …). A handler puts any type it can't translate in `RulesetRules.Unmodelled`, and the domain refuses it by name.

The webhook's three types are in `silent` until card 235. No new concurrent code, so no `-race` run. What the agreement suite selects, samples or skips hasn't changed; its bump test has three more cases.
