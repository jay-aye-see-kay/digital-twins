# 294: Tests reuse their databases

Depends on: none

## Goal

The tests spend clearly less CPU on SQLite, and no test can see what another wrote.

## Context

The backlog note this card was promoted from, kept below in short: a sketch took a quarter to a third off the CPU of the packages it was measured on, with few runs and under `-short` only. Related: [test time](../backlog/test-time-after-webhooks.md), [read hotspots](../backlog/twin-read-hotspots.md), [incremental permissions](../backlog/incremental-permissions.md). The note itself (`reuse-test-databases.md`) is gone: what was worth keeping of it is in the Outcome.

## In scope

Three changes, each its own commit and each measured alone, so that one that doesn't pay is left out:

1. `runPermissions` writes only the rows that changed.
2. `projection.New` copies one image of the empty schema.
3. A database made from an image is reused: an outer transaction, a tick as a `SAVEPOINT`, a rollback on `Close`, a small bounded pool. **For tests only**, asked for explicitly: a served twin keeps its transactions as they are.

## Out of scope

- Another SQLite driver, replacing SQLite, skipping whole systems by event type. Any change to what the twin answers.

## Done when

- [x] CPU (user and system) before and after, several runs each on the same machine, for `rest`, `graphql`, `server`, `orgproj` and the agreement suite; the Outcome has the table, and says what was left out and why.
- [x] A reused database dumps the same as a fresh one after writes, after a refused write, after a tick that broke half way, and after a test that failed or left a statement open. One that can't be put back is thrown away.
- [x] A test fails if one test's write can be read in the next, shown by breaking the rollback.
- [x] The race detector passes on `internal/projection` and its users in `internal/twin`; the pool's memory is measured and bounded.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording moved. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

All three changes pay, so none was left out. Each is a commit.

1. **`runPermissions` writes only what changed.** It computes every row as before, reads the table, deletes the rows that are gone or differ and inserts the ones missing. Only a plain `INSERT` is used, so a row wanted twice still fails.
2. **`projection.New` copies one image of the empty tables**, kept once a process by the schema's text; the rebuild's own image of them went into it. A process's first projection still makes its tables, so a served twin's database is the kind it was, not a deserialised one, which SQLite caps at 1 GiB.
3. **A copied world's database is used again**: `Image.Reusing`, asked for by `twintest.SeededOn` alone. How it works, and when a connection is thrown away, is in [how the checks run](../../docs/tools-and-shipping.md#how-the-checks-run) and `internal/projection/reuse.go`.

**CPU**, user + system seconds, median (lowest to highest), whole packages, not `-short`, on 2 cores a binary. The binaries were built from each commit before main was merged in, and run in turn, the order reversed every other round, on an 8-core machine that other agents were using. Five runs each; the agreement suite is its 13 packages together, three runs of the first and last only.

| Package | Before | With 1 | With 1 and 2 | With all three | Saved |
| --- | --- | --- | --- | --- | --- |
| `github/rest` | 21.7 (20.8 to 23.0) | 20.6 (19.0 to 20.7) | 19.5 (18.4 to 21.2) | 16.7 (15.6 to 21.5) | 23% |
| `github/graphql` | 19.6 (16.3 to 25.1) | 17.8 (16.3 to 20.1) | 15.6 (15.5 to 20.3) | 13.3 (12.4 to 16.5) | 32% |
| `server` | 200.7 (190.1 to 218.3) | 182.4 (170.5 to 216.2) | 174.8 (168.5 to 204.5) | 147.5 (142.4 to 166.6) | 27% |
| `projection/orgproj` | 9.2 (8.6 to 9.7) | 5.8 (4.7 to 6.5) | 5.4 (4.5 to 6.1) | 5.5 (5.0 to 5.7) | 40% |
| Agreement suite | 455.3 (447.2 to 469.0) | not measured | not measured | 432.2 (418.1 to 434.3) | 5% |

The second change is the smallest, and its step in each row is within the noise. What shows it alone: a `New` of the four main modules took 7 to 8 ms against 84 to 127, and of the organisation's 2.4 to 3.9 against 10 to 13, both on a loaded machine; the agreement package makes 86, `prproj` 296. The third does nothing for `orgproj` and the agreement suite, whose twins come from no image.

**Isolation.**

- What is handed on is the driver's connection, not the `*sql.DB` as in the sketch. A finished test that still holds its twin, a read or a statement gets an error, never the next test's database.
- After the rollback the database's bytes are compared with the image's. In the full runs of `rest`, `graphql`, `server`, `gitserve` and `world` no connection was thrown away as unfit, and 1,849 of 2,233 twins started on a used one (counted with a bound of 6).
- Two things the sketch had wrong: `Image` of such a twin would have lacked its writes (SQLite serialises only what is committed), so it commits first and the connection isn't used again; and a write interrupted by its caller's context would have rolled back the test's whole world, so writes there aren't interrupted. The second has no test: I found no way to time one without a clock.
- **Breaking it by hand**, each change undone after. The rollback left out, or made a commit, with and without the byte comparison: `TestAReusedDatabaseIsItsImages` fails, and for a commit `TestAReusedCopyIsAFreshLoad` too, on the base world. Each of the checks that throw a connection away left out, the tick's own rollback, the commit before an image, and the bound: a test fails for each.

**Memory.** At most 12 idle connections a binary, about 10 MB each. The largest resident size went from about 555 to 720 MB for `rest`, 510 to 610 for `graphql` and 5.5 to 6.3 GB for `server`, which was that large before. With 6 kept, `server` cost about 7% more CPU; with 24, no less than with 12 (two runs each).

The race detector passes on `internal/projection`, `internal/engine` and `internal/twin`, with main merged in (`internal/twin/image.go` is `internal/engine/image.go` since).

**The agreement suite**: nothing it selects, samples or skips changed. Its harness still loads the base world from its seed for each twin. Building them on `twintest.SeededOn` is the next saving there, and a change to what the mutation gate runs, so not made here.

No existing assertion was changed. Two comments in `image_test.go` were.

**Kept from the note**

- Ruled out: ncruces/go-sqlite3 v0.39.0 (no faster), mattn/go-sqlite3 (cgo, no faster at loading), modernc v1.64.0 (no clear gain over v1.63.0), `foreign_keys` off (cascades are behaviour here), Go structs for SQLite (a rewrite of about 34,000 lines).
- Not tried: skipping systems an event can't affect, `runReviews` first; going round `database/sql`, 9 to 16% of test CPU, but about 415 lines name `sql.Tx`.

`mise run verify` passes, with main merged in (cards 296 to 304); the replay reads `total  96.3%  (5258 steps, 562699 values, 20959 diverged, 0 unexplained)`, as before the card. No recording moved.
