# 344: npm: a package's year, end to end, and shipping the twin

Depends on: 341, 342

## Goal and scope

A small seed worth looking at: an organisation, a few packages with a year of releases, tags, one deprecated, and their downloads. A backend and a dashboard in a test, over HTTP alone: publish from CI, see the new version by polling with an `ETag`, tag it, deprecate the old one, draw the year and last week by version. The [contracts](../../docs/contracts.md). What shipping the binary takes, or a card for it.

It ships in v0.0.9, beside the other two: `scripts/release/twins.txt` and what [319](../done/319-ship-buildkite-twin.md) found.

## Context

Card 8 of [npm cards](../backlog/npm-cards.md); the design is [the npm twin](../../docs/npm.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] The workflow runs with outbound access forbidden.
- [ ] Following each address an answer has stays on the twin.
- [ ] The README says how to run it.
- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
