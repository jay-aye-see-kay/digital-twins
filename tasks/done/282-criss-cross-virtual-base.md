# 282: The virtual merge base of a criss-cross

Depends on: none

Card 245's oracle (`TestMergesMatchGit`) declares one class of difference from git by name, `criss-cross`: two commits with several best common ancestors. `Store.MergeBase` takes the newest by committer date, then the smallest SHA; git's ort merges the ancestors into a virtual base and merges against that ([git](../../docs/git.md#decisions)). About half of the random criss-crosses differ, in the tree or in whether they conflict. The smallest history is the fixed case "a criss-cross whose two bases conflict" in `internal/gitmodel/mergeoracle_test.go`.

What following git needs:

- The best common ancestors in git's order, merged one into the next, each merge against its own merge base (recursive: that pair can be a criss-cross too). A virtual commit is its parents' ancestry, not a stored commit.
- Where the inner merge is clean, its tree is the base: that part is small, and is most real criss-crosses (two branches merged into each other without conflicts). It could be done first, with the rest still declared: the oracle would say how many it settles.
- Where the inner merge conflicts, git keeps the conflict in the base: a content conflict as the file with conflict markers (longer by two at each level, labelled `Temporary merge branch 1` and `2`, xdiff's zealous simplification), a deletion against a change as the changed file, a file in a directory's way moved to `path~Temporary merge branch N`, a binary conflict as one side. `mergeText` only says whether a merge conflicts; it would have to write the conflict as xdiff does, checked against `git merge-file`.
- Renames in the inner merge, followed as in any other ([card 246](246-merge-rename-detection.md)), but with no directory renames there, and a conflict's file left under each of its names.

Then remove `classCrissCross` from the oracle's `declared`, and change the fixed case's class to none.

## Done when

- [x] At least the clean inner merge: where the best common ancestors merge cleanly, their merged tree is the base. Measure with the oracle how many criss-crosses that settles.
- [x] The conflicting inner merge too if it is tractable; if not, it stays declared by a narrower class, and what is left goes back to `tasks/backlog/`.
- [x] A big oracle run (`TWIN_MERGE_ORACLE=8000`, two seeds) finds only declared classes.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, and any recording that moves is explained. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

A merge of two commits with several best common ancestors now starts from git's virtual base, clean or not. The class `criss-cross` is gone; nothing of it is left to declare. The rules are in [git](../../docs/git.md#decisions).

**Measured**, on the same 2000 random histories (16,947 merges, 488 of them criss-crosses):

| Step                                               | Criss-crosses that differ from git |
| -------------------------------------------------- | ---------------------------------- |
| Before                                             | 238                                |
| Virtual base only where the inner merges are clean | 166                                |
| Conflicting inner merges too                       | 0                                  |

**Built** in `internal/gitmodel`:

- `merge_inner.go`: the order of the bases, the recursion, and an inner merge, which always makes a tree.
- `merge_text.go`: the line merge, moved out of `merge3.go`, which can now write a conflict as xdiff does.
- `Store.MergeBase` still names one commit, for diffs; the store's test merge (so merge, squash, `mergeable` and the check before a rebase) uses the virtual base.

**The card was wrong in two places**, corrected by git: a file changed on one side and deleted on the other is kept as its own base had it, not as changed, and so is a binary file both changed.

**Checked against git:**

- The base itself, byte for byte. git never shows a virtual base, so `mergeCase.baseOnly` merges a child of one side whose tree is the twin's base with a child of the other that shares nothing with it: that is clean only if git's base is the same.
- `randomCrissCross`: two or three lines of work merged into each other up to three times over, so bases are virtual several deep, often made in the same second. 17 fixed cases, for what a base keeps of each kind of conflict, and the order.
- `TestConflictMarkersMatchGit`: the text of a conflict against the file git leaves in a conflicting merge's tree. A run of 20,000 (17,516 conflicts): 0 wrong. The checks run 400.
- Ten rules broken on purpose one at a time (the order, the ties, the marker lengths, the labels, the moved file's name and number, the inner merge's own base): each now fails a test. Two passed at first, and got a fixed case each.

**The big runs**, `TWIN_MERGE_ORACLE=8000`, which now add 4000 histories of criss-crosses:

|                                                           | Seed 20261224 | Seed 71 |
| --------------------------------------------------------- | ------------- | ------- |
| Merges                                                    | 81,809        | 81,749  |
| of them criss-crosses (about half compare the base alone) | 17,941        | 17,931  |
| `markers in a clean file`                                 | 11            | 5       |
| Any other difference                                      | 0             | 0       |

**Still declared**: only `markers in a clean file` (was `markers in a clean merge`), from card 246. The first big run found it in a merge that conflicts elsewhere too, which the oracle's test for the class didn't see, as it asked for a clean merge; git's virtual base was right there. The test for it now names the files: the twin and git may differ only in files that git calls clean with its markers in them. The twin's merge did not change for it.

**Believed**: that GitHub's merge uses git's virtual base. To capture: [capture-criss-cross-merge](../backlog/capture-criss-cross-merge.md). Submodules in an inner merge are believed too ([merge-oracle-submodules](../backlog/merge-oracle-submodules.md)).

**Cost.** The oracle, the fixed cases and the conflict texts take about 6 s of CPU in the normal checks, half of it writing loose objects.

No recording's values moved. The agreement suite selects, samples and skips what it did.

`mise run verify` passes; the replay reads `total  96.3%  (5258 steps, 562699 values, 20959 diverged, 0 unexplained)`, the same as on the commit before.
