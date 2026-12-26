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

- [ ] Tests for `node`, `nodes` with a mix of forms, a mutation, a request with none (no `extensions` appears), and a hidden repository against a missing one, alike to the byte but for the ID asked for.
- [ ] The domain doc says the rule and its evidence, and the note keeps only what is left.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording moved. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
