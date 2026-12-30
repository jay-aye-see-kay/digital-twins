# 052: Decide that the twin takes writes

Depends on: none

## Goal

The project's docs say the twin takes writes now, why, and how a write works, so later cards don't trip over "v1 is read-only".

## Context

AGENTS.md says "v1 is read-only", and the architecture already plans writes as command handlers (validate against the projection, append an event stamped with the clock's now, apply it). On 2026-12-03 Jack decided to start on writes, because read-only now slows fidelity work down:

- The replay skips every recorded write (371 of about 1,700 steps), so write responses are never scored.
- Every writing capture needs a hand-written lab chapter that tells its writes again as story events (about 1,200 lines in `internal/fidelity/lab`), and writes the twin has no event for are declared instead of modelled.
- With writes, the replay can send the recorded request at the recorded time, and the [scenario recording tool](../backlog/scenario-recording-tool.md) can run one script against both GitHub and the twin.

## In scope

- A short decision note in `docs/` (like [organisation-domain-first](../../docs/organisation-domain-first.md)): the decision, the evidence above, the milestone order ([milestones](../milestones.md)), and what stays out for now (webhooks, Actions).
- AGENTS.md: replace "v1 is read-only" and the "Writes, later" paragraph with how writes work now, and link the note. Keep webhooks as later.
- Split [writes-and-webhooks](../backlog/writes-and-webhooks.md) so the backlog keeps only webhooks.
- What a write handler must do, in [event-log.md](../../docs/writes.md) or [server.md](../../docs/server.md): permission checks per viewer, validation errors in GitHub's 422 shape, the event it appends, `Location` and status codes, secondary rate limits, and that seeded and API-made events are the same event.

## Out of scope

- Implementing any write (milestone cards) or the replay change (card 053).

## Done when

- [ ] AGENTS.md and the note agree, and nothing in `docs/` still says the twin is read-only.

## Outcome

Wrote [writes-now](../../docs/writes-now.md) (decision, evidence, milestone order, what stays out) and linked it, with [milestones-scope](../../docs/milestones-scope.md), from AGENTS.md, which now says writes are in scope and keeps webhooks later. Added "Writes" sections to [event-log.md](../../docs/writes.md#writes) (the handler rules: permission per viewer with 404 vs 403, 422 shape, one event through the one append function, answer from the projection, status codes and `Location`, secondary limits only from scripted faults, rejected writes append nothing) and [server.md](../../docs/server.md#writes). Fixed the "twin is read-only" claim in git.md's push row. The backlog card became `webhooks.md`.

Figures recounted: 380 of 1,920 recorded steps are writes (not 371 of about 1,700), and the lab is about 1,275 lines (not 1,200).

Later cards: 053 and 056 stay right. The handler rules say "check in the domain's `Check`", so milestone cards should put each write's validation there, and 053's lab-versus-replay switch must keep the actor and time of the recorded write. The 1,281-operation scope lists include writes under `in`, so 049 to 051 need no change.
