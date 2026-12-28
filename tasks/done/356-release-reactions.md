# 356: Reactions to a release

Depends on: 355, 357

## Goal

A published release takes reactions over REST's three operations, with the six emoji GitHub gives a release, and shows a rollup once somebody reacted.

## Context

[The rules](../../docs/domain-releases.md#reactions). The reactions agent built it on `work/reactions-wip` (`632cf017`, not verified); the releases agent brought it onto the releases branch, over GraphQL's `Release` (card 360), and verified it.

## Done when

- [x] `reactions/create-for-release`, `list-for-release` and `delete-for-release` work for a published release, with the six emoji, and the release's body has its rollup once somebody reacted.
- [x] `mise run verify` passes.

## Outcome

**Built**, by the reactions agent: the three operations in both versions, `release_reaction_added` and `release_reaction_removed`, the rollup in a release's body. The rules and how sure each is: [reactions](../../docs/domain-releases.md#reactions). In code: `events_release_reaction.go`, `apply_release_reaction.go`, `service_release_reaction.go`.

**Brought over**: the WIP was made before generated notes and GraphQL's `Release`. Merging it kept both: `fields.txt` has `immutable` and `reactions` of a release, milestone 10 has 16 operations in, and the list of reactions is the one read left unmatched in the agreement suite, as GraphQL's `Release.reactions` isn't served.

**Refused by name**: a draft's reactions, an App's reaction, and `addReaction` with a release's node ID over GraphQL.

**Not decided here**: whether the `release` webhook's payload has the rollup. It doesn't in the twin, and `omitted.txt` says why.

**The agreement suite**: one read listed as unmatched, one writes test (`TestReleaseReactionWritesReadBack`). No mutants were run.

**Checked**: `mise run verify` exits 0, fidelity 0 unexplained, no recording changed.
