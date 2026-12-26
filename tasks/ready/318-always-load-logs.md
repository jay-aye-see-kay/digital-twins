# 318: A saved log always loads

Depends on: 302

## Goal

What `GET /_twin/events` gives is a seed that loads, on every twin, and scheduling an event is refused only for what is wrong with that event.

## Context

[The note](../backlog/saved-log-wont-load.md) (which goes with the card) has both ways it fails, step by step: a scheduled event that a live one made invalid, and a clock past the year 9999.

## In scope

- An event that a live one made invalid stays scheduled and is dropped when it is due, as now. A load does the same with it: what is saved replays to the same state, the dropped event among `/_twin/dropped`. An event in a seed that could never have been taken, with nothing before it to blame, is still refused with its line.
- Scheduling judges the new event, against the log and what is scheduled before it, and names it when it is refused; one that others made invalid blames nobody else.
- The clock can't be set or moved, and no start can be given, to a time that JSON can't hold.
- A property test: random live and scheduled events and clock moves on both twins, saved at any moment, load, save to the same bytes, and go on alike.

## Out of scope

- Any other change to what an event does. A new format.

## Done when

- [ ] Both sequences of the note load, on both twins, as tests.
- [ ] The property test passes, and fails with the old behaviour.
- [ ] A seed with a wrong scheduled event still names its line.
- [ ] `docs/event-log.md` says the rule, and the release notes what changes for a user.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording moved. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
