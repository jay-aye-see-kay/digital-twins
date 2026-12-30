# 409: `/__control`, the clock and the rate-limit switch

Depends on: 408

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

Every twin's control plane is at `/__control/`, with one shape, and has the clock and the switch that a setup script needs.

## Context

[The table](../../docs/one-state.md#setting-a-world-up).

## In scope

- `/_twin/…` becomes `/__control/…`, with no alias. `github-runner`, the examples, scripts and tests follow.
- `dropped` goes. `status` as in the table. `webhooks/wait` waits for deliveries to settle and for nothing else.
- `clock`: `advance`, `set` and `run`, [real time from here](../../docs/one-state.md#time). `-clock` and its fellows follow; `buildkite-twin` starts at the machine's time, running.
- Every command's help, and the docs, write flags with two hyphens.
- `rate-limits`: off, and on again with full budgets. In npm's twin, if it has none, it isn't there.

## Out of scope

- `events`, which stays under the new path until 413.

## Done when

- [ ] A test for each twin: told a month of history on a simulated clock, it is then let run in real time.
- [ ] Limits off, more requests than a budget, on again: the budget is full.
