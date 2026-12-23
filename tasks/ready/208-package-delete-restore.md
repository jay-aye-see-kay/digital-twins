# 208: Deleting and restoring

Depends on: 206.

In parallel with: 207.

## Goal

Deleting and restoring, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

The four events, twelve operations, the 30 days, `package_downloads_recorded` and the 5,000 rule.

## Out of scope

What the design gives to another card.

## Done when

- [ ] A workflow deletes a version, sees it under `state=deleted`, restores it with its tag, and can't once the clock has moved 30 days; who may do each is tested by role and scope.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
