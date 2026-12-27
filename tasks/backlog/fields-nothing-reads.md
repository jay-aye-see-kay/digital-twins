# Served GraphQL fields that nothing reads

> Served, with a counterpart on neither REST nor a recording, and asked for by no test. Found as the agreement suite's coverage was made to account for every served field (card 350).

`Issue.bodyUrl` and `bodyResourcePath` (served as the issue's own URL, where GitHub's may end in an anchor of the body), `PullRequestReviewComment.draftedAt`, `PullRequestRevisionMarker.lastSeenCommit`, `MergeQueueEntry.enqueuedAt`, `App.logoUrl`, `Submodule.pathRaw`, `TreeEntry.pathRaw`, and `Team.editTeamResourcePath`, `membersResourcePath` and `repositoriesUrl`.

- A read-only capture of the first two on any issue would settle them; they are the likeliest to be wrong.
- The rest need a line each in the test of their type in `internal/github/graphql`.
