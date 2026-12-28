# Capture what reactions do at their edges

What card [352](../done/352-reactions-audit-fixes.md) left believed or refused by name ([the table](../../docs/domain-issues.md#what-was-checked-of-reactions)). Needs the test org: two people who aren't flagged, one with write and one who only reads, and the App.

In a public repository, on an issue, a pull request, a comment of each, a review and a review comment, each over REST (both versions) and GraphQL, with status, message and `errors`:

- Lock the conversation. A reaction by the reader, by the one with write and by the owner (`POST .../reactions`, `addReaction`): GitHub's docs say reactions are "disabled for all users" there. Taking back one made before the lock. `viewerCanReact` for each of them. Unlock, and the same again.
- Archive the repository: a reaction, and taking one back.
- The owner taking back the reader's reaction (`DELETE .../reactions/{id}`): 204, or the 403 that another reader gets?
- A list with `content=bogus`, and with `content=` empty.
- `reactionGroups { createdAt }` of a group with two reactions made a minute apart: the first's time or the last's? After the first is taken back?
- `reactionGroups { viewerHasReacted reactors(first: 1) { totalCount nodes { __typename } edges { cursor reactedAt } pageInfo { hasNextPage endCursor } } }` for a group with two and for an empty one, and `reactions { viewerHasReacted }` with a `content` the viewer didn't use.
- A reaction by the App's installation token, with `issues:write` alone and `pull_requests:write` alone, on a plain issue, a pull request, a conversation comment and a review comment (REST), and on a review (`addReaction`); taking back a person's; in a locked conversation; then `Reaction.user` and `reactors` for it over GraphQL, and REST's `user`.
- With a webhook on the repository and the events feed read before and after: that a reaction sends and lists nothing.
