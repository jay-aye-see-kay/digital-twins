# 215: Publishing to npm's registry

Depends on: 214.

In parallel with: 216.

## Goal

Publishing to npm's registry, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

`PUT`, dist-tags to write, the refusals of names, sizes and existing versions.

## Out of scope

What the design gives to another card.

## Done when

- [ ] What `libnpmpublish` sends, kept as a fixture, publishes and installs back the same; a refused publish appends nothing.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
