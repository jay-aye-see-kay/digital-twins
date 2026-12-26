# 318: A saved log always loads

Depends on: 302

## Goal

What `GET /_twin/events` gives is a seed that loads, on every twin, and scheduling an event is refused only for what is wrong with that event.

## Context

Two ways it failed, found reviewing [card 302](302-buildkite-people-tokens.md) (their note in the backlog went with this card):

- **A scheduled event that a live one made invalid.** Schedule the revocation of a token, revoke it now, and schedule anything else: 422, naming the revocation. The log saved then doesn't load, naming it too.
- **A year past 9999.** `POST /_twin/clock` with `{"set":"9999-12-31T23:59:59-12:00"}` sets the clock to a time that no JSON time can hold, and an event is recorded then.

## In scope

- An event that a live one made invalid stays scheduled and is dropped when it is due, as now. A load does the same with it: what is saved replays to the same state, the dropped event among `/_twin/dropped`. The saved log says which events may be dropped so, with a key on their lines, `"may_drop":true`. Every other line that is refused still fails the load with its number.
  - _Amended while building._ The card had the load tell by itself: an event was to be refused only "with nothing before it to blame". That is unsound, as what is to blame can be gone from the log. Schedule X, and E that needs what X makes; a live event spoils X; the clock passes X, which is dropped, and dropped events aren't saved. What is left is a line E that names what nobody makes, byte for byte a seed with a mistake. And any repeat in a seed written by hand has something before it to blame.
- Scheduling judges the new event, against the log and what is scheduled before it, and names it when it is refused; one that others made invalid blames nobody else, and one that spoils a later one is taken.
- The clock can't be set or moved, and no start can be given, to a time that JSON can't hold.
- A property test: random live and scheduled events and clock moves on both twins, saved at any moment, load, save to the same bytes, and go on alike.

## Out of scope

- Any other change to what an event does. A new format, but for the key above: it is only on lines of logs that didn't load at all.

## Done when

- [x] Both sequences of the note load, on both twins, as tests.
- [x] The property test passes, and fails with the old behaviour.
- [x] A seed with a wrong scheduled event still names its line.
- [x] `docs/event-log.md` says the rule, and the release notes what changes for a user.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording moved. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

`GET /_twin/events` gives a seed that loads, on both twins. The rule is in [the event log's decisions](../../docs/event-log.md#decisions).

**Built**

- `Log.Save` marks the scheduled events that would be refused as things stand, found by one dry run when anything is scheduled. `Load` drops a marked line that is refused, at once or when due, and takes one that is valid; the next save works the marks out again. `may_drop` is `true` or absent, refused by `POST /_twin/events` and on an event that can't be scheduled. It can't be refused on another recorded line: a load on a later clock looks the same.
- Scheduling dry-runs up to the new event and judges it alone.
- `clock.ErrRange` for a start or a move outside the years 0 to 9999 (400). A step clock that writes take to the last second stays there, as a write can't be refused for it. A deadline after that is none.
- `Log.Append` refuses a payload that JSON can't hold (a time in it past 9999) and a time out of the range, which broke every later save.
- What a load drops is logged at startup, as any drop is.
- `controltest.SavedLogs`, the property: a random run of live and scheduled events, batches and clock moves, with steps of 0 to 2 s; at random moments the log is loaded into another twin, which has to save the same bytes, answer each later thing alike and drop the same. It is loaded on a later clock too, against one moved there. `controltest.SpoiltSchedule` is the note's two sequences over HTTP. Both run on both twins.

**How each kind of event fares**

- _Follow-ups and deadlines_ need nothing: they are made again from their cause, or are in the log as lines, and one whose cause was dropped is never made. The property on GitHub's twin has auto-merge, jobs being queued, merge groups landing and timing out, and cancelled runs, and fails if a kind didn't happen.
- _Batches_ are judged event by event in the rehearsal and for real, so a live event of a batch may spoil a scheduled one of it.
- _Events only the twin records_ are never scheduled, so never marked. The property attempts webhook deliveries in one run.

**Checked against the old behaviour**: with `eventlog`, `clock` and `engine` as they were, the property fails in its first runs on a log that doesn't load. Both passed 200 and 300 runs once; the suite does 11 and 15.

**Cost**: scheduling does what it did, or less (it stops at the new event). A save with something scheduled replays the log's checks: 22,000 of GitHub's events, 2,000 of them scheduled, save in about 75 ms holding the twin, against 30 ms with none scheduled.

**Assertions changed**: none. One case was added to a table of `cmd/github-twin`'s bad options.

**For later cards**

- A domain's `Check` is now run by every save with something scheduled, on fresh domains: it has to stay free of effects, as it always had to.
- A new twin gets the property by a `controltest.SavedLogs` of its own events.
- Not carried by a saved log, as before: events already dropped, what is owed to a webhook and wasn't sent (`from_sequence`), counts of requests.

**The agreement suite**: nothing it selects, samples or skips changed. No mutants were run.

**Least sure**: that a load on a clock _before_ the save's isn't promised is enough. A log with a webhook attempt after that clock is refused there, as before ([webhooks](../../docs/webhooks.md)), and the property doesn't try one.
