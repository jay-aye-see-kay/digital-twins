# 394: The one-state engine, with npm's twin on it

Depends on: none

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

`internal/engine` keeps one state in SQLite, and `npm-twin` runs on it.

## Context

[The decision](../../docs/one-state.md), its [engine](../../docs/one-state.md#the-engine) above all. The prototype has most of this: `git diff main...spike/one-state-npm`. It has no follow-ups, deadlines or webhooks, and it kept scheduling, which goes. GitHub's and Buildkite's twins stop building here; 395 and 397 bring them back.

## In scope

- `Do`, the one way in: a write (actor, time, typed content), or several, in one transaction. Check, change, systems, follow-ups; all or nothing. A panic rolls back and fails the request.
- Follow-ups and deadlines, asked of the state, and a refused one: [as decided](../../docs/one-state.md#the-engine).
- What is owed others is worked out in the transaction, seeing the state before and after the change, as webhooks need. The outbox itself may stay in memory until 407.
- Time: [forward only](../../docs/one-state.md#time). A write with a time of its own moves a simulated clock there first; an earlier one is refused. No schedule.
- The state as bytes and back, in process: the test images use it, and 410 serves it.
- The toy twin of `internal/engine/control` on the new engine, with a follow-up, a deadline and a webhook.
- npm's twin from the prototype, reviewed, its checks and changes in one place.
- `POST /_twin/events` still takes lines, for our tests, until 413. `internal/eventlog` keeps only what the other twins need to be ported.

## Out of scope

- HTTP changes to the control plane (409 on).

## Done when

- [ ] The toy's tests and npm's are green, but those of the log, which are deleted.
- [ ] A batch that fails half way leaves no trace, and nor does a panic.
