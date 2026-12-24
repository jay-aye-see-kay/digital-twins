# Merge upstream

Card 274 serves `POST /repos/{o}/{r}/merge-upstream` for a fast-forward, a conflict and a branch or upstream that isn't there ([syncing a fork](../../docs/domain-git.md#syncing-a-fork)), believed from the pinned description. Still refused by name, as nothing settles them:

- **Nothing to sync** (`merge_type: "none"`): the description names the type and gives no message for it.
- **Both have moved** (`merge_type: "merge"`): the merge commit's message, author and committer, and the answer's message, are in no document.
- **A branch the fork hasn't got**, and **an upstream the caller can't read**: no document says whether GitHub makes the branch, or which status it answers.
- **A sync a rule refuses**: its status and words, as for `repos/merge` (B15 of [branch protection](../../docs/domain-branch-protection.md#open-questions)).

Record, in the lab: a fork, its source moved ahead, the fork synced (a fast-forward), then again with nothing to do, then with a commit on each side, then with a conflict, then a branch only the source has, then a repository that is no fork. The words of the 409 and 422 are the description's until then.
