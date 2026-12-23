# 217: A real `npm`

Depends on: 215, 216.

## Goal

A real `npm`, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

`nodejs` joins the flake. `npm publish`, `install`, `dist-tag`, `view`, with the version pinned as [gh's](../../docs/tools-and-shipping.md) is; `cut_off` against its retry.

## Out of scope

What the design gives to another card.

## Done when

- [ ] It runs in `mise run check`, with outbound access closed.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
