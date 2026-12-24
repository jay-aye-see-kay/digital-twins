# 254: Deadlines in the log

## Goal

Merge queue card 1 of [the list](../backlog/merge-queue-cards.md), as [the design](../../docs/merge-queue.md) has it. Card N of that list is ready card 253 + N.

## Context

The design is what this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number and registers a [contract](../../docs/contracts.md) if it serves a workflow. Everything about the merge queue is believed, not captured. A ruleset with the `merge_queue` rule stays refused until card 3 (256), so this card is tested beneath that gate.

## In scope

Depends on: none.

`eventlog.Waker` ([the decision](../../docs/merge-queue.md#time)): the log releases a domain's next deadline in time order with the schedule, at its own time, on a clock move, an append, a read, a load and a dry run; `next_due`, and the wall clock's background sender. No domain implements it yet: a made-up one in the tests does.

Done when: under each clock mode a deadline is made once, at its own second; one jump over several makes each in order, and those they bring on; an event before the deadline cancels or moves it; a saved log loads to the same bytes, and a seed without the deadline's event gets it; batches and rehearsals agree; `event-log.md` has the mechanism, moved from the design.

Files: `eventlog`, its tests, `internal/server`'s status, `event-log.md`.

## Out of scope

What the list gives to another card.

## Done when

- [x] What "Done when" above says.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

Parallel: 254 with 255.

## Outcome

Built: `eventlog.Waker`, asked by the log (`Log.wake`) before every event it admits for the first time, whichever way that came, and up to the clock's now on a release. [How it works](../../docs/event-log.md#a-deadline) moved there from the design; [the queue's own two deadlines](../../docs/merge-queue.md#time) stayed. No domain implements it, so no log changes.

What the design didn't say, decided here:

- **Late deadlines.** One whose time is before the event that called for it is made at that event's time (a wait of 0 minutes, or an edit that shortens one).
- **Two domains at one second**: the factory's order.
- **A dated append** at the deadline's own second goes before it, even when that second is now; a stamped one goes after. So `twin.Writer.AppendAll`, which dates its events, now releases what is due first, to be a live write like any other.
- **The background sender needed no change** but its comment: it sleeps until `Log.NextDue`, which counts deadlines.
- "Unless that line is the very event" needs no comparison: only deadlines strictly before a line's time are made before it, and a saved deadline is a line of its own time.
- **A refusal** breaks the log, as a follow-up's does.

Shapes of saved logs and seeds: unchanged.

Tests: a toy domain in `wake_test.go`, with 300 seeded random runs that give the same bytes read or not, batched or not, and loaded under any clock; in `internal/twin`, the fault domain with a made-up expiry (`Config.domains`, unexported) for the status and the wall clock's sender, run once with `-race`.

For card 256: the queue's `Check` must take `merge_group_timed_out` only at or after its deadline, and `Wake` must stop calling for an event once it is recorded, or the log never stops making it.

The agreement suite selects, samples and skips what it did.
