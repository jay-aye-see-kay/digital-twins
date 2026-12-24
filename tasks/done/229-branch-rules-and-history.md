# 229: A branch's rules, and history

Depends on: 227.

## Goal

A branch's rules, and history, as [the design](../../docs/rulesets.md) has it.

## Context

[Rulesets](../../docs/rulesets.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number (R1 to R19), registers a [contract](../../docs/contracts.md) for the workflow it serves, and takes what it builds off `ErrRulesetUnmodelled`'s one list and nothing else. Everything about rulesets is believed, not captured. In this card's text a bare card number below 16 that was missed in renumbering is the design's own numbering: add 223.

## In scope

`GET …/rules/branches/{branch}`, for a branch that isn't there too; `…/history` and `…/history/{version_id}`, from the ruleset's events.

## Out of scope

What the design gives to another card.

## Done when

- [x] The list has every matching ruleset's rules uncombined, and no disabled one's or protection's.
- [x] Each version reads as it stood.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

`GET …/rules/branches/{branch}`, `GET …/rulesets/{id}/history` and `…/history/{version_id}`, in both API versions, as [the design](../../docs/rulesets.md#history) now says. Over HTTP the branch's list has the rules card 226 serves; the rest are tested beneath the domain's refusal (`TestBranchRulesOfEveryType`). Contract: `TestConsumerReadsRulesetHistory`.

Decided, or found otherwise than the design had it:

- **A table of versions**, `ruleset_versions`, not a read of the log: an event names people by the names they had, so their IDs have to be taken in its tick. Events stay the source, and a rebuild makes the same rows.
- **A person who isn't an admin gets a 404 for the history**, as for a read of branch protection. An App without `administration:write` gets GitHub's 403.
- **Three new open questions**: the actor of a version an App made (R60, refused by name), whether a ruleset's making and latest state are versions (R61, they are), and a branch name with a wildcard character (R62, refused by name).
- **For card 231**: `prproj.Reader.MatchingRulesets` with `rulewrite.RuleList` is `Ref.rules`, by ruleset and then rule. GraphQL has no history.

What the agreement suite selects, samples or skips: the three reads are on its list of REST operations GraphQL can't be compared with (`coverage_git_test.go`), the first until card 231. No new concurrent code, so no `-race` run.
