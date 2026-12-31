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

- [x] The gate passes with the same kills, and `check` takes no longer.

**The risk**: a difference that shows only in a middle state is `verify`'s to find.

## Outcome

**What changed**

- `check` compares the base world and the state after the last change, and `verify` the state after each. Nothing decides at run time what is compared.
- Gone: `internal/readtrace`, `trace.go` of `statedb`, `engine` and `twin`, the recorders of clock and budget, `Untraced`, the canary and its seed, the cross-check, the two lint rules, and their docs.
- Gone with them, as nobody else needed them: `Clock.Before`; the interface `budget.Limits` and the type `twin.Limits` (handlers have `ratelimit.Clocked`); `Shell.Traced`; the memo that all pools shared; the requests kept with each fact; the counter's table of cells; the suite's `-agreement.fresh`, and the mutation harness's `-seeds` and meta line. `twin.Draws` stays, in `draws.go`.
- New: `statedb.Watch`, which tells a test of each query. Two tests of something else counted queries by a trace: that a page of 100 runs asks no more than one of 2, and that what is asked after every write scans little.
- 3,123 lines out and 414 in, but for this card: 2,142 and 295 of code, 836 and 61 of tests, 80 and 20 of docs, 65 and 38 of `scores.txt`.

**The gate** passes, with the same kills: exhaustive, `verify` and `check` 27 of 30 each, and of the 3 adversarial ones 3, 2 and 2. Each mutant fails cells of the same steps as before. It took 15 minutes. The recorder says of each cell whether `check` compares it (`Record.Check`).

**Times**, on 8 quiet cores, `go test -count=1 -cpu=2 -p=4` of the suite:

|                     | Before                           | After                            |
| ------------------- | -------------------------------- | -------------------------------- |
| `check`, three runs | 44.3, 42.3, 42.8 s; 286 s of CPU | 30.8, 28.6, 28.1 s; 181 s of CPU |
| `verify`, one run   | 75.6 s; 524 s of CPU             | 55.5 s; 382 s of CPU             |

After a change `check` now asks for 40,000 requests, for 82,000.

**Tests that went**, all only about traces:

- `readtrace`: `TestVerify`, `TestIncomplete`, `TestExactClock`, `TestAddReadMerges`, `TestHashRow`, `TestSeen`, `TestContext`.
- `statedb`: `TestTraceRecordsWhatAReadRead`, `TestTraceIsIncomplete`, `TestUntracedReadsRecordNothing`, `TestATraceKeepsNothing`.
- `twin`: `TestTracedRecordsEveryInput`, `TestTraceIncompleteInputs`, `TestUntracedRequestsRecordNothing`.
- `agreement`: `TestCrossCheckCatchesAnUntracedInput`, `TestACellBeyondVerifyComesOutAsItDid`, `TestTraceRecordsTheCommentMemo` (that a memo answers as a fresh read does is `prdb`'s `TestMemoAnswersAsAFreshRead`).

**Found, and left**: a page of workflow runs reads its runs' actor again for each run, the same query with the same argument. The test counts different queries, as it did.
