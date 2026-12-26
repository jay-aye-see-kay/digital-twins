# 326: npm's API described, and a route for every endpoint

Depends on: 312, 321

## Goal and scope

`specs/npm`: npm's description as its page has it, pinned by the page's hash, with the [terms](../../docs/npm.md#the-description) and the MIT text; and a file of ours for what it lacks, each member naming its source or its evidence file. The generated route table for both origins, answering "not implemented". A refresh script that says what the page changed.

## Context

Card 3 of [npm cards](../backlog/npm-cards.md); the design is [the npm twin](../../docs/npm.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] Every endpoint of the description, and every one npm's client asks for, has a route or a line that says why not.
- [ ] Both files validate, and where ours differs from npm's it says what was observed.
- [ ] A test holds each answer in the evidence against the description of its endpoint.
- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
