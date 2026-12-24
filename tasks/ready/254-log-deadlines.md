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

- [ ] What "Done when" above says.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

Parallel: 254 with 255.
