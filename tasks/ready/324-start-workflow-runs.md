# 324: Runs start from pushes and pull requests

Depends on: 308, 310, 314, 320

## Goal and scope

The follow-up that starts runs for `push`, `pull_request` and `merge_group`, with filters and `[skip ci]`. The harness's switch. `GET /_twin/actions` and the lists' refusal for a run that couldn't be made.

On by default, as on GitHub (the owner's decision): a pushed workflow that nobody reports on stays queued. The harness's switch is for a repository or the whole twin.

## Context

Card 11 of [Actions cards](../backlog/actions-cards.md); the design is [GitHub Actions](../../docs/actions.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] Pushing a workflow to a pull request's head by git starts its runs with no other help, and card 5's runner finishes them.
- [ ] A merge queue lands on a workflow's checks.
- [ ] No existing story changes by accident.
- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
