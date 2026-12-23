# 211: Registry faults

Depends on: 209.

In parallel with: 212.

## Goal

Registry faults, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

`registry` in a rule; `too_many_requests`, `bad_gateway`, `service_unavailable`, `cut_off`.

## Out of scope

What the design gives to another card.

## Done when

- [ ] Go-containerregistry's own retry gets an image through a scripted 503, and a layer cut off halfway fails its digest; an existing rule never counts a registry's request; [faults](../../docs/faults.md) has the effects.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
