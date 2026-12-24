# 239: Cheaper tests

Depends on: none.

## Goal

`mise run check` and `mise run verify` cost less CPU, with the same coverage: no assertion weakened, no test skipped or removed, no change to the twin.

## Context

A tech-health pass after [the checks were put on 2 cores](../../docs/tools-and-shipping.md#how-the-checks-run). The machine is shared, so cost is counted in CPU-seconds (user + sys), not wall time.

## Outcome

Measured first: one run of every package as `scripts/test.sh` runs them, already compiled, took 1,316 CPU-seconds for the packages on 2 cores and 447 for `internal/fidelity` on 4. CPU profiles of the costliest (`internal/server`, `internal/github/rest`, `internal/github/graphql`, `internal/fidelity`) say where it goes: 40 to 50% of a package's CPU is `twin.New` building a world from its seed, a tick an event. `internal/github/rest` and `internal/github/graphql` built 903 worlds between them, 289 of them a base world that its test never changed.

Three changes, each a shared immutable fixture ([how the checks run](../../docs/tools-and-shipping.md#how-the-checks-run)):

- **`readBase(t)`** in `internal/github/rest` and `internal/github/graphql`: the one base world of the package, for a test that only reads. 117 REST tests and 101 GraphQL tests take it, chosen by measurement (the world's sequence, clock and pending events the same after the test as before) and then narrowed to the tests that touch their fixture only through `get`, `ask` and the reading helpers: none that sends a write, even a refused one, reaches the twin or the handler directly, or asks `/zen` or a budget. `readBase` fails a test during which the shared world gained an event or its clock moved; a temporary test that appended to it failed, naming the sequence. Both packages pass shuffled (`-shuffle=on`) on 1, 2 and 4 cores.
- **`replayed(scenario)`** in `internal/fidelity`: the replay of a recording against the twin as it is (the operations table's effects, no wrapper) is made once and read by every test that asked for exactly that. `pr-bumps` was replayed so 5 times and `review-extras` 4; now once each. The replays that take an operation away or tell an act twice are still each test's own.
- **`webhooktest.Load`** parses the 700 KB of schemas once a test binary, not once a twin, and the lists of omitted and corrected fields compare a plain schema name instead of matching it as a pattern (`path.Match` was 3% of `internal/server`'s CPU).

Before and after, as CPU-seconds of the compiled test binary of each package, built from the commit before this one and from this one, run in turn on the same machine (`-test.cpu 2`, fidelity 4; two runs each):

| Package                   | Before       | After        | Saved     |
| ------------------------- | ------------ | ------------ | --------- |
| `internal/github/rest`    | 127.0, 130.6 | 100.3, 108.5 | 19%       |
| `internal/github/graphql` | 118.6, 120.9 | 90.9, 89.1   | 25%       |
| `internal/fidelity`       | 428.7, 437.6 | 344.7, 367.1 | 18%       |
| `internal/server`         | 272.1, 345.1 | 342.7, 350.0 | none seen |

`internal/server`'s total moves by a quarter from run to run with the machine's load (its tests run git and wait on real HTTP), which hides a saving this size. Its CPU profile shows it instead: checking payloads was 22.5 s of 209 sampled before (4.8 loading the schemas, 17.7 checking, 7.1 of that in `path.Match`) and 9.5 s of 260 after (loading no longer shows, `path.Match` 2.3).

In all, about 150 of the 1,760 CPU-seconds a `verify` spends on tests. `check` (`-short`) skips the replays, so there the saving is the REST and GraphQL packages'.

What the agreement suite selects, samples or skips didn't change, and no recording changed.

Not done, and why:

- **The 200 MB publishes** of `internal/github/registry/npm` (`TestLargePublish`, `TestLargePublishByRoute`: half of that package's CPU). A smaller tarball might show the same bound on allocation, but the size is the test's claim.
- **The loops of the git oracles** in `internal/gitmodel`: each round is a different random case against real git.
- **`-cpu 1`**. The REST and GraphQL packages together took 148 CPU-seconds on 1 core, 214 on 2 and 421 on 4, and on a loaded machine no longer on 1 than on 2. The setting is yesterday's decision, measured on an idle machine, where the largest packages would take longer on 1: left for the human, with the numbers.

Ideas for others:

- **A cheaper world** is the one large saving left: `twin.New` on a seed of 300 events costs about 0.1 CPU-seconds, and `internal/server` spends half its CPU there (its tests write, so they can't share one). A twin copied from a built one (SQLite's serialised image and the log), or a cheaper tick, would take a third off the suite. In the tick, `orgproj.runPermissions` rebuilds every permission on each of its own events (10% of `internal/server`'s CPU, by design), and creating the schema is 25 ms a world.
- **Goroutines under `database/sql`**: a quarter of the REST package's CPU on 2 cores is `pthread_cond_signal`, waking a thread for the goroutine `database/sql` starts for each query inside a transaction (`Rows.awaitDone`), and modernc's for a statement with a cancellable context. It is why 1 core costs a third less.
- **`internal/projection/prproj`** (not touched: others are in it): `TestIncrementalAndRebuildAgree` and `TestLabAgreesWithProjection` are most of the package's time; worth a profile.
- **`internal/fidelity`**: each `replayScenarioWith` loads the scope and builds the lab's plan again (9 CPU-seconds a run in all).
- **The agreement suite** already borrows its twins; nothing was changed there.

`mise run verify` passes; fidelity: `total  95.8%  (5258 steps, 562749 values, 23404 diverged, 0 unexplained)`.
