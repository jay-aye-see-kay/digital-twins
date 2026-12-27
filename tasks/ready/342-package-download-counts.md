# 342: npm: download counts

Depends on: 337

## Goal and scope

`downloads_counted` and `tarball_downloaded`, the counts by package, version and day, and all of `api.npmjs.org`: points, ranges, bulk, by version. The story builder's shapes of a year.

## Context

Card 7 of [npm cards](../backlog/npm-cards.md); the design is [the npm twin](../../docs/npm.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] A year of a hundred packages is a hundred events, and the card states how long they take to load and how large the log is.
- [ ] For any seed, the versions' counts add up to the package's on each day, and the days' to the point's: a property test, over random runs and weights.
- [ ] Every rule of [reading them](../../docs/npm.md#reading-them) is tested at its edges on a manual clock: midnight, tomorrow, 2015-01-10, 18 months with a leap day, 128 and 129 names.
- [ ] The bodies and the 400s are those of files 022, 059 to 071, 073 to 076 and 084 to 089, in shape, and the 400s in every byte.
- [ ] A tarball downloaded today is in no answer for `last-day` until midnight, and is then 1. A saved log loads to the same bytes and counts.
- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
