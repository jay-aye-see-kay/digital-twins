# Capture pull request draft transitions

> Settle the unobserved GraphQL draft mutation rules against GitHub.

In the test org, record `convertPullRequestToDraft` and `markPullRequestReadyForReview` with an open PR as its author without write, a writer who is not the author, and a read-only non-author. Capture repeated toggles, closed and merged PRs, an archived repository, a viewer blocked by the repository owner, a wrong-type node ID, and an installation token with and without `pull_requests=write`. Also capture classic tokens without `repo` or `public_repo`. Record the error shape and whether the PR, its timestamps and timeline change; use throwaway PRs and restore any repository settings. Compare with [the twin's current rules](../../docs/graphql-pull-requests.md#draft-and-ready) before lifting refusals.

Card [273](../done/273-pull-request-and-search-extras.md) left every case refused: the schema says only that each mutation converts or marks the pull request, with no word of a redundant toggle, a closed pull request, an archived repository or a blocked viewer, and REST has no such write to go by.
