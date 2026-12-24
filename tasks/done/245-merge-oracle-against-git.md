# 245: Check merges against git on random histories

`gitmodel` makes every merge itself (`MergeTrees`, `Store.MergeBase`, `Store.TestMerge`), and only its line merge is checked against git: `TestLineMergeMatchesGit` runs 600 random cases through `git merge-file`. The tree rules and the merge base are checked only by hand-written cases.

Two known gaps:

- **The merge base.** `Store.MergeBase` (`gitmodel/store.go`) picks the newest of several best common ancestors (a criss-cross history) by committer date, then the smallest SHA. git's ort merges them into a virtual base and merges against that, so a criss-cross merge can differ, in its tree or in whether it conflicts (believed, [git](../../docs/git.md#decisions)).
- **Whole-file rules**: delete/modify, add/add, binary files, a file on one side where the other has a directory, and renames (not detected in a merge, by design).

Idea: a seeded random-history oracle. Build random histories in the model (branches, merges between them, criss-crosses), with random trees that hit the cases above, write them as a real repository, and compare the twin's merge of two tips with `git merge-tree --write-tree` (needs git 2.38 or later): the same conflicting paths, and for a clean merge the same tree SHA. Shrink a failing case to the smallest history. Then decide per difference whether to follow git (likely for the virtual base) or declare it.

## Done when

- [x] The oracle is seeded (`internal/rng`), runs with real `git` in the normal checks at a size that costs a second or two, and skips by name where git is older than 2.38.
- [x] Every difference found is shrunk to its smallest history and either fixed in `gitmodel` where the fix is small and git is plainly right, or written into [git](../../docs/git.md#decisions) and excluded by name, with a backlog idea. The criss-cross virtual base is not built in this card unless it is small.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`.

## Outcome

`TestMergesMatchGit` (`internal/gitmodel/mergeoracle_test.go`) is the oracle. It makes seeded random histories in the model (`internal/rng`, seed 20261224): commits that edit an earlier commit's tree, merges, pairs merged both ways round (a criss-cross of what is built on them), second roots, and times that tie or run backwards. The trees use nine paths, so the sides collide: deletions against changes, files added on both sides, binary files, a file against a directory, renames of files and of a directory, the executable bit and symbolic links. Everything is written as one bare repository by `gitrepo.Write`, as the twin writes one, and each merge (`Store.TestMergeCommit`: the merge base, the tree rules, the modes) is compared with `git merge-tree --write-tree`: the same conflicting paths, or the same tree SHA. All the merges of a run go through two git processes (`--stdin`), one with git's defaults and one with `merge.renames=false`.

**Classes, told apart without looking at the difference.** A criss-cross is a pair with more than one best common ancestor, counted from ancestry. `renames` is a merge where the twin equals git with renames off. Anything else is named from the conflicts git reports and whether the twin merged, and fails. A criss-cross is also run "flattened" (the twin's base as a root, the two sides as its children), so its tree rules are checked apart from the choice of base.

**Shrinking.** A failing case is reduced one step at a time while its class stays the same: commits neither tip reaches, a tip moved to its parent, a commit taken out of the middle, a parent dropped, a path, a file put back as its parent had it, a line, a mode, plain times. The test prints the smallest history as a Go literal. Each one found is in `fixedMergeCases` (`TestFixedMergesMatchGit`), with the class it must have: none for the fixed ones, the declared class for the two declared.

**What it found**, over runs of up to 8000 histories, each at its smallest. The last run, 8000 histories and 59,724 merges, found only the two declared classes:

| Difference | Smallest history | Outcome |
| --- | --- | --- |
| A file on one side where the other has a directory merged cleanly, into a tree with a file and a directory of one name, which no tree can hold | two commits: `d`, and `d/y` | fixed: `fileInTheWay` |
| A file in the way of a directory that a change against a deletion keeps | three commits: `d/y`; `d/y` edited; `d/y` deleted and `d` added | fixed: the conflict's tree keeps the changed side, as git leaves it |
| The executable bit alone against a deletion merged cleanly; git conflicts | three commits: `f`; `f` executable; `f` deleted | fixed: a path merges as mode and content together (`mergeEntry`) |
| The executable bit on one side and a binary change on the other conflicted; git merges | three commits: `f`; `f` binary; `f` executable | fixed: a side that left the content alone takes the other's before the binary rule |
| Two regular files where the base had a symbolic link conflicted; git merges them against an empty base | three commits: `f` a link; `f` a file; `f` an empty file | fixed (1 merge in 22,356 showed it) |
| A symbolic link made a regular file of the same bytes on one side, and another file on the other, conflicted; git takes the other file | three commits: `f` a link to `a`; `f` a file holding `a`; `f` another file | fixed (4 merges in 59,724) |
| A file renamed on one side and changed on the other conflicts; git follows the rename | three commits: `n/x`; moved to `d`; `n/x` emptied | declared: `renames` |
| A criss-cross: the twin merges against the newest base and is clean; git's virtual base holds the bases' own conflict, and it conflicts | four commits: two roots with `d/y`, each merged into the other, one keeping each side | declared: `criss-cross` |

**Fixed in `gitmodel`.** `mergeSides` replaces `MergeTrees` plus `threeWayModes` for every merge the store makes (the test merge, merge, squash, rebase, revert): one rule per path over its mode and content. `MergeTrees` stays, for trees of regular files. No test outside the oracle changed, and the replay's report is the same.

**Declared**, in [git](../../docs/git.md#decisions), each counted on every run and excluded by name:

- `criss-cross`: 1007 of the 1893 criss-cross merges in that run differ. The virtual base was not built: the smallest case already needs the bases' conflict written into the base with git's markers, which `mergeText` can't write. Idea: [criss-cross-virtual-base](../backlog/criss-cross-virtual-base.md), which says the part where the bases merge cleanly is the smaller one and could go first.
- `renames`: 4029 merges in that run. Every one equals git's merge with renames off. Idea: [merge-rename-detection](../ready/246-merge-rename-detection.md).

Not in the oracle: submodules ([merge-oracle-submodules](../backlog/merge-oracle-submodules.md)).

**Cost.** The normal checks run 40 histories, about 300 merges: 1.5 s of CPU for the oracle and the fixed cases together, git included, most of it `gitrepo.Write`'s loose objects (measured with `time` on the test binary). `TWIN_MERGE_ORACLE=<n>` runs n histories; 8000 take a few minutes. Coverage floors fail the test if the random cases stop reaching a kind of conflict or a declared class.

**git versions.** Older than 2.38: skipped by name. `--stdin` needs 2.40 (believed, from memory of the release notes; this machine has 2.56.1); on 2.38 and 2.39 each merge runs in a process of its own. That path was run here with `TWIN_MERGE_ORACLE_NO_STDIN=1`, which forces it, and gave the same answers.

`internal/gitmodel/export_test.go` exports `finish` to the tests as `NewTestCommit`: a history's merge commits have trees no plan would make.

The agreement suite selects, samples and skips what it did.

`mise run verify` passes; the replay reads `total  95.8%  (5258 steps, 562749 values, 23404 diverged, 0 unexplained)`.
