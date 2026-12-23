# 209: Pushing an image

Depends on: 207.

In parallel with: 210.

## Goal

Pushing an image, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

Upload sessions in both forms, cancel, mounts, manifests by tag and digest, `DELETE`'s 405. A first push makes the package.

## Out of scope

What the design gives to another card.

## Done when

- [ ] Go-containerregistry pushes an image and an index in parallel uploads and pulls them back the same; the saved log and blob directory load as the same world; a refused push appends nothing; a 1 GB layer streams with memory bounded, and a 10 GB one in a test that runs on request.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
