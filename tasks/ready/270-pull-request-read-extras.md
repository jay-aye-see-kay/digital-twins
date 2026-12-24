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

- [ ] What "In scope" says is served or refused by name, with a workflow test as a consumer and a [contract](../../docs/contracts.md) row.
- [ ] The home doc says what is built, how sure we are, and the open questions.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
