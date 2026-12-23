# 218: Probe the public registries

Depends on: none. Needs no account and no credential.

## Goal

Probe the public registries, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

A capture script of anonymous `GET` and `HEAD` requests, a couple of dozen, to one public image and one public npm package: K7, K9, K10, K11, K13 and K16. It never asks for a push scope and never sends another method. Kept as raw captures, with ticket and token values redacted; no replay yet, as the lab world has no such package. Someone says yes before it is run.

## Out of scope

What the design gives to another card.

## Done when

- [ ] The design's rules it settles say captured, with the step.
