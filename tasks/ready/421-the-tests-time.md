# 421: The tests take main's time

Depends on: 417

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

`go test ./...` and `mise run check` take about as long as on main.

## Context

`go test ./...` took 343 s on main, and 613 s here before [416](../done/416-speed.md#tests)'s last mends. `prdomain`'s tests take 131 s alone for main's 9, as rules that were Go maps are rows. A profile (415):

- 20% tells a story twice: `domainstest.Told` makes all of its writes again in a second state, at 11 places left after 416's `copied`, and `prproj`'s `load` at 16.
- 21% is SQLite preparing statements and 7.5% reading the schema of a new connection. `reuse.go` saves that for `twintest`'s worlds alone: the empty state that each story starts from could have it too.
- 3% is `Reusing()` on an image used once (`imageOf`).
- Five tests of random runs are half of the time.

## In scope

- Those, then a profile again, then the slowest packages by it. Fewer random runs only where main's took as long to say as much.

## Out of scope

- The agreement suite's read traces ([422](422-read-traces.md)).

## Done when

- [ ] `go test ./...`, `check` and `verify` from cold, against main's on the same quiet machine, are in the Outcome.
