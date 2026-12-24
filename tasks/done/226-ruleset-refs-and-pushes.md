# 226: Creations, deletions and force pushes

Depends on: 224, 225.

## Goal

Creations, deletions and force pushes, as [the design](../../docs/rulesets.md) has it.

## Context

[Rulesets](../../docs/rulesets.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number (R1 to R19), registers a [contract](../../docs/contracts.md) for the workflow it serves, and takes what it builds off `ErrRulesetUnmodelled`'s one list and nothing else. Everything about rulesets is believed, not captured. In this card's text a bare card number below 16 that was missed in renumbering is the design's own numbering: add 223.

## In scope

`creation`, `deletion`, `non_fast_forward`: matching rulesets become layers, and the refusals get a ruleset's shape at every door: refs, contents, GraphQL's ref mutations, a revert's branch, a rename, and `git push`'s GH013. Protection and a ruleset violated together (R10).

## Out of scope

What the design gives to another card.

## Done when

- [x] Each door's refusal is tested against [the words](../../docs/rulesets.md#the-words), and a real `git push` prints them.
- [x] Protection's own are unchanged.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

`creation`, `deletion` and `non_fast_forward` hold, alone, together and beside a protection rule. The three are off the refused list.

- **Layers**: a matching active ruleset with rules is a layer in the domain (`RulesetLayer`) and has its rows in `branch_layers`. Both translate every rule the model has, so cards 228 and 230 find `Reviews`, `Checks`, `Methods` and the rest there; a test compares the two for a ruleset with all of them, beneath the gate.
- **The doors**: [the words](../../docs/rulesets.md#the-words) at each, tested over REST, GraphQL and a real `git push`. Protection's own refusals are unchanged. A refusal by both has the ruleset's shape, protection's violations first (R10).
- **Refused by name**: a rename from or onto a matched name (R9); REST's `protected` and GraphQL's `refUpdateRule` where only a ruleset matches (R18); and two new ones, the first file of an empty repository under `creation` (R50) and enabling auto-merge where the only layer asks nothing of a merge (R51). R52 is new too: how a message ends and what it cites.
- **Contract**: `TestConsumerRefsUnderARuleset`.

Decided, or found otherwise than the design had it:

- **R18 reaches far**: `GET .../branches/{branch}`, and any page of `GET .../branches` with such a branch on it, is a 501 as soon as a ruleset with a rule is the branch's only one, and an App's `status` webhook that lists such a branch is withheld. It is the question most worth a capture.
- **`branch_layers` and `checks_gate` now run for the organisation domain's events**: `~DEFAULT_BRANCH` matches another branch when the default changes.
- `viewerCanMergeAsAdmin` leaves out a layer that asks nothing of a merge (`AsksOfMerge`). For one that does, it is still false where R17 wants a refusal by name: nothing makes one yet, and the first card that does (228) needs it.

What the agreement suite selects, samples or skips didn't change. No new concurrent code, so no `-race` run.
