# GraphQL pull request extras

Needs test org: for the items marked "record first".

Left `NOT_IMPLEMENTED` by card 018 ([GraphQL pull requests](../../docs/graphql-pull-requests.md#not-implemented)), roughly by how often consumers ask (card 027 did `latestReviews`, `latestOpinionatedReviews`, `lastEditedAt`, `publishedAt`, `totalCommentsCount`, `mergeStateStatus` and `Commit.pushedDate`, card 035 the `COMMENTS` and `UPDATED_AT` orders, 096 the reaction groups, 128 `timelineItems`):

- `node(id:)` for reactions, commits and PR commits.
- A cursor error when `pageInfo` is selected: GitHub nulls the connection and puts the error at `pageInfo`'s first field; the twin fails the connection (`connection.go`).
