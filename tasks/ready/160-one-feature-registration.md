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

- [ ] Adding an event type to an existing feature touches its own files and no central list, and a new feature adds one line per module.
- [ ] The projection's schema and the order of its systems are what they were, shown by a comparison with the code before the card.
- [ ] `mise run verify` passes, and `mise run fidelity`'s report is unchanged.
