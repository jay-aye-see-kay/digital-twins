# 426: REST says less for each operation, and faster

Depends on: none

Branch: `follow-ups`.

## Goal

A handler has only what is its own, and a body is encoded once.

## Context

Ten reviews looked for what one state ([394](../done/394-engine-and-npm.md) to [422](../done/422-read-traces.md)) makes possible now, by area and by profile. Jack, 2026-12-31: all that is good goes to main.

## In scope

- The write gate in one middleware.
- The generated types of answers refuse a key that they don't have, those of requests don't, and the round trip goes.
- A repository's body once for each answer. Helpers for the commonest ends of a handler, `commandWrite` as `commandAll` of one, a raw body read once.
- An item of the events feed has one body.

Each only if it proves right and simpler or faster; what doesn't is dropped, with the reason in the Outcome.

## Out of scope

- What an API answers, IDs and determinism.

## Done when

- [ ] What was done, its lines and its times before and after are in the Outcome, and so is what was dropped and why.
- [ ] `mise run verify` passes on `follow-ups`.
