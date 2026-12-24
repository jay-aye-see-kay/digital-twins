# Capture: a merge that follows renames

> Whether GitHub's merge follows a rename as git's does by default.

The twin's merges follow renames ([git](../../docs/git.md#decisions), card 246), checked against `git merge-tree` and believed of GitHub. On a scratch repository of the test org, open a pull request for each and read `mergeable`, `mergeable_state` and, where it is clean, the merge commit's tree:

- a file of ten lines renamed on the head, one line of it changed on the base (git: clean, the change under the new name);
- the same file deleted on the base (git: conflict);
- the file renamed to two names, one a side (git: conflict);
- a directory renamed on the head, and a file added in it on the base (git's default: a conflict, `directory rename suggested`; with `merge.directoryRenames` true or false, clean, with the file in the new or the old directory). This is the one a server is likeliest to set another way.

Then merge the first by squash and by rebase, and revert it.
