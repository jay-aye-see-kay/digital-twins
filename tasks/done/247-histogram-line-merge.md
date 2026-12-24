# 247: The histogram diff in a merge

> git's ort merges lines with the histogram diff; the twin with Myers.

The merge oracle (`TestMergesMatchGit`) declares the class `histogram` ([git](../../docs/git.md#decisions), found by card 246): `mergeText` finds each side's changes with `xdiffWith`, git's default diff, and ort with `diff-algorithm=histogram` (git's merge-strategies documentation says so). `TestLineMergeMatchesGit` doesn't see it, because `git merge-file` defaults to Myers. The smallest history is the fixed case "a line removed from a file the other side rewrote".

Write git's histogram diff in `gitmodel` (the longest run of lines through the rarest line, then each side of it, falling back to Myers where every shared line is too common), check it with `git merge-file --diff-algorithm=histogram` on random files, use it in `mergeText`, and take `classHistogram` out of `declaredClasses`. Random files here are short with few lines repeated, so real code may differ more often than the oracle's count: measure on the merges of a real repository first.

## Done when

- [x] The histogram diff is checked against `git merge-file --diff-algorithm=histogram` on seeded random files, repeated lines included, as `TestLineMergeMatchesGit` checks Myers.
- [x] `mergeText` uses it, `classHistogram` is no longer declared, and a big oracle run (`TWIN_MERGE_ORACLE=8000`, two seeds) finds only declared classes.
- [x] Diffs served by the APIs (patches, changed files) keep Myers, as git's default: nothing there moves.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, and any recording that moves is explained. Never run `mise run mutants`.

## Outcome

Every merge the store makes finds each side's changed lines with git's histogram diff (`internal/gitmodel/histogram.go`, `mergeDiff`), as ort does. The rules are in [git](../../docs/git.md#decisions). Patches, line counts and blame still go through `xdiff` (Myers), whose passes did not change.

**Against git.** Two tests, both seeded:

- `TestHistogramDiffMatchesGit`: the diff itself, against `git diff --histogram --no-indent-heuristic` on 1500 pairs of files, all in one git process. A line merge hides most differences in a diff, so this is the stricter check. Most files are full of repeated lines, and some have shared lines that repeat about 64 times, around the limit. 0 wrong, and 0 in a run of 60,000 pairs; 661 of the 1500 are diffed another way by default.
- `TestLineMergeMatchesGit`: now against `git merge-file --diff-algorithm=histogram`; half of its 600 cases are full of repeated lines. 0 wrong. With `mergeText` put back to Myers it fails.

No class had to be declared.

**What the test corrected.** The algorithm from memory was wrong for about 2% of pairs: git 2.56.1 diffs two groups of changes again, with Myers, once sliding has brought them into line, so that no line both sides have is left changed. Older gits don't, and the two tests skip by name there. Which one GitHub runs is not known (believed: the new one).

**Real code**, measured once on this repository's history: 2500 changed files, 0 wrong, 105 diffed another way by Myers; 120 files both sides of a merge changed, 0 wrong, 2 merged another way by Myers. So real code does differ more often than the oracle's random files.

**The oracle.** `histogram` is no longer declared, and its fixed case agrees with git. `TWIN_MERGE_ORACLE_SEED` sets another seed. `TWIN_MERGE_ORACLE=8000`, only declared classes:

| Class                      | Seed 20261224 (67,750 merges) | Seed 71 (67,680) |
| -------------------------- | ----------------------------- | ---------------- |
| `criss-cross`              | 1044                          | 1053             |
| `markers in a clean merge` | 3                             | 3                |

**Two more differences**, found by the second seed and not about the diff, both older than this card. Each is kept as a fixed case:

- Two symbolic links where the base had a regular file: one with that file's content takes the other in git, and the twin conflicted. Fixed in `mergeEntry`.
- `markers in a clean merge` has a second form: the other side's file at the rename's new name is empty, so the one with git's markers in it wins. The twin put markers of its own in a clean tree. It now conflicts, as declared, and [git](../../docs/git.md#decisions) names both forms.

**Rename detection** uses no line diff: it compares hashed spans of content, so it did not change.

**Moved.** No recording's values, and no test outside `gitmodel`. The agreement suite selects, samples and skips what it did.

`mise run verify` passes; the replay reads `total  95.8%  (5258 steps, 562749 values, 23404 diverged, 0 unexplained)`, as before.
