# 291: Submodules in the merge oracle

Depends on: none

## Goal

What the twin does with a submodule in a merge is held against real git, as the rest of a merge is.

## Context

[The note](../backlog/merge-oracle-submodules.md). `TestMergesMatchGit` (card [245](../done/245-merge-oracle-against-git.md)) makes trees with no submodules, and that two sides which pin different commits always conflict is believed. Needs no account.

## In scope

- The oracle's trees have submodule entries: pinned alike, moved by one side, by both alike, by both differently, added by both, removed by one and moved by the other, and turned from or into a file or a directory.
- What git answers without the submodule's objects, which is what a server has, is the rule. Fix the twin where it differs; where a fix is larger than this card, refuse by name or write a note, with the case.
- [The git domain's doc](../../docs/domain-git.md) says the rule and that git is its evidence. That GitHub's own merges do the same stays believed.

## Out of scope

- Following a submodule's history, and any request to GitHub.

## Done when

- [ ] The oracle makes each case above, and the twin agrees with git or the difference is declared with its reason.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording moved.
