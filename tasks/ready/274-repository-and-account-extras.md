# 274: Repository and account extras the pinned specs settle

## Goal

Serve what the pinned specs and docs settle without a capture from the backlog notes `repository-rename.md`, `merge-upstream.md`, `account-time-zones.md`, `stars-when-access-goes.md`, `web-flow-account.md` and `user-contributions.md`.

## Context

Each note lists writes, inputs or effects refused by name today. Some need evidence the twin doesn't have: those stay refused. Cards 270, 272 and 273 did the same for other notes.

## In scope

- For each item in those six notes: serve it over both APIs where both have it, with its webhook and events-feed effects where the catalogue has them, if the pinned description or schema and GitHub's docs settle its behaviour (believed, with its source); otherwise leave it refused and say why in the note.
- The agreement suite's coverage for what is newly served, as earlier cards did.
- Cut each note to what is left, or delete it when nothing is.

## Done when

- [ ] Each item is served or still refused by name with its reason in the note; a workflow test as a consumer and a [contract](../../docs/contracts.md) row for what is served.
- [ ] The home docs say what is built, how sure we are, and the open questions.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
