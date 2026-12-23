# 203: Package access

Depends on: 201.

In parallel with: 204.

## Goal

Package access, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

Roles from every row of the design's table; grants, inheritance, visibility and `org_package_settings_changed`; what a credential narrows, an installation's reach included, as one function that all origins and REST call. Each list and lookup binds the credential's `AccessKey`.

## Out of scope

What the design gives to another card.

## Done when

- [ ] A table test has every base-world viewer against a private, internal, public, inherited and granted package, for read, write and admin.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
