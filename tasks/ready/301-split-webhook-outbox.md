# 301: The outbox apart from GitHub's payloads

Depends on: 297

## Goal and scope

`Outbox`, `Sender`, the attempt's event, faults on a delivery, and `/_twin/webhooks` with its `deliver` and `wait`, behind an interface a twin implements: which events owe which calls, to where, with what bytes and headers, and what a failure leads to. GitHub's families and catalogue are its implementation.

Files it is likely to touch: `internal/webhook`, `internal/twin/deliver.go`, `docs/webhooks.md`.

The engine's seam for it is `Config.Around`, `Config.Admit` and `Held` (card [297](../done/297-engine-takes-domains.md)).

## Context

Card E2 of [Buildkite cards](../backlog/buildkite-cards.md); the design is [the Buildkite twin](../../docs/buildkite.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] Every webhook test passes unchanged.
- [ ] A toy rule in a test owes a call with its own signature header, and its attempt is recorded and replayed.
- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
