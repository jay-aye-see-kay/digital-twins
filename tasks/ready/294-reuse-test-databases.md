# 294: Tests reuse their databases

Depends on: none

## Goal

The tests spend clearly less CPU on SQLite, and no test can see what another wrote.

## Context

The backlog note this card was promoted from, kept below in short: a sketch took a quarter to a third off the CPU of the packages it was measured on, with few runs and under `-short` only. Related: [test time](../backlog/test-time-after-webhooks.md), [read hotspots](../backlog/twin-read-hotspots.md), [incremental permissions](../backlog/incremental-permissions.md). The note itself, [reuse test databases](../backlog/reuse-test-databases.md), has the figures, the approach and what was ruled out; it goes when the card is done, with what is worth keeping moved to the docs or the Outcome.

## In scope

Three changes, each its own commit and each measured alone, so that one that doesn't pay is left out:

1. `runPermissions` writes only the rows that changed.
2. `projection.New` copies one image of the empty schema.
3. A database made from an image is reused: an outer transaction, a tick as a `SAVEPOINT`, a rollback on `Close`, a small bounded pool. **For tests only**, asked for explicitly: a served twin keeps its transactions as they are.

## Out of scope

- Another SQLite driver, replacing SQLite, skipping whole systems by event type. Any change to what the twin answers.

## Done when

- [ ] CPU (user and system) before and after, several runs each on the same machine, for `rest`, `graphql`, `server`, `orgproj` and the agreement suite; the Outcome has the table, and says what was left out and why.
- [ ] A reused database dumps the same as a fresh one after writes, after a refused write, after a tick that broke half way, and after a test that failed or left a statement open. One that can't be put back is thrown away.
- [ ] A test fails if one test's write can be read in the next, shown by breaking the rollback.
- [ ] The race detector passes on `internal/projection` and its users in `internal/twin`; the pool's memory is measured and bounded.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording moved. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
