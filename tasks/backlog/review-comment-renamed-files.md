# Review comments on a renamed file

> Place and read review comments on a file the pull request renames, diffing its old path against its new one.

Card 134's positions and hunks diff one path (`prproj`'s `fileDiff` at the merge base and the head), so a comment on a renamed file reads the hunks of the whole file as added. GitHub's changed files pair the paths ([diffs](../../docs/diffs.md)); a review comment on a renamed file should number its positions, take its `diff_hunk` and follow its `LEFT` side through the old path. Needs a capture first: a comment on each side of a renamed file with edits, and after a push that renames it again.
