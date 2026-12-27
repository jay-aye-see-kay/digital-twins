# 345: What the review of Actions found, first half

Depends on: 338, 343

## Goal

No check counts for a merge that wouldn't on GitHub, a loaded world works as the one that was saved, and no popular workflow makes a page of runs unreadable.

## Context

[The review](../ideas/actions-review-2026-12-27.md), findings 1, 2, 4, 9, 10 and 12, each with its reproduction. 1 and 2 must be in v0.0.9.

## Done when

- [ ] 1: a check run made with a job's token doesn't meet a required check once its workflow has a newer run on the commit, nor in a dispatched run's suite, in the domain, the projection and every reader of what is required; the review's reproduction is a test over HTTP. Other ways for an older or foreign check to count are looked for: another App's, a status, a suite of a deleted run, a re-run's earlier attempt, a merge group's.
- [ ] 2: tokens, IDs and secrets that the twin draws are never drawn again after a load, in any of the three twins; a test mints after each load in every random world.
- [ ] 4: a job whose matrix or labels were never expanded is listed, with what GitHub is believed to say.
- [ ] 9: a standing dismissal of missing runs, by repository and reason or file, told as an event, that ends when asked.
- [ ] 10: deliveries that are withheld say why in a form a test can filter by, and each of those that ordinary workflows meet has a believed answer or stays withheld with its reason in the design.
- [ ] 12: a loaded log's clock goes on from where the saved twin's was, or the docs say it doesn't beside "replays exactly".
- [ ] `docs/actions.md`, `docs/checks.md` and `docs/releases/v0.0.9.md` say what changed. `mise run verify`, `gen:check` and `contracts` pass; `mise run fidelity` 0 unexplained, no recording changed. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
