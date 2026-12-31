# 423: Buildkite takes its old time, and npm reads as its rules do

Depends on: none

Branch: `follow-ups`.

## Goal

Buildkite's writes stop reading a whole build for one report, and npm's and Buildkite's reads are plain functions of `statedb.DB`.

## Context

Ten reviews looked for what one state ([394](../done/394-engine-and-npm.md) to [422](../done/422-read-traces.md)) makes possible now, by area and by profile. Jack, 2026-12-31: all that is good goes to main.

## In scope

- A build's jobs and plan are kept between writes (`KeptBy`), with a test that compares what is kept with the rows.
- The runner rules rank agents in SQL, and `runners.Next` asks `could` of the soonest line alone.
- `statedb.Found`, a check that gives its change what it found, for all of Buildkite's types that find the same rows again, or not at all.
- npm's reads as functions of a `DB`; Buildkite's four readers alike, if that is less.
- The leftovers of the old read packages, and what `BenchmarkLargeBuild` divides by.

Each only if it proves right and simpler or faster; what doesn't is dropped, with the reason in the Outcome.

## Out of scope

- What an API answers, IDs and determinism.

## Done when

- [x] What was done, its lines and its times before and after are in the Outcome, and so is what was dropped and why.
- [ ] `mise run verify` passes on `follow-ups`.

## Outcome

**A report of a job no longer reads its build**, a read is written as a rule is in both twins, and 914 lines of Go went.

| Lines of Go without tests | Out   | In  |
| ------------------------- | ----- | --- |
| Runner rules              | 77    | 42  |
| A build's jobs kept       | 64    | 93  |
| `statedb.Found`           | 407   | 402 |
| npm's reads               | 514   | 193 |
| Buildkite's reads         | 1,100 | 520 |

Tests: 79 out, 268 in.

### Times

In turn with the build from before, in seconds, the mean of two runs at a load of 5 to 9, with the processor's in brackets. Of a large build one run.

|                                         | before      | now         |
| --------------------------------------- | ----------- | ----------- |
| 1,000 builds of 10 jobs                 | 5.5 (12.0)  | 3.7 (9.0)   |
| The same, with a webhook for all of it  | 24.6 (33)   | 21.5 (27)   |
| The same by a rule, one after the other | 10.2 (10.9) | 6.4 (7.5)   |
| All at once                             | 8.9 (9.9)   | 6.6 (7.4)   |
| All at once, for 100 named agents       | 22.6 (21.1) | 11.4 (12.1) |
| A build of 4,000 jobs, a report         | 34 ms       | 0.4 ms      |
| A build of 4,000 jobs, an expiry        | 24 ms       | 0.4 ms      |

### What changed

- **A build's jobs and plan are kept** (`derive.go`: `after`), of the builds written about last, up to 20,000 jobs. A write that changed some jobs says which, and those rows alone are read. An upload, a retry and a cancelled build read all. The cache of steps' rules went. `TestKeptStatesAreTheFunctions` compares what is kept with the rows after each of 3,000 random writes, and rolls some back. It fails if a write doesn't say which job it changed, and if a rollback leaves what is kept.
- **The runner rules**: SQL ranks the agents and the first that fits is taken; `runners.Next` asks the twin of the job that comes first alone. `TestWhichAgentGetsAJob` holds that against a look at each of random agents, and passed with the code from before too.
- **`statedb.Found`**: a check that gives its change what it found. All of `builddomain`'s types but one have it, and those of `pipedomain` and `hookdomain` that looked twice. The `checked` functions and their panics went, and a build's YAML is read once for a new build, not twice. It takes a tenth to a sixth off a write. It is 5 lines less in all: it stays for its speed, and as a change can no longer find something else than its check did.
- **Reads** are functions of a `statedb.DB`, asked for once for a request ([how](../../docs/state.md#reads-as-a-rule-asks)): no `Reader`, no error but a cursor's, no `ErrNotFound`. Buildkite's webhooks ask the same functions, so `webhook.World` went. New: `statedb.ScanMaybeTime`, and `orgdomain.Page`, `First` and `The` in Buildkite's twin.
- **Leftovers**: `list` and `only` twice, `maybeTime` three times, `atWork` twice, and names that only renamed. `BenchmarkLargeBuild` times reports and expiries apart.

### Checked

- **The same answers**: 230,000 requests of six random runs to Buildkite's server, with a webhook for everything and in half of them runner rules and clock moves, were the same to the byte as before, headers, webhooks and rules included. So were all requests of both twins' server tests, but for what differs from run to run there (ports, the order of a Go map, the wall clock).
- **A read that fails** is a 500 with nothing kept, not even the request's count: `TestAFailedReadLeavesNothing`.

### Dropped

- **An index of the jobs at work**, for the ranking of agents: no clear gain.
- **A type for the `DB` that a request has**, for all twins: npm's and Buildkite's requests have a field.

### For later cards

- **`prdb/module.go`** has two lines of this card, as a change now takes what its check found (`seen`).
- **`statedb.Found` for GitHub's**: its changes find rows again by subselects and by `Must`; not looked at here.
- **`control.Tokens`** asks for a function with an error that only GitHub's gives by now.
- **A webhook's body** is most of what a webhook costs in Buildkite's twin, and half of that is its pipeline, made and checked against the description again for each.
