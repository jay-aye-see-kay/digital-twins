# 219: Capture private packages

Needs test org: Jack's tokens with `read:packages`, `write:packages` and `delete:packages`, an App with `packages: write`, and an admin that isn't flagged.

Depends on: 213 for the container half, 217 for npm's, so that a dry run against the twin comes first.

## Goal

Capture private packages, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

Every question 218 can't settle, in a run that makes, reads, deletes and restores small packages in the lab, as each persona, and removes them. K12 (a layer over 10 GB) isn't worth asking.

## Out of scope

What the design gives to another card.

## Done when

- [ ] Every open question of the design that 218 could not settle says captured, with the scenario and step, or says why it still can't be asked.
- [ ] The lab holds no package the run made.
