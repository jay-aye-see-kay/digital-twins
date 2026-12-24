# 270: Read extras the pinned specs settle

## Goal

Serve the unserved reads in built domains that the pinned specs and docs settle without a capture, from the backlog notes `graphql-pull-request-extras.md`, `rest-media-type-extras.md`, `order-by-stars.md` and `fork-lifecycle-extras.md`.

## Context

Each note lists fields, media types or orderings refused by name today. Some need evidence the twin doesn't have: those stay refused.

## In scope

- For each item in those four notes: serve it over both APIs where both have it, if the pinned description or schema and GitHub's docs settle its behaviour (believed, with its source); otherwise leave it refused and say why in the note.
- The agreement suite's coverage for what is newly served, as earlier cards did.
- Cut each note to what is left, or delete it when nothing is.

## Done when

- [x] What "In scope" says is served or refused by name, with a workflow test as a consumer and a [contract](../../docs/contracts.md) row.
- [x] The home doc says what is built, how sure we are, and the open questions.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

Three of the notes' items are served, one was already done, and the rest stay refused by name with what isn't known.

**Served**

- **`node(id:)` and `nodes(ids:)` of a commit, a pull request's commit and a reaction** (believed, from the schema). GraphQL only: REST has no such read. How it works: [parts by node ID](../../docs/graphql-pull-requests.md#parts-by-node-id).
- **GraphQL's `STARGAZERS` order** on every repositories connection (believed, from the schema; the ID tie-break and the integer in the cursor from the cursors observed). `projection.Spec.NumberKey` is new: a count as a cursor's key, written as GitHub writes it.
- **The body media types**: all four on `pulls/get` (captured: `media-types` 47 to 51, which the replay now compares) and the `pulls` list, `raw` and `full` on an issue's nine reads (believed). `body_html` and `body_text` of a pull request are in the overlay, as the description's schema lacks them. An issue comment's were served already.
- Tests: `TestConsumerReadsRenderedBodies`, `TestConsumerRefetchesByNodeID` and `TestConsumerRanksRepositoriesByStars` (the contracts), `TestPullPartNodes`, `TestReactionNodes`, `TestPartNodesFollowTheTokensPermissions`, `TestRepositoriesByStars`, `TestBodyMediaTypes`.

**Already done, the note was stale**: `pageInfo`'s cursor error in the pull request domain, and the 406 for a pull request's diff past 300 files.

**Refused, and why**

- REST's forks `sort=stargazers` (the description doesn't say which way) and `sort=watchers` (nor what it counts), so the two APIs differ here.
- An issue's `text` and `html` (a pull request keeps `body`, a comment drops it: both captured), `full` with a pinned comment, reviews' and review comments' own `commitcomment` types (their response header isn't known), the writes, and any body that needs Markdown rendering.
- The patch of a merge commit and of a binary file: the description says nothing of either's text.
- Every fork item: `forks(affiliations, ownerAffiliations)`, whose schema text GitHub was observed not to follow on an organisation's list; `network_count`, which has a type and no meaning; and the rest, writes or visibility rules no document settles.

**Agreement suite: its selection changed.** The entity `organization repositories` (shard `org`) has two more variants, `stars desc` and `stars asc`, comparing GraphQL's order with REST's rows sorted by the counts REST shows. `TestPartNodeIDsResolveToTheSameEntity` is new in the suite's own package. Nothing else it selects, samples or skips changed, and the mutation gate has no mutant for these yet.

**Baseline**: `media-types` 47 to 51 left `internal/fidelity/testdata/unsupported.txt`, each compared now with nothing unexplained. No recording or declaration changed.

**Capture**: left in the four notes, and [order-by-stars](../backlog/order-by-stars.md) says which two forks settle it. New in the GraphQL note: `node(id:)` of a blob, a tree and a tag.
