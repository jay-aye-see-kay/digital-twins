# Merge upstream

Card 110 left `repos/merge-upstream` (`POST /repos/{o}/{r}/merge-upstream`, a fork's "Sync fork" button) not implemented: there is no recording of it (card 051's part 2), and it is the first write that reads one repository and writes another.

What it needs:

- An event on the fork, say `fork_branch_synced{repo, branch}`, whose check finds the source repository's branch of the same name and decides GitHub's `merge_type`: `fast-forward` when the fork's branch is an ancestor of the source's, `none` when it already holds it, and `merge` (a merge commit, committed by GitHub) when they diverged without a conflict; a conflict is a 409 (believed from the docs).
- The source's objects copied into the fork's store first. Forks now share the source's history up to the fork (`fetchForkHeads`), so the projection needs a "fetch from the source" step the fork can run at any tick.
- The answer: `{"message", "merge_type", "base_branch": "owner:branch"}`, each value from a capture.

Record it first: a fork in the lab, the source moved ahead, the fork synced (a fast-forward), then again with nothing to do, then with a diverging commit on each side, then with a conflict.

A fork's locked branch may still be synced when its rule has `allow_fork_syncing` (stored by card 174, with no effect until this exists); any other rule on it judges the sync as an update ([branch protection](../../docs/domain-branch-protection.md#what-a-rule-does-to-a-branch)).
