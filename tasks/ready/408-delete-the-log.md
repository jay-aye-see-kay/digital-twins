# 408: Nothing of the log is left

Depends on: 397 to 407

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

The event log, its domains and all that served replay are gone, and every suite is green.

## Context

Until here red was allowed. This card ends that.

## In scope

- What is left of `internal/eventlog`, the old domains and `internal/domains`; the image and rebuild code that only replay needed; words such as 'projection' and 'event' where they name what isn't there any more, if cheap.
- Every red test: mended, or listed for Jack with why.
- The mutation gate, read traces and agreement suite work again. The main session runs `mise run mutants` once; a mutant whose code is gone goes.
- What is [slow for now](#slow-for-now), mended with a profile in hand.

## Out of scope

- The control plane.

## Done when

- [ ] `mise run verify` passes, and `mise run fidelity` has no divergence that main didn't.
- [ ] How long `check` and `verify` take from cold, against main, is in the Outcome, and what was slow is mended.

## Slow for now

What the cards before this one left slower than main, and their ideas.

- Loading Buildkite's twin (397): about 1.5 times main, and 3 times with runner rules, before any tuning.
