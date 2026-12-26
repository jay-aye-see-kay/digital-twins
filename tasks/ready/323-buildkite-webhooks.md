# 323: Buildkite: webhooks

Depends on: 301, 316

## Goal and scope

A webhook notification service as an event, with its events, pipelines and branches. `ping`, the four build events and the four job events, with the token or the signature header.

## Context

Card K9 of [Buildkite cards](../backlog/buildkite-cards.md); the design is [the Buildkite twin](../../docs/buildkite.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] A build of two jobs with a block between sends each event once, in the log's order.
- [ ] A signature verifies as the documentation's example does.
- [ ] A delivery that fails is recorded and not sent again.

From the review of the outbox (card 301): its `show` hides the token header, which is the raw secret.

- [ ] The answer timeout needs a value and a label.
- [ ] `Owes` reads the projection inside `Projection.Pinned`.

From the review of builds (card 307): two blocks in a row show no change of `state` to send from, and `blocked_state` can change while `state` doesn't, so comparing `state` isn't enough for once each.

- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
