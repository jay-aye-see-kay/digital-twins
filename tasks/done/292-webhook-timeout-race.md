# 292: TestWebhookTimesOut never fires the wrong timer

Depends on: none

## Goal

`TestWebhookTimesOut` passes however the machine schedules it, as a failure of it stops an unrelated card's `mise run verify`.

## Context

A backlog note, gone since, said how it fails, from reading: the App's handler may take the wait's 60-second timer for the delivery's own.

## In scope

- Make the wrong order happen every time first, and see the test fail as the note says. If it fails for another reason, that is the finding.
- Fix the fixture so that each timer is told from the other, for every test that uses it. No sleep, no longer timeout, no retry. If the fault is the twin's and not the test's, fix that and say so.
- The note goes.

## Done when

- [x] The forced order fails before and passes after.
- [x] The test passes 200 times running, and with the race detector.
- [x] `mise run verify` passes.

## Outcome

The fault was the test's, and as the note said. With the delivery's request for its timer held back until the wait had asked for its own, every run failed with "the App has 1m0s to answer" and then the wait's 408. The twin is right: the two are asked for by different goroutines, in either order.

`newWallTwinFrom` (`internal/server/webhook_wall_workflow_test.go`) no longer passes on a wait's timer, which it knows by its length, `waitTimeout`, the same 60 seconds as in `settled`. A test that takes a timer therefore can't be given a wait's, and still checks that a delivery's is 10 seconds. The forced order passes with this, and the forcing is gone.

Runs of `TestWebhookTimesOut`: 200 in a row, and 30 with the race detector. The five tests that use the fixture also ran 5 times each with the race detector; a first try at 20 each reached `go test`'s own limit of 10 minutes, still making progress and with no race reported.

The timer is told by its length, as a length is all the twin gives with one. So a wait with another timeout on this fixture would be passed on as a delivery's, and the check of 10 seconds would say so. A delivery limit of exactly 60 seconds would be taken for a wait's, and the test would hang.

No other fixture gives the twin timers of its own. `internal/twin`'s tests of the wall clock run in `synctest` bubbles, where timers fire by their time.
