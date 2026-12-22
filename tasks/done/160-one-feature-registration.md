# 160: Register a feature's projection in one place

Depends on: 159

## Goal

A feature's event handlers, tables and `updatedAt` rules are declared together, beside its apply code, and added to its module with one line.

## Context

In `prproj` a feature is wired up in `module.go` (handlers), `schema.go` (tables) and `bump.go` (rules), with a separate function for each. `orgproj` does the same. The event types that no organisation-domain timestamp or representation follows are listed again in the REST package's `constants.go`, and `prdomain`'s and `orgdomain`'s `Payloads()` list each type once more.

It replaces the projection part of the backlog idea `generated-registries`, without a generator.

## In scope

- A small descriptor (name, handlers, tables, bump rules) in each of `prproj` and `orgproj`, one value per feature in that feature's own file, and one explicit ordered list of them per module. No `init()` registration: the order must be readable and deterministic.
- Table order follows foreign keys, as now. Systems stay one explicit ordered list, because their order is a rule across features.
- A type handled twice, or a type with no handler or bump rule, fails when the module is built or in a test, naming it.
- The other per-event lists, where one can be derived from what the domain already declares. Where one is an independent check written on purpose (the bump rules' second copy, `bump_test.go`), it stays.

## Out of scope

Merging event, projection and API layers, or a package per feature.

## Done when

- [x] Adding an event type to an existing feature touches its own files and no central list, and a new feature adds one line per module.
- [x] The projection's schema and the order of its systems are what they were, shown by a comparison with the code before the card.
- [x] `mise run verify` passes, and `mise run fidelity`'s report is unchanged.

## Outcome

**The descriptor** is `projection.Feature[R]` ([feature.go](../../internal/projection/feature.go)): `Name`, `Handlers`, `Tables` and `Bumps`, where `R` is the module's own rule type, as the two modules' rules find their rows differently. Each module aliases it as `feature`. One value per feature, `xFeature()`, sits beside its apply code (25 in `prproj`, 16 in `orgproj`; the ones whose rows a system writes have only tables), and `features()` in each `module.go` is the one ordered list. `projection.Wire` puts them together.

- **It fails loudly.** `Wire` refuses, naming the feature and the type, a type handled twice, a type handled without a bump rule, a rule for a type its feature doesn't handle, and a feature listed twice; `New` panics on it. A type no feature handles fails `TestEveryPullRequestEventTypeIsHandled` or `TestEveryOrgEventTypeIsHandled`, which now name it. Wire caught two handlers this refactor had dropped, before any comparison ran.
- **The rules and tables moved** out of `bump.go` and `schema.go` to their features, word for word. `bump.go` keeps the system, the statements and what rules are written with; `schema.go` the conventions. `attachmentTables` and `orgproj`'s `repoTables`, which mixed features, are split.
- **Systems** are the same explicit list.

**Equivalence**, from dumps of both modules before and after: the handled types and each one's apply function, every bump rule's type, `Bumps`, `Delayed`, `Status` and `Source`, the systems' names in order and the empty projection's `Dump` are identical. Grouping by feature changes the order of the DDL (a feature's tables are now together: `gone_milestones` is beside `milestones`, `issues` comes after what alters `pulls`, `orgproj`'s `repos` after the user tables), but the statements are the same set, and the SQLite schema they make is identical table by table: the same SQL (so the columns `ALTER TABLE` adds are in the same order) and each table's indexes in the same order. The rules' row functions were compared as source: no line of one is lost or changed.

**The other per-event lists**

- `prdomain`'s and `orgdomain`'s `Payloads()` can't be derived: they are the declaration the others are checked against, and the handlers are downstream of them. Each is now put together from a list per file, beside the event types' constants, so a new type doesn't touch `state.go`. The set is the same; the order changed, which nothing reads.
- Kept, on purpose: `rest/constants.go`'s lists of event types reviewed as not changing a constant (adding a type there is the review; derived, it would check nothing), `TestUpdatedAtFollowsTheDoc`'s second copy of the rules, written from the doc, agreement's `bump_test.go`, and the story tests that want an event of every type.

So a new event type in an existing feature touches, in the projection, its feature's own files, and in the domain its events file. What it still touches elsewhere is the review list in `constants.go` and the independent tests above. A new feature adds a line to `features()`, and a line to `Payloads()` if it has an events file of its own.

**Mutants.** All 33 still apply (each one's old text occurs once in its file); none is in a file this card changed. What the agreement suite selects, samples and skips is unchanged.
