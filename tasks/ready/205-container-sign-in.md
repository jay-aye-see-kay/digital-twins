# 205: Signing in to the container registry

Depends on: 202, 203.

In parallel with: 206.

## Goal

Signing in to the container registry, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

The challenge, `/token` and the bearer, as the design's table; the credential and access checked again on each request; `docker login`'s sequence. go-containerregistry joins `go.mod` for tests, with the `depguard` rule.

## Out of scope

What the design gives to another card.

## Done when

- [ ] Each viewer kind has its answer for a private, a public and a missing package, and those for private and missing are the same bytes; a revoked token, an expired installation token and a package made private each stop a client that is signed in.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
