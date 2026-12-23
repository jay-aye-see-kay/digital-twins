# 213: A real `docker`

Depends on: 208, 209, 211.

In parallel with: 214.

## Goal

A real `docker`, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

A test that runs `docker` against the twin (login, push, pull, an index), skipped without a daemon; the certificate path, with `curl` as its client; a section on how to run it, for a daemon on the machine, Docker Desktop, a container beside the twin, and `ghcr.io` names; the Docker image's documentation of the ports.

## Out of scope

What the design gives to another card.

## Done when

- [ ] Each way in the design's table has been tried, or says it wasn't.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
