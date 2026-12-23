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

- [ ] Each effect has a test over the public server that asserts the consumer's outcome, `settled` and `next_due`, and what the deliveries API shows.
- [ ] A saved run with every effect replays to the same list, counts included, calling nobody; run again from its seed with the same consumer it gives the same log.
- [ ] Overlapping rules: every match counts, the oldest fires, as for API calls.
- [ ] A contract: a duplicate and a reversed pair of `synchronize` leave an idempotent consumer with the right head.
- [ ] `docs/webhooks.md`'s section, and one row each in faults and consistency linking to it.
- [ ] `mise run verify` passes and `mise run fidelity` has 0 unexplained.

Parallel: with 187 or 191.
