# 429: What the engine no longer needs

Depends on: 423, 424, 426, 428

Branch: `follow-ups`.

## Goal

One type is the state as asked, and nothing is there for nobody.

## Context

Ten reviews looked for what one state ([394](../done/394-engine-and-npm.md) to [422](../done/422-read-traces.md)) makes possible now, by area and by profile. Jack, 2026-12-31: all that is good goes to main.

## In scope

- `State.Read` gives a `DB`; the five interfaces and `keptOf` go.
- Then readers with no errors that can only be faults, package by package.
- `Paginate` counts only where the page doesn't say.
- The build is known by Go's build ID, by a hash where there is none.
- Dead code: column types, `twin`'s delivery wrappers. Comments that are no longer so.
- A token's narrowing seen by a write's check, if it is simpler and no less safe.

Each only if it proves right and simpler or faster; what doesn't is dropped, with the reason in the Outcome.

## Out of scope

- What an API answers, IDs and determinism.

## Done when

- [ ] What was done, its lines and its times before and after are in the Outcome, and so is what was dropped and why.
- [ ] `mise run verify` passes on `follow-ups`.
