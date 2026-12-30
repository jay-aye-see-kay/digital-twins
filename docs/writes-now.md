# Decision: the twin takes writes

> The twin takes writes now, one milestone at a time, reads and writes together. A write is a command handler that is the same event a story would tell. Decided 2026-12-03.

## What changed

AGENTS.md said "v1 is read-only" and planned writes for later. On 2026-12-03 Jack decided to start on them, because read-only now slows fidelity work down. The architecture already had the shape: a write endpoint validates against the projection, appends an event stamped with the clock's now, and applies it.

## Why

Counted on 2026-12-03 from `recordings/` and `internal/fidelity/lab`:

- **The replay skips every recorded write**: 380 of 1,920 steps across the 20 recordings, so write responses are never scored ([fidelity replay](fidelity.md)).
- **Each writing capture needs a hand-written lab chapter** that tells its writes again as story events (about 1,275 lines in `internal/fidelity/lab`). A write the twin has no event for is declared, not modelled.
- **With writes, the replay can send the recorded request at the recorded time**, and the [scenario recording tool](../tasks/backlog/scenario-recording-tool.md) can run one script against both GitHub and the twin.

## Order and scope

[Milestones](../tasks/milestones.md) in order, one domain at a time to 100% for reads and writes: organisations and users, issues, the git database, pull requests. What each covers is in [milestones scope](milestones-scope.md), generated from GitHub's specs. Card 053 makes the replay send writes; milestone cards then switch operations over one at a time, removing the lab story's act for each.

Out for now: **webhooks** (writes to the outside world, built on the event stream) and **Actions**, with the other categories listed as later in the scope.

## How a write works

[Event log](event-log.md#writes) and [server](server.md#writes) say what a handler must do. In short: check the caller's permission as GitHub does, validate and answer 422 in GitHub's shape, append one event through the one append function, and answer from the projection. A story's event and an API-made one are the same event, so the lab story, the `/__control` control plane and a write endpoint can be swapped without changing state.
