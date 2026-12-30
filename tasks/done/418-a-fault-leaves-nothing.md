# 418: A fault leaves nothing

Depends on: 414's first half

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

What the engine promises of a fault holds for a request over HTTP, and for a question that fails.

## Context

From the review of 415. Its numbers are kept here.

## In scope

- **(1) A 500 that a handler answers rolls back** all that the request did, the clock and the budget too. Today `POST …/milestones {"state":"closed"}`, whose second write faults, answers a 500 and leaves the first. In every server: GitHub's REST, GraphQL, `/__control` and git, Buildkite's, npm's.
- **(2) A deadline or follow-up whose question faults** under `LeaveOut` is left out as a refused write is: logged, counted, passed over. Today it fails every request, and the `defer` in `due` leaves `Shell.quiet` wrong.
- **(11)** `Image` and `DownloadsAsked` return a variable that their own call sets: two statements each.
- **(12)** `do`'s parameter `together` is always true.
- **(17) `owed`** finds a write by its content: carry the row, if that is as simple, else a test that pins the round trip.
- **(18)** `your-own-world.md`: a download is a write, though a read moves nothing else.
- **(19)** `control.Causes` and `status` answer in the hold in which they wrote or asked.
- **(20)** The tests of these, over HTTP where they are about a request.

## Out of scope

- The shapes of `/__control` ([419](../ready/419-control-shapes.md)).

## Done when

- [x] A test of each twin has a write fault in a request's second write, and finds nothing changed.

## Outcome

**(1) A handler that writes the twin's own 500 says so with `origin.Fault(w, err)`**, which gives the words and marks the answer, in a header that the buffer takes away again. `Buffer.Failed` is then the error that the request ends with (`origin.ErrAnswered`), so its transaction is rolled back and the answer is sent as the handler wrote it. `origin.Origin` and GitHub's `exclusive` ask it. A fault rule's 5xx has no mark, and commits. The headers of such a 500 still have the budget as it was spent, which it then wasn't.

- **GraphQL** answers a 500 in REST's shape for a fault in any field. It was a 200 with an error, beside data of what is now rolled back, and a resolver's panic was "internal system error". Every field goes through `gate.guarded`: an error that is no `*gqlerror.Error` is a fault. No test expected otherwise.
- **git**: a 5xx of `git http-backend` ends the request likewise. No test makes git give one.
- A log's link that fails is an error of its `Decide`. npm's twin and the registries gave errors already.

**(2) Each follow-up and deadline has a name** ("deadline 1 of prproj"), is asked with `projection.Caught`, and is left out under its name, in the rows of what was refused. `refused_follow_ups` counts it. So `due` and `nextDue` work in a transaction, and `catchUp` asks once where it asked twice. What `KeptBy` keeps goes if it panics half way: a read that panicked left it half made.

**(19) A `control.Read` is asked holding the twin**, and `Reads` takes the shell. A change and its answer are one `Shell.Arrange`, whose `do` also makes what has fallen due, as the next request would. `status` and `waiting` are in one hold (`Shell.StatusHeld`). `Twin.Faults`, `Actions` and `InvitationLimits` are for inside `Exclusive` now. `Twin.Consistency` went, as `Settings` is the same. npm's `consistency` was read without the lock.

**(17) A run that is owed carries its row** (`WorkflowRunRequested.Owed`, not in its JSON).

**(11), (12), (18)** as asked.

**The tests**: `controltest.Writes.LeavesNothing` has a request's nth write fail, compares all of the twin's rows, and sends it again: over REST, GraphQL, `/__control` and git, and in Buildkite's and npm's twins. No request of those two APIs makes two writes, so there the second write is `/__control`'s, and the API's only one fails too.

**Later cards**: 419 finds `Reads`, `Read`, `RateLimits`, `Runners` (without its `state`) and `status` changed. `return x, f(&x)`, as in (11), is in over a hundred other places, most of them a `Scan`: Go doesn't say in which order it reads `x`.
