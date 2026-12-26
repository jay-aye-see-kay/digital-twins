# 325: Job tokens for Actions

Depends on: 300, 317

## Goal and scope

A token of the Actions App for one job, with its permissions; that what it does starts no runs, once 11 is there; packages' `GITHUB_TOKEN` line.

What a token does starts no runs: card 324 is being built beside this one, so leave the mark that it reads (who caused an event, and with what kind of token) and agree on it.

## Context

Card 16 of [Actions cards](../backlog/actions-cards.md); the design is [GitHub Actions](../../docs/actions.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
