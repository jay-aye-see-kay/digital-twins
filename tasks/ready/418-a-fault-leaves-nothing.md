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

- The shapes of `/__control` ([419](419-control-shapes.md)).

## Done when

- [ ] A test of each twin has a write fault in a request's second write, and finds nothing changed.
