# 204: Images in the story builder

Depends on: 201.

In parallel with: 203.

## Goal

Images in the story builder, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

`Package(…).Image`, `.Index`, `.Tag`; a story, `packages`, with an organisation's private, inherited and public images and a user's. The base world doesn't change, so no ID moves. Card 203's verbs (`Grant`, `Public`) are added by whichever of the two lands second.

## Out of scope

What the design gives to another card.

## Done when

- [ ] The story is generated, checked for staleness as the others are, and in [base world](../../docs/base-world.md).
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
