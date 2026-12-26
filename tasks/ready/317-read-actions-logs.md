# 317: Actions: a runner end to end, and logs

Depends on: 304, 305, 308

## Goal and scope

Handed in through the control plane, kept as blobs; the five operations with links that expire; `enable_debug_logging`.

With it, card 5 of the list: a small program in a test that hears `workflow_job` `queued`, takes the jobs with its labels, and reports steps and outcomes, here with their logs; a pull request with required checks merges on them. Links expire as the registries' do.

## Context

Card 15 of [Actions cards](../backlog/actions-cards.md); the design is [GitHub Actions](../../docs/actions.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
