# 334: An event the twin makes and refuses doesn't break it

Depends on: 318

## Goal

A follow-up, a deadline or a runner rule's event that turns out refused is dropped where everybody can see it, and the twin goes on; a saved log loads to the same state.

## Context

Finding 3 of [the tech health review](../ideas/tech-health-2026-12-27.md): `internal/eventlog/log.go:428` breaks the twin for good, and most events of an Actions or a Buildkite world are now made by it. Findings 10 and 11 are the engine's too.

## In scope

- What a refusal of the twin's own event means: a fault of ours, never of the caller. It is logged, counted in `/_twin/status`, listed with its reason beside `/_twin/dropped`, and never makes a state that a load wouldn't make. In tests it still fails loudly, so that no suite passes over one.
- What must still break the twin (the projection refusing what the domain took), and how a user gets their world back then: said in the docs and in the error.
- One caught-up rehearsal log for scheduling, `Save` and batches in place of a replay for each (finding 10), measured.
- `GET /_twin/webhooks`: a page, a filter by state, and bodies when asked (finding 11); nobody's present call breaks, or the release notes say so.

## Done when

- [x] A toy twin whose rule makes a refused event goes on, reports it, and loads to the same bytes; both twins too, with a refusal injected at random.
- [x] Every test that uses a twin fails if one was dropped, unless it says it expects it.
- [x] Scheduling an event and saving at 50,000 events, before and after, are in the Outcome.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording moved. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**An event the twin makes itself and refuses is dropped, and that it was is a line of the log.** The rule and why are in [the event log](../../docs/event-log.md#one-that-is-refused), and what a user does, in [the server doc](../../docs/server.md#when-the-twin-is-at-fault).

**The fault, reproduced first** on main, in the toy and in both real twins' logs with a refusal put in: a job's expiry in Buildkite's, the end of a job that was out of time in GitHub's. Every later append, move of the clock and read was `ErrBroken`. `GET /_twin/events` was a 500 as well, so the world couldn't be had at all. Saved from the log directly it loaded, and broke again at the first read. GitHub's follow-ups were the other way round: its domain asked its own `Check` first, so a workflow run or a job that was refused was left out, and nothing said so.

**Decisions**

- **The drop is recorded, not worked out again.** A refused deadline leaves no event, so a load can't tell where among a second's writes it was asked for, and could take what the twin had refused. The line decides. It has no sequence number, so no ID moves.
- **What was refused is made later if the state comes to take it** and the domain still calls for it. It stays listed.
- **`Follow` and `Wake` are given `skip`**, so what is behind a refused event still happens. A domain that offers it all the same breaks the log.
- **The very same event isn't made twice in a second while something stands refused.** The property test found this: with a job's end refused, GitHub's twin asked its run to stop again and again, which would have held the twin for ever.
- **Breaking is the default**, and only the commands go on (`command.Refusals`, which breaks in a test). So every test, the fidelity replay and the tools fail at a refusal unless they say `Refusals{GoOn: true}`.
- **What still breaks a twin**: the projection refusing what the domains took, a domain that ignores `skip`, and an event no file could say. `GET /_twin/events` now works on a broken twin, and the error names it.
- **GitHub's twin offers its workflow runs and their jobs without asking `Check` first**, but for an archived or deleted repository. No test met a refusal by it.
- **Two kept logs, not one** (finding 10): a dry run applies what hasn't happened, and a domain can't undo it. Batches have the rehearsal; scheduling and `Save` share the forecast.

**How it is held.** `controltest.SavedLogs` runs a second time on both real twins with refusals: in half the runs one here and there, in the others some types always. GitHub's ten runs met 1,195, card 343's runner rules among them, and Buildkite's thirty 25. Each saved log loads to the same bytes, drops, refusals and answers, then and on a later clock. The toy goes over HTTP, with a runner rule that mends what can't be mended. Both binaries were run by hand on a saved log with such a line: they start, say so, and save the same bytes.

**Measured at 50,000 events**, on the log alone, in ms, on a machine with a load of 17 to 27, so the times are rough:

|  | GitHub's, before | after | Buildkite's, before | after |
| --- | --- | --- | --- | --- |
| Schedule an event before all that is scheduled | 9,921 | 0.1 | 1,678 | 0.1 |
| Schedule a second, later | 9,849 | 5,572 | 1,705 | 965 |
| Schedule a third, later | 10,193 | 0.1 | 1,001 | 0.0 |
| Save with five scheduled | 11,798 | 165 | 1,511 | 90 |
| Schedule another after a live write | 14,399 | 5,551 | 1,084 | 727 |
| The first batch | 14,105 | 5,235 | 1,299 | 651 |
| A batch after a refused one | 14,602 | 0.1 | 1,728 | 0.0 |
| A batch of three scheduled | 74,624 | 0.3 | 5,977 | 0.0 |

What is still thousands is one replay of the log, of what is slow in GitHub's domains. It is paid by the first question, and again after a live write if more than one event is scheduled, or one with a deadline before it.

`GET /_twin/webhooks` of a thousand builds told in 34,000 webhooks: 291 MB in 10 to 20 s, as before; without bodies 8 MB in 0.07 s, and a page of 100 in 0.03 s. With no query it answers as it did.

**Assertions changed**

- `TestBrokenTwinRefusesAndSaysSo` wanted `Save` to fail on a broken twin, and now wants its log.
- Three bodies of the control plane have the new key: `/_twin/status` in `TestStatus`, `/_twin/dropped` in `TestDropped` and in Buildkite's `TestControlPlane`.
- Test domains take the new argument of `Follow` and `Wake`. `SavedLogs.New` is given the refusals.

**For later cards**

- A `Waker` or `Follower` passes over what `skip` says. One that offers a single event picked from several has to ask while it picks, as Buildkite's `ruled` does in its `could`, or it holds up the rest.
- Offer what is meant, and don't filter by `Check`: a filter hides the fault.
- A new twin's command gives `command.Refusals()`, or its twin breaks at the first refusal.
- Still filtered by `Check`, because waiting is what they do: auto-merge, and the deletion of a merged head. A fault there shows as a merge that doesn't come.

**Least sure**

- A saved log loaded on a clock before the refusal by a later version that would take the event: it is then made once the clock is there, and moves the numbers after it. On the save's clock or later it doesn't.
- That one more of the same event for each later write is little enough noise, where a run can't be ended.
- If a workflow run is refused and one started by the same push isn't, that one's title has the ID it would have had.

Nothing the agreement suite selects, samples or skips changed, and no mutants were run. Network: none but `gen:specs`.

### Merged with card 343

- **GitHub's runner rules pass over what is refused** (`wakeRules`), so one job's report doesn't hold up the others'. Before that they ask `Check`, and say what is held up in `GET /_twin/runners`, so a refusal there is seldom.
- **Its events showed a fault of this card's**: one made in memory and the same one read from a file could differ in an empty list. They are now told apart as a file has them.

After merging cards 338, 339 (its first part), 341, 343 and 344, `mise run verify`, `mise run gen:check` and `mise run contracts` exit 0. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained), unmoved; no recording changed.
