# 228: Pull requests and updates

Depends on: 226.

## Goal

Pull requests and updates, as [the design](../../docs/rulesets.md) has it.

## Context

[Rulesets](../../docs/rulesets.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number (R1 to R19), registers a [contract](../../docs/contracts.md) for the workflow it serves, and takes what it builds off `ErrRulesetUnmodelled`'s one list and nothing else. Everything about rulesets is believed, not captured. In this card's text a bare card number below 16 that was missed in renumbering is the design's own numbering: add 223.

## In scope

`pull_request` with reviews, conversations, dismissers and `allowed_merge_methods`, and `update`, at the merge and at every update; `mergeStateStatus`, `reviewDecision`, auto-merge; the merge's words. Not `required_reviewers`.

## Out of scope

What the design gives to another card.

## Done when

- [x] Two rulesets and a protection rule with different counts hold a merge until the highest is met.
- [x] `update` alone blocks a merge and reads `BLOCKED`.
- [x] The domain and the projection agree after every event.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

`pull_request` (but for `required_reviewers`) and `update` hold a merge and every other update, alone, together and beside a protection rule. Both are off the refused list. All believed.

- **A merge**: `merge_rules.go` asks each layer's blocks in turn. Protection alone answers as before, with its first. With a ruleset among what holds it, the refusal is the ruleset's, with every violation: REST's 405 and `mergePullRequest`'s `UNPROCESSABLE`; `merge-async` is refused by name with them. A method a ruleset doesn't allow is refused as one the settings turn off.
- **The merge state**: `update` has a column in `branch_layers`, and makes `pulls.base_locked` as a lock does, so it reads `BLOCKED`. `reviewDecision` and auto-merge follow all the layers.
- **Updates**: the model was there from cards 225 and 226; every door is now tested with these rules, the contents API's 409 and a real `git push` among them.
- **`viewerCanMergeAsAdmin`** is refused by name (R17) where only a ruleset holds an admin.
- **Contract**: `TestConsumerMergesUnderRulesets`.

Decided, or found otherwise than the design had it:

- **A merge is asked layer by layer**, not of all the layers and then of those that hold the merger, as card 225 had it: the list needs each layer's order and `From`. So `held` takes one layer, and a merge is refused by name where one of its violations isn't known, even if another holds it anyway, as `Violations` does.
- **The number of approvals** in a ruleset's list is the highest of the layers that hold the merger and aren't met. Where protection alone refuses, it is still the highest of all, for card 232.
- **R80**, new: only the first thing missing of the reviews is named, as under protection.
- **R51 stays**: a ruleset with a pull request rule asks something of a merge even with no approvals, so nothing to wait for is a clean status there.
- A method a ruleset stops allowing under a pull request that waits with auto-merge leaves it waiting.

For later cards:

- **230**: the merge's gates for checks, up to date, signatures and linear history already run for a ruleset's layer. A check of each of two layers is one violation in the first's words, at a merge and an update alike, which "2 of 2" has to replace, and an update says `has failed.` where the design has `is failing.`
- **232**: `WhoPasses` is asked for every block at a merge, and `asyncBypass` for `update` too; `viewerCanMergeAsAdmin` and the number above need the bypasses.
- The "Built so far" paragraph of `docs/rulesets.md` doesn't name these two rules yet: this card was told to leave it.

What the agreement suite selects, samples or skips didn't change. No new concurrent code, so no `-race` run. `mise run verify` passes; fidelity, as before: `total 95.8% (5258 steps, 562749 values, 23404 diverged, 0 unexplained)`.
