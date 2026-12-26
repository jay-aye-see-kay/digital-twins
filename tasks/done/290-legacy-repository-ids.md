# 290: A repository's legacy node ID is taken

Depends on: none

## Goal

A consumer that stored a repository's old node ID can still use it over GraphQL, and is told of the new one, as on GitHub.

## Context

[The note](../backlog/graphql-legacy-node-ids.md) has what was observed on 2026-11-29: GitHub resolves the base64 of `010:Repository<id>` to the repository, gives its new ID in `id`, and adds a `DEPRECATION` warning to the response's `extensions.warnings`. The twin says it isn't found. An account's legacy ID is taken already (card 086). Observed by hand, with no capture kept, so **observed** is the most any of it can say. Needs no account.

## In scope

- `node(id:)`, `nodes(ids:)` and every argument that takes a node ID take a repository's legacy ID, through the one parser. A mutation that does so is believed.
- One warning for each legacy repository ID in the request, with the words and members observed. Their order, and one warning for an ID given twice, are believed.
- The warning is there only for an ID that resolves for the viewer: a private repository's legacy ID answers and warns as one that doesn't exist, and tells nothing of it or of its new ID.
- A malformed one, or one of another type, answers as it does today.
- What the replay and the normaliser do with `extensions.warnings`, if anything is needed.

## Out of scope

- A warning for an account's legacy ID, which nothing shows: say so in the docs. Legacy IDs of other types, GraphQL's `X-Github-Next-Global-ID`, and a commit's cutoff date stay in the note.

## Done when

- [x] Tests for `node`, `nodes` with a mix of forms, a mutation, a request with none (no `extensions` appears), and a hidden repository against a missing one, alike to the byte but for the ID asked for.
- [x] The domain doc says the rule and its evidence, and the note keeps only what is left.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording moved. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

A repository's legacy ID is read by `ids.ParseNode`, so every argument that names a repository takes it: `node`, `nodes`, `IssueType.issues(repositoryId:)` and the mutations. They all look the repository up through one function, `repoByNode` (`internal/github/graphql/legacy_warnings.go`), which notes a warning once the viewer is known to see the repository. The transport adds the notes to the response. The rule and its evidence are in [the domain doc](../../docs/domain.md#identifiers); [the note](../backlog/graphql-legacy-node-ids.md) keeps what is left.

Decided here, all believed:

- **Order**: as the document's fields name them, then as a field lists them. gqlgen resolves fields in no fixed order, so the order they resolve in can't be used.
- **An ID that resolves is warned of even if its field then fails**, for a permission or a field that isn't implemented.
- **No warning beside `ARGUMENT_LIMIT` or on `rateLimit(dryRun: true)`**: the twin resolves the other fields of such a request, but answers as if it hadn't.
- **Only GitHub's own spelling is taken.** Go's base64 reads others (a line break inside, say), and those are still IDs that don't decode.
- **Where another kind of node is wanted**, a repository's legacy ID now answers as its new one does: a full stop in `NOT_FOUND`, or `NOT_IMPLEMENTED` from a review mutation. It resolves nothing, so there is no warning, hidden or not.

The replay and the normaliser needed nothing: no recording sends a repository's legacy ID or has a warning. A capture of one will need the normaliser to read the IDs in it, which the note says.

Two of `internal/ids`'s tests listed `010:Repository1` among the IDs refused. It is now among those taken, and other types and misspellings are in its place.

The agreement suite selects, samples and skips as before.

New in the backlog: a race in TestWebhookTimesOut ([card 292](292-webhook-timeout-race.md) since), which failed one run of `verify` on a loaded machine.
