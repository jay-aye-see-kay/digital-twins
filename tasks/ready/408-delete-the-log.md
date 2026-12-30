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
- `TestStoryCoversEveryEventType` wants a story with the twin's own writes: a merge group merged, refused and timed out, `workflow_runs_due` and `workflow_runs_dismissed`.
- GraphQL's `timedOut` once hit a nil response in `cmd/github-twin` on a busy machine (409, seen once in three runs): read the code, and mend it or say why it can't be.
- `ReactionAdded`'s check can ask an App's grant, as a comment's does, now that no saved world tells one without ([400](../done/400-issues-and-comments.md)): then the APIs needn't.
- Beside [402](../done/402-checks-and-deployments.md): the old domains are gone, and no write is unchecked. `olddomain.go` has `Unscheduled` left.

## Out of scope

- What is slow, and how long the tests take: [416](416-speed.md).
- The control plane.

## Done when

- [ ] `mise run verify` passes, and `mise run fidelity` has no divergence that main didn't.
