# 311: Runner rules, for any twin

Depends on: 297, 301

## Goal and scope

A domain like faults': `runner_scripted` and `runners_cleared`, by the harness, unstepped, under `/_twin/runners`. A rule matches waiting jobs by a name and labels, for the nth, the next N or all, and says when one starts, when it ends and with which outcome, a value the twin reads. The domain answers, for a waiting job a twin describes, what is due and when; the twin's own `Wake` makes its events.

[Seam 3](../../docs/ci-plan.md#what-would-be-one-piece-of-engine) says what is shared and what each twin supplies. A fault rule's window and hit counts are in `faultdomain` and `faultproj`, and runner rules would be their second user: share them then (card [297](../done/297-engine-takes-domains.md)).

## Context

Card E3 of [Buildkite cards](../backlog/buildkite-cards.md); the design is [the Buildkite twin](../../docs/buildkite.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] A toy twin's job is started and ended by a rule at the right seconds on each clock.
- [ ] A saved log loads to the same bytes.
- [ ] A rule that matches nothing changes nothing.
- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
