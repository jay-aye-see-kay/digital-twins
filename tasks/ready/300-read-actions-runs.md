# 300: A run, a job and a workflow over REST

Depends on: 296

## Goal and scope

`get-workflow-run`, `get-job-for-workflow-run` and `get-workflow`, by ID and by file name, in both versions, for each kind of viewer. Their bodies are what card 3 sends.

## Context

Card 2 of [Actions cards](../backlog/actions-cards.md); the design is [GitHub Actions](../../docs/actions.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] Each validates against both descriptions.
- [ ] A job's ID is its check run's.
- [ ] A private repository's are a 404 to who can't see it and need `actions:read` of an App.
- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
