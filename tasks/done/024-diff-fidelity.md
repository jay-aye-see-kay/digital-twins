# 024: Diff fidelity

Depends on: 017, 018

## Goal

A pull request's changed files are what GitHub shows: the same patches, hunk headings, counts, renames and binary files, so a consumer reading `files`, `patch` or a review comment's `diff_hunk` can't tell the twin from GitHub.

## Context

The backlog card `diff-fidelity`. `gitmodel` made minimal LCS diffs with three lines of context. It found no renames, no binary files and no headings, so its patches differed from GitHub's wherever LCS and git chose different lines, or two changes were 7 lines apart.

## In scope

- Find GitHub's diff settings from real pull requests, and match them.
- Function headings after `@@`, git's default rule.
- Rename detection as `git diff` does it by default; `renamed`, `previous_filename` and `RENAMED`.
- Binary files: no lines counted, no patch. Seeds that carry any bytes.
- The large-patch omission.
- The git oracle extended to all of it.

## Out of scope

Copies, `.gitattributes`, GitHub's caret display of escapes, and an incremental `pull_git`.

## Outcome

- **GitHub's settings were found by observation** (2026-12-01, read-only, on public cli/cli and github/docs pull requests). GitHub's patch is `git diff -U3 --inter-hunk-context=1` with the default Myers algorithm. 1751 of 1759 files match. The other 8 differ only by GitHub's caret display of literal escapes. Headings are git's default rule on every file. Renames are `renamed`/`RENAMED` with `previous_filename` last. A binary file has 0 counts and no patch. Patches up to 101,994 bytes were shown and none from 105,175, so the twin's cap of 100 KiB is believed.
- **`gitmodel/xdiff.go`** is an independent implementation of git's xdiff behaviour: trimming, discarding, the Myers split with its heuristics, and the slide with the indent heuristic. Patches and headings match the git binary on random, repetitive and large reordered files. Each part was mutated to check that a case fails, except the long-snake shortcut, which needs more than 32,768 lines.
- **`gitmodel/rename.go`**: git's exact, basename and similarity passes with its thresholds and span hashing. Checked against `git diff --no-index --numstat` on 400 random tree pairs, and each threshold, preference and hashing detail was mutated to check that a case fails.
- **Wired through**: `pull_files` has `renamed` and `previous_path`, and its patch is empty when GitHub shows none. REST serves `previous_filename`, and GraphQL serves `RENAMED`. Seeds gain `content_base64` and refuse non-UTF-8 `content`, which JSON would corrupt. The story builder gains `Binary`. Review comments' `diff_hunk` now carries headings and GitHub's hunk joins.
- **Fidelity replay unchanged** (84.4%, 0 unexplained): no recording lists files yet. A capture of a pull request's files in the test org would turn "observed on public repositories" into recorded fidelity.
- **Licence**: the diff and rename code is written from git's behaviour and checked against the binary, not copied from git's GPLv2/LGPL source.
- Docs: [diffs](../../docs/diffs.md). Left in the backlog: pull-git-recompute.
