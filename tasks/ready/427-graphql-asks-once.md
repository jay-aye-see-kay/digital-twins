# 427: GraphQL asks each thing once

Depends on: 426, 428

Branch: `follow-ups`.

## Goal

The field gate asks what 75 resolvers asked, and a count reads no page.

## Context

Ten reviews looked for what one state ([394](../done/394-engine-and-npm.md) to [422](../done/422-read-traces.md)) makes possible now, by area and by profile. Jack, 2026-12-31: all that is good goes to main.

## In scope

- The write gate in the field gate. An App without the permission may so hear FORBIDDEN before NOT_IMPLEMENTED: Jack, 2026-12-31, says yes.
- No page where only `totalCount` is selected.
- A selection's fields one after the other, with no goroutines, by the `gen` step after gqlgen, if that is sound.
- GitHub's schema parsed when first asked for.
- One mapping of refusals, shared with REST as far as that is less. One helper for what a node ID names.

Each only if it proves right and simpler or faster; what doesn't is dropped, with the reason in the Outcome.

## Out of scope

- What an API answers, but as said above, IDs and determinism.

## Done when

- [ ] What was done, its lines and its times before and after are in the Outcome, and so is what was dropped and why.
- [ ] `mise run verify` passes on `follow-ups`.
