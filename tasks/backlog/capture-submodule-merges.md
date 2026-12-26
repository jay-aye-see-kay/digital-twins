# Capture: a merge of submodules

> Whether GitHub's merge treats a submodule as git does without the submodule's objects.

The twin conflicts wherever two sides pin a submodule to different commits ([git domain](../../docs/domain-git.md#merges-and-modes), card 291), as `git merge-tree` does in a bare repository. GitHub could know more: the submodule may be a repository it hosts. On a scratch repository of the test org, with a submodule of another one there, open a pull request for each and read `mergeable` and `mergeable_state`:

- both sides move it, the head to a commit that contains the base's (git without the objects: conflict; with them: clean, the head's);
- both sides move it, to commits on two branches (git: conflict either way);
- one side removes it, the other moves it (git: conflict).

The first is the one that tells.
