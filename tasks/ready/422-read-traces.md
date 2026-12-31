# 422: `check` without read traces

Depends on: [415](../done/415-one-state-review.md), and Jack's yes

## Goal

The agreement suite's quick tier keeps what it catches and loses its hardest machinery.

## Context

From the look for opportunities of 415. After each of the 12 steps of its story `check` skips cells whose read traces still hold: 82,000 requests for `verify`'s 474,000. The traces go through everything that reads: a driver wrapper that hashes rows, recorders of clock and budget, `KeptBy` that keeps nothing, `Untraced`, `incomplete`, a canary, a cross-check, and two lint rules. No command can make one.

In the gate's last run every mutant that was caught after a step failed a cell at the last step too. The base world and the last state alone are 171,000 requests, for 205,000 now, and catch the same 27 of 30.

## In scope

- `check` compares the base world and the last state, `verify` every state, as now. Read traces go, some 1,400 lines and 650 of tests, with their docs. The gate runs once.

## Out of scope

- The matrix itself: 7 of 22 mutants of one API are caught by nothing else.

## Done when

- [ ] The gate passes with the same kills, and `check` takes no longer.

**The risk**: a difference that shows only in a middle state is `verify`'s to find.
