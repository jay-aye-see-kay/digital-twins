# 212: The npm package model

Depends on: 208 (both add events to `pkgdomain`), 204.

In parallel with: 211.

## Goal

The npm package model, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

`npm_version_published`, `npm_tag_set`, `npm_tag_removed`; the `repository` link; the builder's `NPM(…).Publish` and an npm package or two in the story; the reader that takes a publish's JSON as a stream and sends the tarball to the store as it is decoded.

## Out of scope

What the design gives to another card.

## Done when

- [ ] A 200 MB publish body is read with memory bounded, whatever order its members come in; the story's tarballs are ones `npm` and `tar` unpack.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
