# Capture a criss-cross merge

> Does GitHub's test merge use git's virtual base where two branches have several merge bases?

The twin merges the merge bases into a virtual one, as git's ort does ([git](../../docs/git.md#decisions), card 282). That GitHub's merge does too is believed. One pull request can tell: push a root, two children of it that change one line of a file two ways, and each merged into the other, one merge keeping each side's line. Open a pull request from one merge to the other.

- `mergeable: false`: the base is virtual, as git's is.
- `mergeable: true`: GitHub picked one base. Which one shows in the file at `refs/pull/N/merge`.

A second one, whose bases merge cleanly, isn't needed unless the first says `true`.
