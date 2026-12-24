# 233: Ruleset mutations

Depends on: 231. After 227's handlers.

## Goal

Ruleset mutations, as [the design](../../docs/rulesets.md) has it.

## Context

[Rulesets](../../docs/rulesets.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number (R1 to R19), registers a [contract](../../docs/contracts.md) for the workflow it serves, and takes what it builds off `ErrRulesetUnmodelled`'s one list and nothing else. Everything about rulesets is believed, not captured. In this card's text a bare card number below 16 that was missed in renumbering is the design's own numbering: add 223.

## In scope

`createRepositoryRuleset`, `updateRepositoryRuleset`, `deleteRepositoryRuleset`.

## Out of scope

What the design gives to another card.

## Done when

- [x] Each does what REST does to the same world, refusals included.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

`createRepositoryRuleset`, `updateRepositoryRuleset` and `deleteRepositoryRuleset`, as [the design](../../docs/rulesets.md#the-mutations) now says. `TestRulesetWritesAreTheSameEvent` sends 27 writes and refusals through REST to one twin and through GraphQL to another: the same events, the same reads of both APIs, and the same refusals. Contract: `TestConsumerWritesRulesetsOverGraphQL`. All believed.

Every rule type the model has is translated, those the domain still refuses beneath its refusal (`TestRulesetRulesRead`), so a card that takes one off the refused list has nothing to add here.

Decided, or found otherwise than the design had it:

- **Three more questions**: an explicit null (R110), a rule's `id` and another type's parameters (R111), and a bypass actor that is nobody or several (R112).
- **An actor nobody can see** is `NOT_FOUND`, as for branch protection's mutations, where REST refuses by name (R5). REST takes an App the caller can't see, by its number; GraphQL doesn't.
- **The order is REST's**, so a ruleset's number isn't told to someone who may not write it. Branch protection's mutations look for the rule first.
- **`requiredReviewers`** is refused where the input is read, not by the domain's list: the card that builds it has to translate a node ID.
- REST's words for a refusal moved to `rulewrite`, for both APIs.

**What the agreement suite selects, samples or skips** is unchanged. `TestRulesetWritesReadBack`, a writes test on a world of its own, sends the three mutations too, which is what exempts them from the coverage lists. `RepositoryRule.parameters` is still excused there.

No new concurrent code, so no `-race` run. Fidelity is unmoved, `total 95.8% (5258 steps, 562749 values, 23404 diverged, 0 unexplained)`; all 151 of milestone 6's GraphQL fields are implemented, from 146.
