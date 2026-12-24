# 247: The histogram diff in a merge

> git's ort merges lines with the histogram diff; the twin with Myers.

The merge oracle (`TestMergesMatchGit`) declares the class `histogram` ([git](../../docs/git.md#decisions), found by card 246): `mergeText` finds each side's changes with `xdiffWith`, git's default diff, and ort with `diff-algorithm=histogram` (git's merge-strategies documentation says so). `TestLineMergeMatchesGit` doesn't see it, because `git merge-file` defaults to Myers. The smallest history is the fixed case "a line removed from a file the other side rewrote".

Write git's histogram diff in `gitmodel` (the longest run of lines through the rarest line, then each side of it, falling back to Myers where every shared line is too common), check it with `git merge-file --diff-algorithm=histogram` on random files, use it in `mergeText`, and take `classHistogram` out of `declaredClasses`. Random files here are short with few lines repeated, so real code may differ more often than the oracle's count: measure on the merges of a real repository first.

## Done when

- [ ] The histogram diff is checked against `git merge-file --diff-algorithm=histogram` on seeded random files, repeated lines included, as `TestLineMergeMatchesGit` checks Myers.
- [ ] `mergeText` uses it, `classHistogram` is no longer declared, and a big oracle run (`TWIN_MERGE_ORACLE=8000`, two seeds) finds only declared classes.
- [ ] Diffs served by the APIs (patches, changed files) keep Myers, as git's default: nothing there moves.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, and any recording that moves is explained. Never run `mise run mutants`.
