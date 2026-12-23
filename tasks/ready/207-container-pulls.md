# 207: Pulling an image

Depends on: 204, 205.

In parallel with: 208.

## Goal

Pulling an image, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

Manifests, blobs with the redirect and `Range`, `HEAD`, tags and their pages, referrers as ghcr answers.

## Out of scope

What the design gives to another card.

## Done when

- [ ] Go-containerregistry pulls, validates and lists the story's private image as someone who may, and is refused as someone who may not; a pull that has begun ends well though the package is deleted.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
