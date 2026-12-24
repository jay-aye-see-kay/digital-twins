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

- [x] A created ruleset reads back.
- [x] A partial `PUT` keeps the rest.
- [x] Every viewer of the base world is in a table test.
- [x] Answers pass the schemas of both versions.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

`GET` (list and one), `POST`, `PUT` and `DELETE` of a repository's rulesets, in both API versions, as [the design](../../docs/rulesets.md#rest) now says. Over HTTP only a ruleset without rules is taken: each rule's translation, both ways, is tested beneath the domain's refusal (`service_ruleset_rules_test.go`). Contract: `TestConsumerManagesARuleset`.

Decided, or found otherwise than the design had it:

- **For cards 229, 231 and 233**: `rulewrite` has `RulesetChange`, `CreateRuleset`, `EditRuleset` (nil when nothing changes), `Rules` and `RuleList`; `prdomain` has `RulesetBypass`, `RulesetRoles` (the role IDs) and `RulesetCase` (a refusal's words); `prproj.Reader.RulesetBypass` and `ids.NodeRuleset` are for any API. REST's `ruleObjs` shows a list of rules, which a branch's rules need too.
- **Six new open questions**, R40 to R45: an App on a listed role, `OrganizationAdmin`'s `actor_id`, Apps and roles among `allowed_actors`, a rule without a required parameter, an empty `required_reviewers`, and people on a dismissal restriction that is off.
- **An empty `required_reviewers`** is the same as none; the domain sees only one with somebody in it.
- **An App without `administration:read`** gets the 501 of R13 where every other operation gives a 403, by a line in `installationGate`.
- **The answers go past ogen's encoder**, so `webhooktest.FromDescription` checks them against both pinned descriptions. That test skips where the descriptions aren't downloaded, as `shape_test.go`'s do.

What the agreement suite selects, samples or skips: the two reads are on its list of REST operations GraphQL can't be compared with (`coverage_git_test.go`), until card 231. The writes are sent and read back by a new writes test. No new concurrent code, so no `-race` run.
