# 348: What the review of the engine found

Depends on: 334, 339, 343

## Goal

A twin that runs for weeks doesn't grow for what nobody can read, no request stops it for good, and a failing test is never kept as passed.

## Context

[The review](../ideas/engine-review-2026-12-27.md), all seven findings, each with its reproduction and a fix.

## Done when

- [x] 4: `scripts/suite` keeps a package by what `go test` says of it and not by what its tests print; the review's module is a test.
- [x] 1: the events feed keeps what some feed can still show and no more; every feed answers as before, by a comparison over random worlds, and 20,000 comments cost what the review measured without it.
- [x] 2: a webhook over GitHub's documented limit is refused with its words (the page read), and no number of webhooks or Apps breaks a twin; Buildkite's and npm's likewise.
- [x] 3: a panic under the lock ends as a broken twin that says so, whose status and log can be read, in a projection's tick and in a domain; nothing waits for ever.
- [x] 5, 6 and 7: fixed, or left with the reason in the Outcome, measured.
- [x] The docs and `docs/releases/v0.0.9.md` say what a user sees change. `mise run verify`, `gen:check` and `contracts` pass; `mise run fidelity` 0 unexplained, no recording changed. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**All seven findings are fixed, each in a commit of its own**, and each was reproduced on the code before it.

| Finding | Before | Now |
| --- | --- | --- |
| 4: a failing test that prints `ok` and its package | Kept as passed, and `(cached)` the next time | Run again. `scripts/suite` reads `go test -json`, where what a test prints is only ever output |
| 1: 20,000 comments with the feed | 809 MB, by the review | 146 MB from 87. In process, 21 MB of heap against 10 MB without a feed, and the 11 MB doesn't grow |
| 2: 1,000 webhooks on a repository, then a comment | Twin broken for good | The 21st webhook for an event is a 422 |
| 3: a panic in a tick, or in a domain | No answer, then nobody is answered | A 500 with the cause, a twin that says it is broken, and its log |
| 6: 40,000 future events in one `POST` | 28.4 s | 0.3 s |
| 6: the clock moved past 100,000 | 14.1 s | 1.6 s |
| 5: a build told to a webhook service, in RSS | 184 KB, of which 22 KB without the service | 88 KB |
| 7: the second turns within a request of three events | 6 of the readings of the clock give a 500, 2 of them with a part appended | One second for all of it |

**How they were compared with before**

- `TestTrim`: random items, repositories unread and actors flagged, against a feed that keeps all. By hand, the old and the new binary over 8 random worlds of comments, visibility changes, flags, delays and clock moves: 13,200 reads of every feed alike, 498 of them of a whole 300.
- The review's driver, one client, with the same seed on the old binaries and the new: 17 saved logs, the same bytes. With 6 clients, no finding on a step clock. On a wall clock it reports refused requests that changed the twin, where the second had passed and something was due; the old binaries give the same for Buildkite's, and in GitHub's three the clock had moved a second and what was due had left the schedule.
- The race detector on `internal/engine`, `eventlog`, `clock`, `feed` and the deliveries of `internal/twin`: nothing.

**Decisions**

- **A feed's items are kept by repository, organisation, actor and visibility**, 300 of each, and not by repository and by actor as the review has it: the items of a flagged actor are hidden, so 300 newer ones of a repository can all be hidden, and an older one shows.
- **An event that owes more than 999 deliveries breaks nothing.** The last then stands for the rest, `withheld`, with how many. The limit on webhooks wasn't enough: Apps have none, and Buildkite's twin, which held its 15 services already, was broken by one build of 120 jobs told to all of them. Refusing the write instead would have refused what the real service takes, and an event of the twin's own can't be refused. To send them all needs other IDs ([backlog](../backlog/deliveries-past-999.md)). npm's twin has no webhooks.
- **GitHub's words for the 21st are its troubleshooting page's**, "cannot have more than 20 webhooks"; the rest of the 422 is believed ([W92](../../docs/webhooks.md#open-questions)). An inactive webhook counts, and `*` for every event.
- **Any panic below the log breaks it**, one in a check or a dry run too, as nobody knows what it left. The event isn't recorded, so the saved log loads. A panic of a handler's own, outside the log, still ends its request alone, as net/http has it: it has no half of anything, and the readers close their rows.
- **What was sent is compressed**, and not made again from what it was made of, as the review has it: GitHub's twin can't make a body twice, and one way serves both. A build's webhooks are small, so they shrink to a third; the rest of what is left is their events in the log.

**For whoever has a log**: one with more than 20 webhooks for an event no longer loads. [`v0.0.9.md`](../../docs/releases/v0.0.9.md#saved-logs-and-seeds) says how to mend it.

**Assertions changed**: none was loosened or removed. `TestClass` has one class more. The toy twin of the engine's tests can owe many calls and can panic, and its rule reads a call's body by the new `Find`. `scripts/suite`'s tests keep what it prints apart from its errors, as the two raced for one buffer.

**The agreement suite**: nothing changes in what it selects, samples or skips. Every package runs once more after this, as `-json` is in the key.
