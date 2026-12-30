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

- **Buildkite's twin** ([397](../done/397-buildkite-on-the-engine.md#outcome), with all numbers): 1,000 builds of 10 jobs take 1.6 times main's time, and 3 to 3.5 times with a runner rule. A third of that is the deadlines, asked two or three times a write and making the whole write each time. Idea: tell a `Deadline` until when to look, and have it offer a function that makes the draft.
- **A build of 4,000 jobs** is quadratic, on main too, as each write reads the whole build. Idea: keep its parsed steps (`KeptBy`), which only an upload changes.
- **All that affects an answer as rows** ([407](407-all-state-as-rows.md#outcome)). None of it grows with the world.
  - **A request** costs 0.1 to 0.2 ms more: its transaction, and the rows of its count and its budget. `GET /zen` takes 0.13 ms for 0.04, a repository 0.7 for 0.5, a comment 3.6 for 2.9. Idea: write the count with the budget, once a request.
  - **A seed with many past deliveries**: Buildkite's 1,000 builds with a webhook that hears of 34,000 calls take 20 s for 9.4, as each body is made as its write happens and was made when somebody asked. GitHub's comments with a webhook take 4.6 ms each for 3.4. Idea: make no body for what a seed says before the clock's start, but say so in the list; that changes what `/_twin/webhooks` shows of the past, so Jack decides.
  - **The list of webhooks without bodies** reads the bodies too: 0.3 s for 0.05, of 34,000. All of it with bodies is ten times faster than it was. Idea: select them only if they are asked for.
  - **A page of the events feed** takes 7.5 ms for 2.5. Idea: a column for each API version's body, where one JSON document has both, and one query for a page, where each item is one.
