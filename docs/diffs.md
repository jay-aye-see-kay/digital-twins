# Diffs

> How `gitmodel` computes a pull request's changed files the way GitHub shows them: git's default diff with one extra line of inter-hunk context, git's function headings, git's rename detection and binary rule, and the patch GitHub leaves out; and a pull request's whole diff and patch, which are `git diff` and `git format-patch` (card 038). All of it is checked against the git binary, and the settings were observed on GitHub (card 024).

Recorded in the `diffs` and `diff-lines` captures and replayed by the [fidelity replay](fidelity.md), so these rules are known, not believed: every patch GitHub showed there is the twin's, byte for byte.

A changed file's counts, patch and status feed REST's `pulls/list-files`, GraphQL's `files`, the PR's `additions`, `deletions` and `changedFiles`, a review comment's `diff_hunk`, and where a thread's line moves after a push. They are all derived from the commits a push carries ([pull request events](pull-request-events.md)), so they have to be git's answers, not just plausible ones.

## What GitHub runs

GitHub's patch for a file equals `git diff -U3 --inter-hunk-context=1` with git's default (Myers) algorithm, from the first `@@` line, with no trailing newline. This was observed on 2026-12-01 by comparing the `patch` of every file of 260 merged cli/cli pull requests with git's output on a clone, read-only:

| Setting | Files that match GitHub's patch, of 1759 |
| --- | --- |
| `-U3 --inter-hunk-context=1`, Myers (what the twin does) | 1751 |
| Git's default inter-hunk context (0) | about 112 fewer |
| `--minimal` | 14 fewer |

The other 8 had the text `\u0000`, `\u0008`, `\u001b` or `\u001f` where GitHub showed caret notation (`\^@`, `\^H`, `\^[`, `\^_`). The `diffs` capture wrote those same escapes as text, and real ESC and SOH bytes, and GitHub's patch came back exactly as written. So whatever the cli/cli files hold, it isn't that, and the twin does nothing special.

`internal/gitmodel/xdiff.go` is an independent Go implementation of the behaviour of git's xdiff (`xdl_do_diff` with the default flags): trimming of the common start and end, discarding lines with no match (and runs of lines with too many matches), the Myers split with its heuristics and cost limit, and the slide of each change group with git's indent heuristic. It is written from git's documented behaviour and checked against the git binary, not copied from git's source. This matters for the open-source release: git is GPLv2 and xdiff is LGPL, so the twin carries no git code.

## Headings

Git prints the enclosing "function" after each hunk's `@@ … @@`. With no `.gitattributes`, the rule is git's default (`def_ff`): the nearest line before the hunk that starts with an ASCII letter, `_` or `$`, cut to 80 bytes and with trailing whitespace trimmed. If none is found back to where the previous hunk's search began, the hunk repeats the previous heading. GitHub's headings matched git's on every file above, including Go (`func …`, `loop:`, `require (`), YAML and Markdown. So a review comment's `diff_hunk` also carries its heading.

## Renames

A file removed and a similar file added is one `renamed` file at its new path, with `previous_filename` on REST (sent last, after `patch`) and `RENAMED` on GraphQL. It counts once in `changedFiles` (observed on github/docs pull request 47007). An unchanged rename has 0 changes and no `patch`.

`rename.go` finds renames as `git diff` does by default (`diff.renames`):

1. **Exact renames**: identical content, preferring a source with the destination's basename.
2. **Basename matches**: a basename that is unique among the remaining sources and the remaining destinations pairs at 75% similarity.
3. **The rest**: each destination keeps its 4 best sources, all the pairs sorted best first (same basename wins ties), and each pair is taken while both ends are free and it is at least 50% similar. Past 1000² pairs only exact renames are found, as git's `diff.renameLimit`.

Similarity is git's estimate: the content is cut into spans at each newline or every 64 bytes, a CR before an LF is skipped in text, and the score is the bytes of the destination found in the source as a share of the larger file. Copies aren't detected (`git diff` doesn't look for them by default), and a modified file is never a rename source.

## Binary files and large patches

- **Binary**: a NUL byte in the first 8000 bytes of either side, as git decides with no `.gitattributes`. The file counts 0 additions and 0 deletions and has no `patch` (observed on github/docs: PNGs added and modified).
- **Too large**: GitHub shows a patch only under two caps: **fewer than 3000 changes** (additions plus deletions) and **fewer than 102,400 bytes** (100 KiB). Past either, the file keeps its counts and has no patch. Both were recorded at the edge: 2999 changes and 102,399 bytes shown, 3000 changes (added or rewritten) and 102,400 bytes not. On cli/cli, too, a 3133-line file and patches from 105,175 bytes had none.
- **Empty**: an empty added file has no `patch` (observed).
- **Modes**: a file's mode is part of the diff, as git shows it ([git domain](domain-git.md#diffs-of-modes)). A mode change alone is a modified file with 0 additions, 0 deletions and no hunks; a symlink's content is its target (with no newline); a submodule's is `Subproject commit <sha>`. Only regular files are renamed by similarity, and an exact rename keeps the type. What REST's `status` says for a mode or type change (the spec lists `changed`) isn't observed, so the twin says `modified`.
- **Content**: a seed carries file content as text (`content`, which must be UTF-8 so JSON keeps the exact bytes) or as base64 (`content_base64`, for any bytes). The story builder's `Binary` picks the right one.

## The whole diff and patch

A pull request's diff and patch media types ([REST pull requests](rest-pull-requests.md#media-types), card 038) are git's own commands, not the files' patches joined: `git diff <merge base> <head>` and `git format-patch --always --no-signature --stdout <merge base>..<head>`, observed byte for byte on 35 cli/cli pull requests on 2026-12-02 (read-only, anonymously; not the test org). [`text.go`](../internal/gitmodel/text.go) writes them from the model:

- **git's default inter-hunk context**, 0, not the files' 1 (5 diffs and 7 patches of the sample tell them apart), with the same headings and rename detection as above;
- **headers**: `diff --git`, `new file mode`, `deleted file mode`, `similarity index` (the rename's score as a whole percentage, 100 for an exact one, which then has no `index` line), `rename from`/`to`, `index <old>..<new> <mode>` (the mode only when it didn't change), `old mode`/`new mode`, `mode change` summary lines, `--- a/…` and `+++ b/…` (or `/dev/null`, a tab after a name with a space), paths with a control character, quote, backslash or byte that isn't ASCII C-quoted (`core.quotePath`), and an empty file added or removed with headers only;
- **binary files**: `Binary files a/x and b/x differ` in the diff (observed on cli/cli #12866). In the patch format-patch writes a `GIT binary patch` (deflated, base85) whose bytes depend on the zlib that made them: GitHub's aren't local git's, so `FormatPatch` refuses with `ErrBinaryPatch` and REST answers 501;
- **each mail**: `From <sha> Mon Sep 17 00:00:00 2001`, `From:` (the name RFC 2047-encoded if it isn't ASCII, RFC 822-quoted if it has a special such as `.` or `[`, folded at 78 columns, the address on its own line if it doesn't fit), `Date:` in RFC 2822 with the author's zone, `Subject: [PATCH i/n]` (the first paragraph's lines joined, folded, or encoded words broken at 76 columns), MIME headers when the message isn't ASCII, the body with trailing whitespace trimmed, then `---`, the diffstat at 72 columns (names cut from the left with `...`, renames as `dir/{a => b}`, the graph scaled, `Bin X -> Y bytes`), the totals, `create`/`delete`/`rename` summary lines, a blank line and the diff; mails are separated by a blank line, merge commits left out, an empty commit kept with no `---`;
- **abbreviation**: 7 hex digits, git's minimum. GitHub showed 11 on cli/cli, git's automatic length for its object count; for a test-sized repository git's automatic length is 7. A 7-digit clash, which git would lengthen, isn't modelled.

`TestDiffAndPatchMatchGit` checks both against `git diff` and `git format-patch` on 80 random histories: every case above (it fails if the rounds stop covering one): renames, binary changes, long, encoded and quoted names and subjects, empty commits, and big additions that scale the diffstat. Mutating the stat width, the fold width, the inter-hunk context, the label tab or the rename braces fails it. End to end, the twelve base-world pull requests' diffs and patches served over REST equalled `git diff` and `git format-patch` on a clone of the twin (by hand, 2026-12-02), and `gh pr diff` and `gh pr diff --patch` print them.

## The oracle

`internal/gitmodel/gitoracle_test.go` checks the twin against the git binary:

- `TestRandomPatchesMatchGit` and `TestLargePatchesMatchGit` compare patches, headings included, on random files, files with many repeated lines, and 3000-line files with runs reversed and moved. Each part of the algorithm was mutated in turn to check that some case fails. The exception is the Myers long-snake shortcut, which needs files of more than 32,768 lines.
- `TestLineCountsMatchGit` compares `git diff --no-index --numstat -z` on 400 random tree pairs, covering renames (edited up to 50% and past it, competing identical sources, shared basenames, long lines, CRLF) and binary files. Mutating the thresholds, the basename preferences, the span length or the CR rule fails it.

## Not modelled

- Copies, `.gitattributes` (diff drivers, `binary`, custom headings) and `diff.renameLimit` settings: GitHub's repositories may set these, and the twin uses git's defaults.
- `pull_git` recomputes every open pull request's files on every pull request event. That's fine at test scale ([backlog](../tasks/backlog/pull-git-recompute.md)).
