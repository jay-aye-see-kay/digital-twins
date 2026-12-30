# 397: Buildkite's twin on the engine

Depends on: 394

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

`buildkite-twin` runs on one state, with its retries, deadlines, runner rules and webhooks.

## Context

`internal/buildkite`: 45 types of write in `pipedomain`, `builddomain`, `orgdomain` and `hookdomain`. `internal/engine/runners` is shared with GitHub's twin; say in the Outcome what 406 has to know.

## In scope

- Each write's check and change in one place over SQL; the Go maps deleted.
- Follow-ups (`builddomain/retries.go`), deadlines (`time.go`) and the runner rules, over the state.
- Its webhooks and story builder.

- The runner rules as rows: their endpoint and the toy's tests of them wait behind the build tag `card397`, which goes.
- Its example world without the lines that the twin now makes by itself, in the same order, so that no ID moves.

## Out of scope

- Its control endpoints (412).

## Done when

- [ ] Its tests are green, but those of the log.
