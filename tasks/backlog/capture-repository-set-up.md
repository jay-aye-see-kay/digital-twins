# Capture: a new repository's first seconds

> What a read shows between a repository's creation and the last of its default labels, which card 281 had to choose.

The twin dates a new repository's default labels at its `created_at` until the clock reaches the moment the last is made, and an organisation's default issue types likewise ([consistency](../../docs/consistency.md#repository-set-up)). Believed: GitHub shows no time to come, but it may show fewer labels, or none.

As `owner`, one throwaway repository with `auto_init` (`cap-setup-<time>`), and from its 201 on, one round a second for 8 s, reads only:

1. `GET /repos/{o}/{r}`: `created_at`, `updated_at`, `pushed_at`, against the answer's `Date`.
2. `GET /repos/{o}/{r}/labels`: how many, and each one's times over GraphQL (`labels(first: 10) { nodes { name createdAt updatedAt } }`; REST's have none).
3. `GET /repos/{o}/{r}/commits`: the initial commit's date.

Then delete it. That is 2 writes and about 32 reads. A second repository, with an issue opened with the label `bug` right after its 201, says whether a label not made yet can be used: a third and a fourth write.

An organisation's issue types need a new organisation, so leave them until one is made for another reason: read `GET /orgs/{org}/issue-types` every second from its creation.

Settles: whether the labels are missing or dated early in those seconds, whether `updated_at` moves again when they are made, and whether a creation can be read before its set-up at all.
