# 190: Lose, delay, repeat and reorder deliveries

Depends on: 189

## Goal

A test can put an App through every bad delivery it must survive, at a chosen point, and replay it.

## Context

[Faults and disorder](../../docs/webhooks.md#faults-and-disorder), on [faults](../../docs/faults.md) and [consistency](../../docs/consistency.md).

## In scope

- `faultdomain.Rule` takes `webhook` (event, action, App) as an alternative to `path` and `operation`; the API's effects and the webhook's are refused on each other's rules.
- The effects `drop`, `delay` (`seconds`), `reorder`, `duplicate`, `delivery_timeout`, `connection_failed`. Which rule fires is settled when a delivery is derived, a redelivery's too, and is a function of the log. `GET /_twin/faults` counts them with the rest.
- The consistency setting `webhook_delay`, fixed in the tick.
- `deliver` answers `next_due` for what waits; advancing the clock makes it due.

## Out of scope

Random disorder; faults on the App's API calls (they exist).

## Done when

- [x] Each effect has a test over the public server that asserts the consumer's outcome, `settled` and `next_due`, and what the deliveries API shows.
- [x] A saved run with every effect replays to the same list, counts included, calling nobody; run again from its seed with the same consumer it gives the same log.
- [x] Overlapping rules: every match counts, the oldest fires, as for API calls.
- [x] A contract: a duplicate and a reversed pair of `synchronize` leave an idempotent consumer with the right head.
- [x] `docs/webhooks.md`'s section, and one row each in faults and consistency linking to it.
- [x] `mise run verify` passes and `mise run fidelity` has 0 unexplained.

Parallel: with 187 or 191.

## Outcome

A test scripts a lost, late, repeated, disordered, timed-out or refused delivery through `/_twin/faults`, on any clock, and the saved run replays with the same faults and counts. The effects are the harness's own, and everything about GitHub here is believed. How it works is in [webhooks](../../docs/webhooks.md#faults-and-disorder).

**Built**

- `webhook` and `seconds` on `faultdomain.Rule`, and the six effects. Each kind of rule refuses the other's effects and fields, and an event the twin doesn't send.
- `internal/webhook/fault.go`: a rule fires as the outbox derives a delivery. `Outbox.Take` places the reordered, and `Settled` leaves out one that waits for another, so the wall clock's sender sleeps. `Sender.Send` settles a scripted timeout or refusal.
- `faultproj.Counts`: the one way of counting, for calls (in the twin) and deliveries (in the outbox).
- `webhook_delay` in the consistency settings; `dropped`, `duplicate_of` and `fault` in `GET /_twin/webhooks`.

**Decisions**, each in [webhooks](../../docs/webhooks.md#faults-and-disorder)

- **`reorder` waits for the next delivery that its rule matches**, not for the App's next of any kind, as the design had it. A push owes a `synchronize` and a `check_suite`, so the design's rule could never reverse two `synchronize`. A rule that names nothing still does what the design said.
- A reordered delivery whose next is delayed waits for it, so `next_due` is the later one's.
- A duplicate isn't counted by any rule, nor is a withheld delivery. A rule in a seed counts the `past` ones.
- `drop` is a 404 in the deliveries API, `GET` and redelivery alike, and stays `dropped` under `from_sequence`.
- `delivery_timeout` to an App that is down records the refused connection: there was no answer to wait for.
- `delay` is a week at most, so that a typo fails.
- New question **W41**: what GitHub's list shows of a delivery lost or repeated unasked.

**Tests**

- `TestDeliveryFaults` has a subtest for each effect: what the App hears, `settled` and `next_due`, and what the deliveries API shows. For a timeout that is a 501 naming W3.
- `TestAppSurvivesDisorder` (the contract), `TestDeliveryRulesOverlap`, `TestWebhookDelay`, `TestARunWithFaultsReplays`, `TestFaultsOfARunCarriedOn` and `TestFaultsOnAWallClock` in `internal/server`; `TestReorderedTurns` and `TestScriptedOutcomes` in `internal/webhook`; `TestDelayedOnAWallClock`, `TestReorderedOnAWallClock` and `TestALoadedDrop` in `internal/twin`.

**Tests changed**: `TestConsistency` spells out the whole answer of `GET /_twin/consistency`, which now ends in `"webhook_delay":0`. In `TestCheck`, only its helper moved out, for a second test to share. `hookPayload`, the test App's view of a payload, gained a comment's body and a head's SHA. No other expectation changed.

**Agreement suite**: nothing it selects, samples or skips changed.

**For card 192**

- To swap two `synchronize`: a rule with that event and action, `"times": 1`, `reorder`, and both pushes before the `deliver`. On a wall clock the first is sent before the second push comes, so use `delay`.
- The App must take the head from the API, not from the payload, and remember only the GUIDs it finished. A payload's own head may be gone.
- A `delivery_timeout` is the App's crash as GitHub sees it, but the App did its work. A crash before it is done has to be the App's own, and either hides the page of the deliveries API that has it (W3, W20): redeliver it by its ID, from `GET /_twin/webhooks`. For a recovery by GitHub's script, use `connection_failed`.
- A dropped delivery can't be found in the deliveries API. Only a look at the open pull requests finds it.

New idea: [more that can go wrong with a delivery](../backlog/webhook-fault-extras.md).
