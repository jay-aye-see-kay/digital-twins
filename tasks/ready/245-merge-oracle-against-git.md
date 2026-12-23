# 245: Check merges against git on random histories

`gitmodel` makes every merge itself (`MergeTrees`, `Store.MergeBase`, `Store.TestMerge`), and only its line merge is checked against git: `TestLineMergeMatchesGit` runs 600 random cases through `git merge-file`. The tree rules and the merge base are checked only by hand-written cases.

Two known gaps:

- **The merge base.** `Store.MergeBase` (`gitmodel/store.go`) picks the newest of several best common ancestors (a criss-cross history) by committer date, then the smallest SHA. git's ort merges them into a virtual base and merges against that, so a criss-cross merge can differ, in its tree or in whether it conflicts (believed, [git](../../docs/git.md#decisions)).
- **Whole-file rules**: delete/modify, add/add, binary files, a file on one side where the other has a directory, and renames (not detected in a merge, by design).

Idea: a seeded random-history oracle. Build random histories in the model (branches, merges between them, criss-crosses), with random trees that hit the cases above, write them as a real repository, and compare the twin's merge of two tips with `git merge-tree --write-tree` (needs git 2.38 or later): the same conflicting paths, and for a clean merge the same tree SHA. Shrink a failing case to the smallest history. Then decide per difference whether to follow git (likely for the virtual base) or declare it.

## Done when

- [ ] The oracle is seeded (`internal/rng`), runs with real `git` in the normal checks at a size that costs a second or two, and skips by name where git is older than 2.38.
- [ ] Every difference found is shrunk to its smallest history and either fixed in `gitmodel` where the fix is small and git is plainly right, or written into [git](../../docs/git.md#decisions) and excluded by name, with a backlog idea. The criss-cross virtual base is not built in this card unless it is small.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`.
