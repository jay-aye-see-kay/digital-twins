# 341: npm: dist-tags and deprecation

Depends on: 337

## Goal and scope

`PUT` and `DELETE` of a tag; the `PUT` of a packument as `npm deprecate` sends it, turned into what changed; `modified`.

## Context

Card 6 of [npm cards](../backlog/npm-cards.md); the design is [the npm twin](../../docs/npm.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] `npm dist-tag add`, `rm` and `ls`, and `npm deprecate` of a range and its undoing, work, each one event.
- [ ] A body that changes anything else than a deprecation is refused by name and records nothing.
- [ ] A 405 for a `GET` of one tag, as file 016.
- [ ] Two deprecations sent from the same packument both hold.
- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
