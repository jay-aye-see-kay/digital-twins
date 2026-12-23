# 200: The blob store

Depends on: none.

In parallel with: 199.

## Goal

The blob store, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

`internal/blob`: write a stream under its digest, open, stat, inline up to 64 KiB, `uploads/` per process. `opencontainers/go-digest` joins `go.mod`. `-blob-dir`. `GET /_twin/blobs`, and `GET` and `PUT /_twin/blobs/{digest}`, streamed without the lock. The type an event names a blob with (`digest`, `size`, `data`), and how a domain asks whether the store has one: `domains.All` keeps its signature and knows inline blobs only, and the twin builds its domains with the store.

## Out of scope

What the design gives to another card.

## Done when

- [ ] A 1 GB blob goes in and out with memory in use bounded by a test; a wrong digest, a wrong size and a cut stream leave nothing under a digest; [server](../../docs/server.md) has the flag and the endpoints. The rules for a load are tested in 2, which has the first event.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
