# 235: The webhook

Depends on: 227.

## Goal

The webhook, as [the design](../../docs/rulesets.md) has it.

## Context

[Rulesets](../../docs/rulesets.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number (R1 to R19), registers a [contract](../../docs/contracts.md) for the workflow it serves, and takes what it builds off `ErrRulesetUnmodelled`'s one list and nothing else. Everything about rulesets is believed, not captured. In this card's text a bare card number below 16 that was missed in renumbering is the design's own numbering: add 223.

## In scope

`repository_ruleset` in the catalogue, `changes` included; `administration:read`; the App's page of events.

## Out of scope

What the design gives to another card.

## Done when

- [x] The three payloads pass GitHub's schemas, and an edit that changes only the bypass actors is withheld by name (R19).
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

An App with `administration:read` that subscribed to `repository_ruleset` is told of each ruleset made, edited and deleted, as [the design](../../docs/rulesets.md#webhooks) now says. Everything is believed: no delivery is recorded. Contract: `TestRulesetWebhooks`.

**Built**

- `internal/webhook/family_repository_ruleset.go`, on `prproj.Reader.RulesetState` (a ruleset read for no viewer, before the edit), and `internal/github/rest/payload_repository_ruleset.go`, which shows the ruleset with card 227's `rulesetObj`.
- The schemas' `minimum` and `maximum`, which a rule's parameters have, are checked by the payload validator, where the generator refused them.
- Tests: `webhook_ruleset_workflow_test.go` over HTTP (name, enforcement, conditions, bypass actors, card 226's three rules, who is told, a replay), and `payload_repository_ruleset_test.go` beneath the domain's gate: each type of rule added, deleted, changed if it has parameters, and left alone, each payload against GitHub's schema.

**Decided, or found otherwise than the design had it**

- **`updated` rules don't say what they were** (R71). The schema has `configuration.from`, a string, and nothing says what is in it, so it is left out, not guessed.
- **Empty lists in `changes` are left out** (R70), and `conditions` is only ever `updated`.
- **The payload shows a reader more than REST does** (R72): the bypass actors, as the design has it, and a disabled ruleset, where the same App's `GET` is refused by name (R14).
- **An edit that changes nothing** is withheld with R19's: over REST it records no event, but a seed can write one.

**For the cards that take rules off the refused list**: nothing to do here; a rule's changes are told once the domain takes it. Card 236: an edit of the `target` alone would be withheld as R19, as `changes` has no place for it.

**No new concurrent code.** The two new server tests, which take deliveries from another goroutine, were run once with `-race`.

**Agreement suite**: nothing it selects, samples or skips changed.
