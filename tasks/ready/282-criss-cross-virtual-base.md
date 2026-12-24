# 282: The virtual merge base of a criss-cross

Depends on: none

Card 245's oracle (`TestMergesMatchGit`) declares one class of difference from git by name, `criss-cross`: two commits with several best common ancestors. `Store.MergeBase` takes the newest by committer date, then the smallest SHA; git's ort merges the ancestors into a virtual base and merges against that ([git](../../docs/git.md#decisions)). About half of the random criss-crosses differ, in the tree or in whether they conflict. The smallest history is the fixed case "a criss-cross whose two bases conflict" in `internal/gitmodel/mergeoracle_test.go`.

What following git needs:

- The best common ancestors in git's order, merged one into the next, each merge against its own merge base (recursive: that pair can be a criss-cross too). A virtual commit is its parents' ancestry, not a stored commit.
- Where the inner merge is clean, its tree is the base: that part is small, and is most real criss-crosses (two branches merged into each other without conflicts). It could be done first, with the rest still declared: the oracle would say how many it settles.
- Where the inner merge conflicts, git keeps the conflict in the base: a content conflict as the file with conflict markers (longer by two at each level, labelled `Temporary merge branch 1` and `2`, xdiff's zealous simplification), a deletion against a change as the changed file, a file in a directory's way moved to `path~Temporary merge branch N`, a binary conflict as one side. `mergeText` only says whether a merge conflicts; it would have to write the conflict as xdiff does, checked against `git merge-file`.
- Renames in the inner merge, followed as in any other ([card 246](../done/246-merge-rename-detection.md)), but with no directory renames there, and a conflict's file left under each of its names.

Then remove `classCrissCross` from the oracle's `declared`, and change the fixed case's class to none.

## Done when

- [ ] At least the clean inner merge: where the best common ancestors merge cleanly, their merged tree is the base. Measure with the oracle how many criss-crosses that settles.
- [ ] The conflicting inner merge too if it is tractable; if not, it stays declared by a narrower class, and what is left goes back to `tasks/backlog/`.
- [ ] A big oracle run (`TWIN_MERGE_ORACLE=8000`, two seeds) finds only declared classes.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, and any recording that moves is explained. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
