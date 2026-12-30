# 415: One state, reviewed and made nice

Depends on: 414

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

The code is in a really good state, and `one-state` merges to main.

## Context

Jack, 2026-12-30: once all cards are done, one agent on Fable (`claude-fable-5-2`) reviews, and another looks for opportunities. Add cards as needed for what they find.

## In scope

- **A review**, by an agent that wrote none of it: is it right, is it simple, does `docs/one-state.md` hold, what is left of two copies or of the log. It reports, and changes nothing.
- **Opportunities**, by another, at the same time: what the one state makes possible to delete, merge, rename or speed up. Each with what it gains and costs.
- The orchestrator picks: a card for each that makes the code simpler or mends a mistake, done before the merge. The rest is dropped, or a backlog note if somebody would miss it.
- Then the merge to main.

## Out of scope

- New features, and anything that changes an API's answer without Jack.

## Done when

- [ ] Every finding is mended, carded or dropped with a reason.
- [ ] `mise run verify` and `mise run fidelity` pass, `one-state` is merged, and the milestone is marked done.
