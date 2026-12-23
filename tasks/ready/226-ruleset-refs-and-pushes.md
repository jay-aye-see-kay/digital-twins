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

- [ ] Each door's refusal is tested against [the words](../../docs/rulesets.md#the-words), and a real `git push` prints them.
- [ ] Protection's own are unchanged.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
