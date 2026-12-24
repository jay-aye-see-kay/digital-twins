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

- [x] Every field in scope resolves or is refused as [the design](../../docs/rulesets.md#reading-and-writing) says, and the agreement suite compares rulesets. Its selection changes: say so in the Outcome.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

`Repository.ruleset` and `rulesets`, `Ref.rules`, and `node(id:)` for a ruleset, a rule and a bypass actor, with every field of theirs that is in scope, as [the design](../../docs/rulesets.md#graphql) now says. Contract: `TestConsumerReadsRulesetsOverGraphQL`. All believed.

The parameters of `pull_request`, `required_status_checks` and `update` are shown by code tested beneath the domain's refusal of those rules (`TestRuleParameters`), so a card that takes a rule off the refused list has nothing to add here.

Decided, or found otherwise than the design had it:

- **`Ref.rules` isn't in REST's order by default**: the schema's default is `UPDATED_AT`, latest first. It goes by the ruleset's times, and `TYPE` is refused by name (R93).
- **Rules and bypass actors are nodes**, which the design didn't say. Their ID's prefix and parts are the twin's own (R92).
- **Three more questions**: a private repository without the plan (R90), a ruleset ID that isn't there (R91), and how a role is spelled (R94).
- **`PullRequestParameters` is no pull request**: the App permission rule for types named `PullRequest…` leaves it out.

**What the agreement suite selects, samples or skips changed**, so the mutation gate is due:

- Three entities more, all in the `checks` shard: "repository rulesets" (`repos/get-repo-rulesets`, three variants: all, branches, tags), "ruleset" (`repos/get-repo-ruleset`) and "branch rules" (`repos/get-branch-rules`). They leave out the reader installation, which both APIs refuse by name (R13).
- The cast has `rulesets`: every one made, and one missing number.
- Every world of the `checks` shard starts with four rulesets (`tellRulesets`): three on `acme/api`, a disabled one on `frank/dotfiles`. No other shard's world changed.
- The three operations left `gitRESTUnmatched`. `RepositoryRuleset`, `RepositoryRule` and `Ref.rules` are among the GraphQL fields that must be compared, with `RepositoryRule.id` and `.parameters` excused in `gitGQLUnmatched`: no rule the domain takes yet has parameters. **The first card that serves one should compare them.**
- `TestRulesetWritesReadBack` compares the three entities after each REST write.

No new concurrent code, so no `-race` run. Fidelity is unmoved, `total 95.8% (5258 steps, 562749 values, 23404 diverged, 0 unexplained)`, as nothing recorded has a ruleset; milestone 6 has 146 of its 151 GraphQL fields implemented, from 83.
