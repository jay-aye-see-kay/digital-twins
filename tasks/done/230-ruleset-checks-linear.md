# 230: Required checks and a linear history

Depends on: 228.

## Goal

Required checks and a linear history, as [the design](../../docs/rulesets.md) has it.

## Context

[Rulesets](../../docs/rulesets.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number (R1 to R19), registers a [contract](../../docs/contracts.md) for the workflow it serves, and takes what it builds off `ErrRulesetUnmodelled`'s one list and nothing else. Everything about rulesets is believed, not captured. In this card's text a bare card number below 16 that was missed in renumbering is the design's own numbering: add 223.

## In scope

`required_status_checks`, with `strict` and `do_not_enforce_on_create`, and `required_linear_history`, at the merge, an update and a creation; `isRequired`; the words where a push is told of the pull request and the checks both.

## Out of scope

What the design gives to another card.

## Done when

- [x] The union of two rulesets' and protection's checks holds a merge, words included.
- [x] A new branch is held or not by `do_not_enforce_on_create`.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

`required_status_checks`, with `strict` and `do_not_enforce_on_create`, and `required_linear_history` hold a merge, an update and a creation from a ruleset, alone, together and beside a protection rule. Both are off the refused list. All believed.

- **The words**: `checksTogether` counts the checks of every layer that holds the actor, each context and App once, so protection's one and two rulesets' three are "4 of 4", and "3 of 3" for an admin past protection. One that is left is named, `is failing.` where protection alone says `has failed.`.
- **A creation** is judged on what has been reported on the commit it is made at. `do_not_enforce_on_create` lets it through; the next commit is held. Linear history and protection's checks don't hold one.
- **`isRequired`**, and `required` on REST's combined status, ask every layer.
- **Contract**: `TestConsumerMergesOnceChecksPass`.

Decided, or found otherwise than the design had it:

- **R100**, new: the words where several checks are missing and not all are expected are the twin's.
- **R101**, new: the count leaves out the layers the actor gets past. Where whether one holds them isn't known and the count would show, the whole is refused by name.
- `strict` holds pull requests alone, not a push or a new branch.
- A revert's branch is held by a required check whatever has passed, since its commit is new.
- **R20** stays refused by name, now for a ruleset's linear history too; **R50** covers a required check as well as `creation`.

For card 232:

- `checksTogether`, `BranchChange.checksHold` and `mergeChecksWords` ask who passes for each layer, so a bypass changes the number in "n of m".
- `asyncBypass` takes the gate over all the layers: an admin past one layer whose checks passed, held by another whose haven't, is refused by name as an admin's asynchronous merge past the checks. That needs the layers apart.

**What the agreement suite selects changed**, for the main session's mutation gate. In the `checks` shard only:

- `RepositoryRule.id` and `RepositoryRule.parameters` are off the excused list, and every field of the three parameter types is compared: whole rulesets by type, branch rules through each rule's node ID.
- `tellRulesets`' two rulesets on `acme/api`'s main have more rules (`pull_request`, `required_status_checks` and `update` on both, linear history on one), and there is one ruleset more, `next`, on a branch that isn't there, naming a team not every viewer sees.
- Main has a third status, `ci/docs`, that only a ruleset requires, for `required` against `isRequired`.
- A ruleset whose parameters GraphQL refuses by name is an outcome to compare with REST's, no longer a failure of the reader.
- `TestRulesetWritesReadBack` writes one ruleset more, with parameters.

No new concurrent code, so no `-race` run. `mise run verify` passes, with card 233 merged; fidelity, as before: `total 95.8% (5258 steps, 562749 values, 23404 diverged, 0 unexplained)`.
