# 236: Tag rulesets

Depends on: 234.

## Goal

Tag rulesets, as [the design](../../docs/rulesets.md) has it.

## Context

[Rulesets](../../docs/rulesets.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number (R1 to R19), registers a [contract](../../docs/contracts.md) for the workflow it serves, and takes what it builds off `ErrRulesetUnmodelled`'s one list and nothing else. Everything about rulesets is believed, not captured. In this card's text a bare card number below 16 that was missed in renumbering is the design's own numbering: add 223.

## In scope

The `tag` target with `creation`, `update`, `deletion`, `non_fast_forward` and signatures, for tags over REST, GraphQL and `git push`. Tags have no protection, so this is their first gate.

## Out of scope

What the design gives to another card.

## Done when

- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

A ruleset about tags holds them, at `git push`, REST and GraphQL, with `creation`, `update`, `deletion`, `non_fast_forward` and `required_signatures`. The target is off the refused list. All believed. The rules are in [Tags](../../docs/rulesets.md#tags).

- **One path.** `TagChange` (`tag.go`) makes a tag's move a `BranchChange`, so `Violations`, `WhoPasses`, `Bypassed` and the doors' answers are a branch's. `AppliesTo`, `Holds` (was `HoldsBranch`) and `MatchingRulesets` now take a ref in full. The notice of a bypassed push covers tags, and `Ref.rules` has a tag's rules.
- **A new tag's commits** are those that **no branch** reaches, whatever other tags do: GitHub's words are "the commits that aren't accessible from other branches" (R154, new). The branches are as they were before the write, so a tag pushed with the branch that brings its commits is held (R130); a write's tags count beside its branches in `writing.go`.
- **An annotated tag** stands for its commit, and its own signature isn't asked for (R155, new).
- **Refused by name**, new: `~DEFAULT_BRANCH` in a ruleset about tags (R150); `pull_request`, checks and a linear history there (R151); a `pull_request` bypass actor there (R152); an annotated tag moved forward, or to another on its commit, where `non_fast_forward` holds the mover (R153). Also a tag's `refUpdateRule` under a ruleset (R18).
- **Found wrong and fixed**: a forced `git push` that moved an annotated tag forward was refused as no fast-forward, with no ruleset about, since `merge-base` looks through a tag and the domain doesn't. It is now recorded with `force`.
- **Reworded**: the notice's line for what isn't known of a bypassed push says "bypassed another rule", no longer "a rule about signatures" (R131), as it is said of R153 too.
- **Tests**: `TestTagsUnderRulesets` (each rule against each change), `TestMatchingTagRulesets`, `TestTagsMadeTogether` and `TestTagRulesetEdited` in the domain, `TestRulesetsAgreeWithDomain` for the projection, `TestPushTagsUnderRulesets` with a real git. Contract: `TestConsumerKeepsReleaseTags`. Its capture is step 6 of [capture-rulesets](../backlog/capture-rulesets.md).
- **A flake fixed on the way**: `TestArchiveSpendsOneCoreRequest` compared budgets in the base world it shares with the package's parallel tests, and failed once in a loaded `verify`. It takes `newBase` now, as `readBase` says such a test must.
- **Event shapes**: none changed, and every log that loaded still loads.

For card 237 (exempt): `BypassMode.passes` and `WhoPasses` are as they were. `doubt`, which `refusedBy` and `Bypassed` share, says what of a change isn't known; an exempt actor is told none of it.

**The agreement suite**: what it selects, samples and skips from the worlds is unchanged. `TestRulesetWritesReadBack` has one step more, a `PUT` that turns its ruleset to tags, so a target other than `branch` is compared.

No new concurrent code, so no `-race` run. `mise run verify` passes; fidelity: total 95.8% (5258 steps, 562749 values, 23404 diverged, 0 unexplained), as before.
