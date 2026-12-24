# 237: Exempt actors

Depends on: 232.

## Goal

Exempt actors, as [the design](../../docs/rulesets.md) has it.

## Context

[Rulesets](../../docs/rulesets.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number (R1 to R19), registers a [contract](../../docs/contracts.md) for the workflow it serves, and takes what it builds off `ErrRulesetUnmodelled`'s one list and nothing else. Everything about rulesets is believed, not captured. In this card's text a bare card number below 16 that was missed in renumbering is the design's own numbering: add 223.

## In scope

The `exempt` mode. A merge state that depends on who asks, over both APIs, in the projection's reads and what filters by it. Worth it for merge bots, which are told to use it (_mergify_).

## Out of scope

What the design gives to another card.

## Done when

- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

A ruleset takes bypass actors in the mode `exempt`, of every kind. It is off the refused list. All believed.

- **The ruleset isn't there for them** (`prdomain.Evaluated`): a merge, an update, a creation, a deletion, a rename, its merge methods, who may dismiss a review, `merge-async`. Other rulesets and protection hold them as before.
- **The merge state** is the viewer's, over both APIs (`prproj/read_exempt.go`): worked out when an exempt person reads it, from the layers that are left. Everyone else's is what the systems keep, unchanged. Someone who may be exempt (above an exempt role, R4; an App with as much access, R40) reads `UNKNOWN` where it matters. Nothing the twin serves filters by the merge state, so no filter changed.
- **The push notice** says nothing of the ruleset, R131's line included. Someone always past it who may also be exempt is told, in the twin's words, that this isn't known.
- **Read back** as `exempt` and `EXEMPT`, and in `current_user_can_bypass`, which the APIs already had words for.
- **Tests**: `TestWhoGetsPastARuleset` has the mode, against every block and kind of actor. `TestWhatAnExemptionLifts`, `TestAutoMergeByTheExempt` and `TestTheExemptAreToldNothing` in the domain. `TestExemptReadsAPullAlone` compares each person's merge state with the domain's after every event, `TestExemptReadsBeforeAPush` under the push lag. `TestPushPastRulesets` has real pushes.
- **Contract**: `TestConsumerExemptFromARuleset`, a merge bot.

New questions: **R160**, auto-merge enabled by someone exempt, refused by name; **R161**, their `reviewDecision` where the ruleset makes the difference, refused by name; **R162**, a webhook's `mergeable_state` to an exempt App, served as for anyone; **R163**, `isRequired`, served as for anyone.

For later cards:

- **236 (tags)**: `Evaluated` and `WhoPasses` know nothing of branches, so an exempt actor of a tag's ruleset gets past and is told nothing, if the tag's gate asks `Violations` and `Bypassed`.
- A merge bot that reads `reviewDecision` in one query with the rest gets an error for that field (R161): worth a capture early.

No event or seed changes shape: a seed with `exempt` was refused and now loads. **The agreement suite** is unchanged in what it selects, samples and skips. No new concurrent code, so no `-race` run.

`mise run verify` passes, with card 250 merged; fidelity, as before: `total 95.8% (5258 steps, 562749 values, 23404 diverged, 0 unexplained)`.
