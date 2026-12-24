# 246: Rename detection in a merge

Card 245's oracle (`TestMergesMatchGit`) declares one class of difference from git by name, `renames`: the twin's merge (`gitmodel`'s `mergeSides`) detects no rename, so a file renamed on one side and changed on the other conflicts as a deletion against a change. git's ort follows the rename and often merges, so the twin can say a pull request conflicts where GitHub would merge it ([git](../../docs/git.md#decisions)). The oracle holds the twin to git's answer with `merge.renames=false`. The smallest history is the fixed case "a file renamed on one side and changed on the other".

What following git needs, each checked by the oracle once `classRenames` leaves its `declared`:

- Each side's renames against the merge base, with the detection diffs already use (`detectRenames`: exact, by basename, by similarity at 50%), and git's limits in a merge.
- The three-way merge of a renamed path: the content merged under the new name; a rename against a deletion, two renames of one file to two names, two files renamed to one name (git's `rename/delete`, `rename/rename` and collision conflicts, all seen in the oracle's runs).
- Directory renames: a file added on one side under a directory the other side renamed moves with it, and by default git reports that as a conflict (`directory rename suggested`, `file in way of directory rename`).

It is most of what ort does beyond a plain three-way merge, so it is a card of its own, and a capture should say first what GitHub's merge does with a renamed and edited file.

## Done when

- [x] A file renamed on one side and changed on the other merges as git's does, and the oracle's `renames` class is no longer declared, or is narrowed by name to what is left (directory renames may stay declared if they are large: say so).
- [x] A big oracle run (`TWIN_MERGE_ORACLE=8000`) finds only declared classes.
- [x] That GitHub's merge follows renames is believed (GitHub merges with git): [git](../../docs/git.md#decisions) says so, with a capture idea.
- [x] `mergeable` and the merge endpoints give the new answer; the fidelity report doesn't lose ground, and any recording that moves is explained.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`.

## Outcome

Every merge the store makes follows renames as git's ort does by default: the test merge, merge, squash, rebase, revert and update-branch. `mergeSides` hands over to `mergeRenames` where a side lacks a file of the merge base; every other merge keeps the simple path rules.

**What now matches git** (rules in [git](../../docs/git.md#decisions)):

- `merge_walk.go`: which files each side removed and added, and which removals a rename could matter to, in git's order (it takes a directory only one side changed whole, or leaves it for last).
- `merge_detect.go`: the pairs. The diffs' detection (`rename.go`), with a merge's own differences: no empty files, only wanted sources after the exact renames, a hint from the directory's other files, 7000 for the limit. Two ties fall to the order of git's hash maps (`hashOrder`).
- `merge_dirs.go`: directory renames, with git's default of a conflict. Built, not declared.
- `merge_renames.go`: the renamed file merged under its new name, renames against deletions, one file to two names, two files to one name.

**The oracle.** `renames` is no longer declared. Beside each random history it now makes a three-commit case whose sides move files and whole directories about nested trees (`mergerenames_test.go`), and it counts the merges git answers another way with renames off, so the cases can't stop covering renames. Where git gives up on a directory rename it may list no conflicting file, only a message: the twin names the path the message names. Each difference found on the way is a fixed case, with cases for the rules the random ones rarely reach.

**The big runs**: `TWIN_MERGE_ORACLE=8000` with the oracle's seed (67,750 merges, 8110 of them decided by renames) and again with another seed (67,530, 7932). Only declared classes are left:

| Class | First seed | Second | What it is |
| --- | --- | --- | --- |
| `criss-cross` | 1044 | 1075 | as before |
| `histogram` | 0 | 4 | new, not about renames: ort merges lines with the histogram diff, the twin with Myers. Each such merge equals git's with `-X diff-algorithm=myers`. Card 245's runs missed it. Idea: [histogram-line-merge](../ready/247-histogram-line-merge.md) |
| `markers in a clean merge` | 3 | 4 | new: git calls a merge clean with its own conflict markers left in a file; the twin calls it a conflict |

**Cost.** 22 histories and 22 cases of moves in the normal checks (was 40 histories): 2.3 s of CPU with the machine busy (0.7 s user, the rest system time), most of it writing loose objects.

**Believed**: that GitHub's merge follows renames and leaves a directory rename as a conflict. To capture: [capture-merge-renames](../backlog/capture-merge-renames.md).

No recording's values moved, and no test outside `gitmodel` changed. The agreement suite selects, samples and skips what it did.
