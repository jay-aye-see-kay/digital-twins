# 292: TestWebhookTimesOut never fires the wrong timer

Depends on: none

## Goal

`TestWebhookTimesOut` passes however the machine schedules it, as a failure of it stops an unrelated card's `mise run verify`.

## Context

[The note](../backlog/webhook-timeout-test-race.md) says how it fails, from reading: the App's handler may take the wait's 60-second timer for the delivery's own.

## In scope

- Make the wrong order happen every time first, and see the test fail as the note says. If it fails for another reason, that is the finding.
- Fix the fixture so that each timer is told from the other, for every test that uses it. No sleep, no longer timeout, no retry. If the fault is the twin's and not the test's, fix that and say so.
- The note goes.

## Done when

- [ ] The forced order fails before and passes after.
- [ ] The test passes 200 times running, and with the race detector.
- [ ] `mise run verify` passes.
