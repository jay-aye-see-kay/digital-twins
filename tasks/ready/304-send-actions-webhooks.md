# 304: The webhooks of workflow runs and jobs

Depends on: 300, 301

## Goal and scope

`workflow_run` and `workflow_job`, their rows in `WebhookEvents`, order and senders, to Apps and to repositories' and organisations' own webhooks.

## Context

Card 3 of [Actions cards](../backlog/actions-cards.md); the design is [GitHub Actions](../../docs/actions.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] Every payload passes GitHub's schemas.
- [ ] A run of two jobs in a chain sends one `requested`, one `in_progress` and one `completed`, and each job its three.
- [ ] The backlog note on webhooks loses its line.
- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
