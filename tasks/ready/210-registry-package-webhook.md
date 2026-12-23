# 210: The `registry_package` webhook

Depends on: 206.

In parallel with: 209.

## Goal

The `registry_package` webhook, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

The family for `published`, its permission, and `withheld` for K6 and K17. `package` stays with the other hooks.

## Out of scope

What the design gives to another card.

## Done when

- [ ] An App with `packages: read` is told of a push to a package of a repository it reaches, and one without isn't; [webhooks](../../docs/webhooks.md) has the row.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
