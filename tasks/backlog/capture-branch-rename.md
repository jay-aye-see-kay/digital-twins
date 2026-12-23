# Capture: branch renames that move pull requests

> Record what GitHub does when a branch that something names is renamed, so card 135's believed rules become observed.

Card 135 accepts `repos/rename-branch` for the default branch, a branch with review rules, and a branch an open or closed pull request uses as its base or head, following GitHub's docs ([renaming a branch](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-branches-in-your-repository/renaming-a-branch)). No capture renames such a branch (`git-rest` renames one nothing names). Record, on a throwaway repository in `ghtwin-lab` (never as the admin persona), over both APIs:

- The default branch renamed by a repository admin: `default_branch` and `defaultBranchRef` afterwards, the clone's `HEAD`, and the old name's 301.
- The same rename by a writer (not admin): the status and message (the twin answers a named 501, `prdomain.ErrDefaultBranchNeedsAdmin`; GitHub's REST docs say admin is needed).
- An open pull request's base renamed: its `base.ref` and `baseRefName`; whether its timeline gains a `base_ref_changed` (REST) or `BaseRefChangedEvent`, another event or none, with its actor (the twin: the renamer), `previousRefName` and `currentRefName`; whether `updated_at` bumps, and when (the twin: at once, at the rename's time); whether `base.sha` changes (the twin: no).
- An open pull request's head renamed: `head.ref` and `headRefName`, any timeline event, and whether `updated_at` bumps (the twin: follows, no event, no bump). The same docs page (read 2026-12-23) says GitHub closes an open pull request whose head branch is renamed, which the twin's rule contradicts: check that first, and which webhook it sends ([W23](../../docs/webhooks.md#open-questions)).
- A closed pull request's head and base renamed: `head.ref` and `base.ref` afterwards (the twin: the old names), and whether it can be reopened (the twin: refused while no branch has the old name).
- A protected branch renamed: whether `GET branches/{new}/protection` and the rules follow (the twin: they do).

Then turn each believed rule in docs/domain-pull-requests.md#retargets into a replayed recording, or fix the twin.
