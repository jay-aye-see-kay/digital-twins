# 202: Registry origins

Depends on: 200.

In parallel with: 201.

## Goal

Registry origins, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

`-container-addr`, `-npm-addr`, the URLs and the TLS pair; listeners that start and stop with the server; the two-step request (decide under the lock, stream without it); each registry's error shape and its 501; its constant headers. Every path is a 501 but npm's `/-/ping`. No projection.

## Out of scope

What the design gives to another card.

## Done when

- [ ] A slow client that is halfway through a long answer doesn't hold up an API request; both origins stop cleanly with a transfer in progress; [server](../../docs/server.md) has the flags, and its concurrency section the new rule.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
