# Capture: GraphQL merge mutations

> Record card 124's mutations on the test org, so their believed answers become observed.

No capture sends `mergePullRequest`, `updatePullRequestBranch`, `revertPullRequest`, `enablePullRequestAutoMerge` or `disablePullRequestAutoMerge`. Record, as alpha on `ghtwin-lab/sandbox-a` (never as the admin persona):

- `mergePullRequest` with each `mergeMethod`, with `commitHeadline` and `commitBody`, and the payload's `actor`; then again on the merged pull request. Its errors: a stale `expectedHeadOid`, a conflict, the review rule unmet, a draft, a closed pull request, a reader, `authorEmail`.
- `updatePullRequestBranch` with `MERGE` and `REBASE`: the commit it makes (message, author, committer), whether `headRefOid` moves before the payload answers; a stale `expectedHeadOid`, a head already up to date, a conflict, a reader, a fork's head.
- `revertPullRequest` of a merge, a squash and a rebase of several commits: the branch name, the commit (message, author, committer, parents), the new pull request's title, body and draft state; again once the branch is there; a pull request that isn't merged; a revert that conflicts.
- `enablePullRequestAutoMerge` on a repository that doesn't allow it, on a clean pull request, on one blocked by a review rule (the `autoMergeRequest` it reads, and the merge once alpha's approval arrives), a draft, `includeStack`; `disablePullRequestAutoMerge` with and without one enabled. The twin serves these from public pages: [its rules](../../docs/domain-pull-requests.md#auto-merge), and questions P25 to P30 there say what to ask. With an App listening, W71 and W72 of [webhooks](../../docs/webhooks.md#open-questions).

Then turn each believed rule in docs/graphql-pull-requests.md#merging into a replayed recording, or fix the twin.
