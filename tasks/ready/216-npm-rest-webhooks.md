# 216: npm over REST and webhooks

Depends on: 210, 212.

In parallel with: 215.

## Goal

npm over REST and webhooks, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

npm's half of the REST objects, its deletes and restores, and `registry_package` with `npm_metadata`.

## Out of scope

What the design gives to another card.

## Done when

- [ ] 206's, 208's and 210's tests have npm rows.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
