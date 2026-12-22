# 159: One table row per operation

Depends on: none

## Goal

Implementing an operation means adding one row, in one file, instead of a line in each of five lists.

## Context

An audit on 2026-12-22 found that the median feature commit touches 19 source files, most of the small edits being registration. Five lists are keyed by the same operation ID:

- `internal/github/rest/operations.txt` (which operations get a typed server; an input of `gen:rest`);
- `internal/github/rest/accepted_scopes.txt` (`X-Accepted-OAuth-Scopes`, and its value on a 404);
- `internal/github/rest/accepted_permissions.txt` (what an installation token needs);
- `botWritesTxt` in `internal/github/rest/apps_auth.go` (how a write treats an App);
- `fidelity.WriteEffects` in `internal/fidelity/writes.go` (the event types a write appends, GraphQL mutations included).

It replaces the backlog idea `write-effects-file`.

## In scope

- One package that embeds and parses the table, split into a file per domain, one line per operation (the files merge as a union of lines). GraphQL mutations are rows too, for their event types; `graphql/fields.txt` still decides which fields are served.
- Every reader of the five lists uses it: the REST generator, the handler's headers and permission checks, the App write gate, the replay and lab, the agreement suite's coverage, scope counts. The five lists go.
- The comments that say what is captured, what is believed and why move with their rows. None is dropped.
- The loader refuses a duplicate row, an unknown operation or event type, a write without event types or an App policy, and a read with either, naming the row.
- `.gitattributes`, `mise.toml`'s `sources`, AGENTS.md and the docs that name the old files.

## Out of scope

`rest/fields.txt`, `graphql/fields.txt` and `gqlgen.yml`: they say what the twin claims to serve. Deriving scope checks from the table (backlog `scopes-from-accepted`).

## Done when

- [ ] The five lists are gone, and a test compares nothing with a second copy of the table.
- [ ] Generated REST code is byte for byte what it was.
- [ ] `mise run verify` passes, and `mise run fidelity`'s report is unchanged.
