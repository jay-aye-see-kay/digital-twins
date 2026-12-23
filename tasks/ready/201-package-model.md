# 201: The package model

Depends on: 200.

In parallel with: 202.

## Goal

The package model, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

`pkgdomain` and `pkgproj`: `container_manifest_pushed`; packages, versions, tags, what a manifest names; labels and annotations, and the link they make; `package_linked`, `package_unlinked`. `image-spec`'s types. Reads through a `pkgproj.Reader`. Visibility is a column, always private so far, and only the owner reads.

## Out of scope

What the design gives to another card.

## Done when

- [ ] A seed of a tagged image, an index and a moved tag projects, rebuilds the same and saves to the same bytes; a load that lacks blobs names every one.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
