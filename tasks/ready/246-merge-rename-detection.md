# 246: Rename detection in a merge

Card 245's oracle (`TestMergesMatchGit`) declares one class of difference from git by name, `renames`: the twin's merge (`gitmodel`'s `mergeSides`) detects no rename, so a file renamed on one side and changed on the other conflicts as a deletion against a change. git's ort follows the rename and often merges, so the twin can say a pull request conflicts where GitHub would merge it ([git](../../docs/git.md#decisions)). The oracle holds the twin to git's answer with `merge.renames=false`. The smallest history is the fixed case "a file renamed on one side and changed on the other".

What following git needs, each checked by the oracle once `classRenames` leaves its `declared`:

- Each side's renames against the merge base, with the detection diffs already use (`detectRenames`: exact, by basename, by similarity at 50%), and git's limits in a merge.
- The three-way merge of a renamed path: the content merged under the new name; a rename against a deletion, two renames of one file to two names, two files renamed to one name (git's `rename/delete`, `rename/rename` and collision conflicts, all seen in the oracle's runs).
- Directory renames: a file added on one side under a directory the other side renamed moves with it, and by default git reports that as a conflict (`directory rename suggested`, `file in way of directory rename`).

It is most of what ort does beyond a plain three-way merge, so it is a card of its own, and a capture should say first what GitHub's merge does with a renamed and edited file.

## Done when

- [ ] A file renamed on one side and changed on the other merges as git's does, and the oracle's `renames` class is no longer declared, or is narrowed by name to what is left (directory renames may stay declared if they are large: say so).
- [ ] A big oracle run (`TWIN_MERGE_ORACLE=8000`) finds only declared classes.
- [ ] That GitHub's merge follows renames is believed (GitHub merges with git): [git](../../docs/git.md#decisions) says so, with a capture idea.
- [ ] `mergeable` and the merge endpoints give the new answer; the fidelity report doesn't lose ground, and any recording that moves is explained.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`.
