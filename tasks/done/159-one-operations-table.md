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

- [x] The five lists are gone, and a test compares nothing with a second copy of the table.
- [x] Generated REST code is byte for byte what it was.
- [x] `mise run verify` passes, and `mise run fidelity`'s report is unchanged.

## Outcome

**The table** is `internal/github/optable`: `organisation.txt`, `issues.txt`, `git.txt`, `pulls.txt` and `checks.txt` (a file per milestone's domain), 287 REST rows and 94 mutation rows. `optable.go` says what each column means:

    REST read:  operationId | scopes | scopes on a 404 | App permissions
    REST write: operationId | scopes | scopes on a 404 | App permissions | App | events
    Mutation:   Mutation.name | events

- No cell is empty: a header with no value is `""`, no header `(none)`, an operation needing no permission `permissionless`, one that takes only the App's JWT `jwt`. The operations that had no line in a list (the JWT ones, `GET /zen` and `GET /octocat`) now say so in their rows.
- Each group of rows has one comment: what they are, then the evidence for each column (`Scopes:`, `Permissions:`, `App:`, `Events:`), in the old lists' words.
- The package depends only on `eventlog`, so the generator, `rest`, `fidelity` and the tests can all read it. `Load` refuses a malformed or duplicate row; `CheckOperations` an unknown operation, a write without an App policy and events, and a read with them (the generator and `rest` run it); `CheckEvents` an unknown event type (`rest` runs it). Each error names the file, line and row. A mutation row is checked against `graphql/fields.txt` by `CheckWriteEffects`, as before.

**Equivalence.** Every parsed value was dumped from the old lists and from the new table (operations, scopes and their 404s, permission headers and sets, App policies, event types in order): the two dumps are identical. A script then looked for every run of four words of the old comments in the new files: only titles, the old files' format notes and "add a line here" are gone. The generated code has no diff.

**Decisions**

- `RefusingWrites` stays in `internal/fidelity/writes.go`: it lists mutations that append nothing, with reasons, so they have no row.
- How a mutation treats an App stays in graphql's `mutationWrites`.
- `routes_gen.go` still has a comment naming `operations.txt`, because this card keeps generated code byte for byte. The next card that changes that file's content can reword it (`gen/main.go`, `routeTable`).

**For other cards:** 084 and 103 name `operations.txt` as where an implemented operation is listed; it is now the operations table.

A new REST write's registration is now one row, plus the fields its answer returns in `rest/fields.txt` if they are new; it was a line in each of five files. Its handler, tests and docs are as before. What the agreement suite selects, samples and skips is unchanged.
