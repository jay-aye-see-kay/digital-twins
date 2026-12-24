# 234: Signed commits

Depends on: 232.

## Goal

Signed commits, as [the design](../../docs/rulesets.md) has it.

## Context

[Rulesets](../../docs/rulesets.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number (R1 to R19), registers a [contract](../../docs/contracts.md) for the workflow it serves, and takes what it builds off `ErrRulesetUnmodelled`'s one list and nothing else. Everything about rulesets is believed, not captured. In this card's text a bare card number below 16 that was missed in renumbering is the design's own numbering: add 223.

## In scope

`required_signatures`: at a merge and an update as protection's, and at a creation, for the commits no other branch reaches.

## Out of scope

What the design gives to another card.

## Done when

- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

`required_signatures` holds a merge, an update and a creation from a ruleset, alone and beside a protection rule that asks for the same. It is off the refused list. All believed.

- **A merge and an update** follow protection's rule, `prdomain.SignaturesOf`, in its words (`Commits must have verified signatures.`, W) and a ruleset's shape. What the twin can't verify, and a rebase of verified commits (B26), are refused by name.
- **A creation** is asked about the commits that no other branch reaches (`BranchChange.Starts`). Protection still asks nothing of one.
- **The notice** of a bypassed push has the line, at a creation too.
- **HTTP**: the rule is written and read over REST and GraphQL, in the history and in the webhook.
- **Tests**: `TestMergeUnderSignedRulesets`, `TestChangesUnderSignedRulesets`, `TestBranchesMadeTogether` and `TestBypassedSignatures` in the domain, `TestRulesetsSignAPullAlike` for the projection, `TestPushUnderSignedRulesets` with a real git, `TestDoorsUnderASignedRuleset` and `TestNewBranchUnderSignedCommits` for the APIs. `TestWhoGetsPastARuleset` has the block at a merge, an update and a creation.
- **Contract**: `TestConsumerRequiresSignedCommits`.

Decided, as the design didn't say:

- **R130**, new: a write of several refs is judged against the branches as they were before it, so the order of its refs doesn't matter. The log has an event for each ref, so the domain keeps the tips from before the first (`writing.go`), and `Reader.Bypassed` takes the whole push.
- **R131**, new: a bypass actor's push of a commit that can't be verified is taken, since that much is known, and the notice names what isn't, in the twin's own words (`not implemented: whether the push of … bypassed a rule about signatures`). Refusing the push would have kept a release bot that signs its commits from its bypass.
- Only branches count as "other branches": a commit that only a tag or a pull request has is new.

For later cards:

- **236 (tags)**: `Starts` and `tipsBefore` are about branches. Whether a tag's creation asks about the commits no branch has, or no ref has, needs its own answer, and `writtenBranch` and the notice skip a ref that isn't a branch. `SignaturesOf` looks at commits, never at an annotated tag's own signature.
- **237 (exempt)**: `Bypassed` goes by `WhoPasses` being `Skipped`. An exempt actor isn't told anything, R131's line included, so it has to be told apart from `always` there.

**What the agreement suite selects changed**, for the main session's mutation gate, in the `checks` shard only: the ruleset `trunk` on `acme/api`'s main (`tellRulesets`) has `required_signatures` too, so the rule is compared in whole rulesets and in branch rules, and `TestRulesetWritesReadBack` sends it in one `PUT`. Nothing sampled or skipped changed.

No new concurrent code, so no `-race` run. `mise run verify` passes; fidelity, as before: `total 95.8% (5258 steps, 562749 values, 23404 diverged, 0 unexplained)`.
