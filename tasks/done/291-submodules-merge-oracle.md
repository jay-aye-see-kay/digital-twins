# 291: Submodules in the merge oracle

Depends on: none

## Goal

What the twin does with a submodule in a merge is held against real git, as the rest of a merge is.

## Context

From a backlog note, merge-oracle-submodules, now done. `TestMergesMatchGit` (card [245](245-merge-oracle-against-git.md)) makes trees with no submodules, and that two sides which pin different commits always conflict is believed. Needs no account.

## In scope

- The oracle's trees have submodule entries: pinned alike, moved by one side, by both alike, by both differently, added by both, removed by one and moved by the other, and turned from or into a file or a directory.
- What git answers without the submodule's objects, which is what a server has, is the rule. Fix the twin where it differs; where a fix is larger than this card, refuse by name or write a note, with the case.
- [The git domain's doc](../../docs/domain-git.md) says the rule and that git is its evidence. That GitHub's own merges do the same stays believed.

## Out of scope

- Following a submodule's history, and any request to GitHub.

## Done when

- [x] The oracle makes each case above, and the twin agrees with git or the difference is declared with its reason.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording moved.

## Outcome

The merge oracle has submodules, and git's answers without their objects are the rule, written in [the git domain](../../docs/domain-git.md#merges-and-modes). What was believed holds: two sides that pin different commits conflict, and in a criss-cross's base the submodule stays as in its own base.

**Tests**, in `internal/gitmodel/mergesubmodules_test.go`:

- `TestSubmoduleMerges`: each case of the card and its neighbours, both ways round, with the answer written down and held against the twin and git.
- `TestSubmoduleMergesMatchGit`: every merge of one path that is a submodule somewhere, over eight things a tree can have there (three commits, a file and a link that hold a commit's ID, an empty file, a directory, nothing), plain and as a criss-cross's base: 774 merges.
- `TestMergesMatchGit` has a stream of random cases with submodules, after the others, which are the same as before. Each stream has its own coverage floors.

**What it found**, each kept as a fixed case or one of the 774:

| Difference | Outcome |
| --- | --- |
| A submodule against a file or a link that holds the commit's ID as text: the twin took them for the same content, and merged where git conflicts | fixed (`entry.holds`), in an inner merge too |
| One side renames a submodule, the other makes a symbolic link at its old name (or the reverse) and has something at the new one: git 2.56.1 aborts on an assertion; the twin sometimes merged | declared, `git aborts`; the twin now conflicts. If it happens in a criss-cross's base, git still aborts and the twin may still merge, as the base can't conflict |
| A directory rename puts a file under another file's name: git lists one path, the twin two. Both conflict, and no submodule is needed | declared, `a file in the way that git doesn't list`: [directory-rename-file-in-way](../backlog/directory-rename-file-in-way.md) |

The oracle itself changed in two places: git's process dies with a merge it aborts on, so the batch is halved until that merge is alone; and a path git moves out of the way twice has its suffix taken off twice.

**The big runs**, `TWIN_MERGE_ORACLE=8000`:

|                                           | Seed 20261224 | Seed 71 |
| ----------------------------------------- | ------------- | ------- |
| Merges                                    | 130,638       | 130,595 |
| `git aborts`                              | 20            | 34      |
| `a file in the way that git doesn't list` | 3             | 1       |
| `markers in a clean file`                 | 13            | 7       |
| Any other difference                      | 0             | 0       |

A run of that size needs gigabytes in `TMPDIR`: two at once filled a 16 GB `/tmp`.

**Believed**: that GitHub's merges do the same. It may host the submodule's repository, and so could know which commit contains the other: [capture-submodule-merges](../backlog/capture-submodule-merges.md).

The agreement suite selects, samples and skips what it did. No recording moved.

`mise run verify` passes; the replay reads `total  96.3%  (5258 steps, 562699 values, 20959 diverged, 0 unexplained)`, the same as before the card.
