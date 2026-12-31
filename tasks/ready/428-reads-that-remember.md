# 428: One request reads a thing once

Depends on: none

Branch: `follow-ups`.

## Goal

What a request has read is kept in one place, and an organisation's readers are short.

## Context

Ten reviews looked for what one state ([394](../done/394-engine-and-npm.md) to [422](../done/422-read-traces.md)) makes possible now, by area and by profile. Jack, 2026-12-31: all that is good goes to main.

## In scope

- One `env` for a request, viewer and state, which takes in what `Memo` keeps, pull requests too. A caller can't change what is kept.
- `permissions` runs after what can change one, checked against the whole computation. Job tokens' rows are written alone.
- `orgdb`'s readers with one `paginate` and no `Read` before each. Rows scanned into the struct.
- The small duplicates.

Each only if it proves right and simpler or faster; what doesn't is dropped, with the reason in the Outcome.

## Out of scope

- What an API answers, IDs and determinism.

## Done when

- [ ] What was done, its lines and its times before and after are in the Outcome, and so is what was dropped and why.
- [ ] `mise run verify` passes on `follow-ups`.
