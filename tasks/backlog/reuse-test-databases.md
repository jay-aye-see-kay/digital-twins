# Reuse the tests' databases

> Keep SQLite, and spend less on it in tests: a prototype took about a quarter to a third off the CPU of the packages it was measured on. An idea, not started.

Measured on 2026-12-26 by another session, on a scratch copy of main at 2f1eabac (linux/arm64, 8 cores, load 11 to 27), and not repeated by whoever wrote this note. The figures are CPU, user and system, as wall time says nothing at that load; a difference under about 10% is noise.

## Where the CPU goes

- **SQLite and its driver layer** (`database/sql`, modernc's Go driver, our wrapper) are 51% of `github/rest`'s test CPU, 63% of `graphql`'s, 58% of `server`'s, 60% of the agreement suite's and 76% of `prproj`'s (`-test.short -test.cpu 2`).
- **Loading the base world from its seed** (298 events, 205 to 280 ms): `orgproj.runPermissions` 21%, of which `insertPermissions` 15%; `prproj.runReviews` 12%; making the schema 12%; `eventlog.Load` about 2%.
- **After an image is restored**, the new connection parses the whole schema and prepares its statements again.
- Compiling modernc is 19 of a cold build's 234 CPU seconds, and then cached.

## The approach

Three changes, all in `internal/projection`, about 150 changed lines as a sketch without its own tests, error handling or lint:

1. **Reuse a database made from an image.** The connection holds an outer transaction, and a tick's own (`stmtConn.BeginTx`) becomes a `SAVEPOINT`. `Projection.Close` rolls back to the image and gives the connection, with its prepared statements, to a small pool on the `Image` (8 at most).
2. **`runPermissions` writes only the rows that changed.** It still computes every permission, so nothing is asked of which event touches what. A cheaper first step than [incremental permissions](incremental-permissions.md), and it doesn't replace that: the computing is still O(rows).
3. **`projection.New` copies one image of the empty schema**, made once a process, and makes no tables.

| Package              | CPU before | CPU after | Runs              |
| -------------------- | ---------- | --------- | ----------------- |
| `github/rest`        | 21.9 s     | 16.1 s    | 4 before, 3 after |
| `github/graphql`     | 21.1 s     | 14.2 s    | 4 before, 3 after |
| `server`             | 165 s      | 125 s     | **1 each**        |
| `projection/orgproj` | 10.9 s     | 7.0 s     | **1 each**        |

The second change alone looked like about 10% on `rest` and `graphql`, from few runs.

**Passed with the sketch, under `-short` only**: `github/rest`, `github/graphql`, `server`, `projection`, `orgproj`, `prproj`, `twin/twintest`. **Not run**: the agreement suite, fidelity, the race detector, the full suites, `mise run verify`. The pool's memory wasn't measured.

## To settle

- What a rollback doesn't undo, and so could leak from one test into the next: pragmas, attached databases, temporary tables, a statement left open, a twin that broke in the middle of a tick.
- Whether only tests get the pool. A served twin closes its projection once, and an outer transaction held for its whole life is a change to it that it gains nothing from.
- What it adds to what is taken already: [test time](test-time-after-webhooks.md) has the images, and [read hotspots](twin-read-hotspots.md) the statement cache.

## Ruled out

- **ncruces/go-sqlite3** v0.39.0: `rest` and `graphql` pass, no faster.
- **mattn/go-sqlite3** (cgo): no faster at loading the base world. Its suite figures say nothing, as writes after its `Deserialize` failed with "database or disk is full".
- **modernc v1.64.0**: no clear gain over v1.63.0.
- **`foreign_keys` off**: no saving that shows, and it breaks tests, as `ON DELETE CASCADE` is behaviour here (a deleted team's children).
- **Go structs instead of SQLite**: the highest ceiling, a guess of twice as fast or a little more, for a rewrite of about 34,000 lines and 1,300 SQL literals.

## Later, not tried

- Skip the systems that an event can't affect, `runReviews` first.
- Go round `database/sql`: the driver layer is 9 to 16% of test CPU, but about 415 lines name `sql.Tx`.

## Done when

- The savings are measured again on the main of the day, with several runs each.
- A reused database dumps the same as a fresh one, after writes, after a refused write and after a broken tick.
- `mise run verify` passes, the race detector on `internal/projection` too. The Outcome says whether it changes what the agreement suite selects, samples or skips.
