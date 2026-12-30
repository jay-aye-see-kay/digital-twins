# Decision: the twin takes writes

> The twin takes writes, one milestone at a time, reads and writes together. A write over the API is the same write that a story would tell. Decided 2026-12-03.

## What changed

AGENTS.md said "v1 is read-only" and planned writes for later. On 2026-12-03 Jack decided to start on them, because read-only slowed fidelity work down:

- **The replay skipped every recorded write**: 380 of 1,920 steps across the 20 recordings, so write responses were never scored.
- **Each writing capture needed a hand-written lab chapter** that told its writes again (about 1,275 lines in `internal/fidelity/lab`).
- **With writes, the replay can send the recorded request at the recorded time**, and the [scenario recording tool](../tasks/backlog/scenario-recording-tool.md) can run one script against both GitHub and the twin.

## Order and scope

[Milestones](../tasks/milestones.md) in order, one domain at a time to 100% for reads and writes; what each covers is in [milestones scope](milestones-scope.md), generated from GitHub's specs. Webhooks and Actions, left out then, came as milestones 7 and 9.

What a handler does is in [writes](writes.md#writes).
