# 409: `/__control`, the clock and the rate-limit switch

Depends on: 408

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

Every twin's control plane is at `/__control/`, with one shape, and has the clock and the switch that a setup script needs.

## Context

[The table](../../docs/one-state.md#setting-a-world-up).

## In scope

- `/_twin/…` becomes `/__control/…`, with no alias. `github-runner`, the examples, scripts and tests follow.
- `status` as in the table. `webhooks/wait` waits for deliveries to settle and for nothing else.
- `clock`: `advance`, `set` and `run`, [real time from here](../../docs/one-state.md#time). `-clock` and its fellows follow; `buildkite-twin` starts at the machine's time, running.
- Every command's help, and the docs, write flags with two hyphens.
- `rate-limits`: off, and on again with full budgets. In npm's twin, if it has none, it isn't there.

## Out of scope

- `events`, which stays under the new path until 413.

## Done when

- [x] A test for each twin: told a month of history on a simulated clock, it is then let run in real time.
- [x] Limits off, more requests than a budget, on again: the budget is full.

## Outcome

Done. The control plane is at `/__control/`, and [its reference](../../docs/server.md#control-plane) is one table for all twins.

**The shape**

- **Settings are `GET` and `PUT`** (consistency, limits, actions, rate-limits), **rules `GET`, `POST` and `DELETE`** (faults, runners), and what is done is `POST`. Whatever changes something answers as a `GET` of the same path then would, and no longer with the event it made. In Go: `control.Settings`, `Rules` and `Causes`, each given a `Read`.
- **The clock has no modes.** It steps by each write, by 0 for one that only the harness moves, until `{"run": true}` lets it run from where it is. It can still be moved then. A seed or a write later than a clock that runs moves it too, where it was refused.
- **Flags**: `--clock-run`, `--clock-start` and `--clock-step`. `-clock wall` is `--clock-run`, `manual` is `--clock-step 0`, and for `buildkite-twin`, which runs by default, `step` is `--clock-run=false`. With no start given, a clock that runs starts at the machine's time and another where the seed ends.
- **Every command starts the webhooks' sender**, which sleeps while the clock doesn't run. So a clock let run sends what was owed.
- **`rate-limits`** (`internal/engine/limits`): one row that both twins' limits ask, beside their budgets. It is `UseUp`'s and no write, so to switch them moves no ID.
- **`status`**: `version`, `seq`, `clock`, `next_due`, `webhooks_waiting`, `refused_follow_ups`. `engine.Version` is set by the release build, for all three commands.

**What went**: `now` and `random_seed` of the status, `at` in the bodies of settings and rules (nothing is dated ahead), `"settled": true` in a wait, Buildkite's `/_twin/limits`, `ErrWallClock`, `ErrHarnessDelivers`, and the test that ran v0.0.9's upgrade note.

**What I would leave out of a promise**

- `seq`, `from_sequence` and `past` deliveries, which go with seeds (413).
- `actions/dismiss` with its `seq`, `path`, `reason` and `standing`: a way round what the twin can't start yet, and not part of a world.
- `actions/job`, `actions/token` and `actions/artifacts` are `github-runner`'s protocol with the twin. A path of their own would say so.
- `limits`: `PUT orgs/{login}` could have them, as they are an organisation's.

**For later cards**

- **410**: a snapshot has whether its clock runs. After a restore the sender does the right thing at its next look, but it has to be woken (`Held.Wake`), and what was in flight let go (`inFlight`). `status` says the release, which is `dev` for every build of ours, so it can't tell builds apart.
- **411, 412**: `control.Routes` are whole paths. For `users/{login}` they need patterns, as `http.ServeMux` has them. Buildkite's limits of an organisation have only the event `rate_limits_set` now: `orgs/{slug}` can have them, if anybody needs them.
- **413**: `scripts/capture/dry-run.sh` still asks for `GET events`, which has been gone since 394. In `server.md`, "A saved log" and "A twin that is broken" in `server.md` describe what is gone.
- **Merging**: `/tmp/409/rename.sh` does the paths, the flags and the methods, and is safe to run again. What it can't do is in its head.
