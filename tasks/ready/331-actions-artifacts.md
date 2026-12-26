# 331: Actions: artifacts

Depends on: 305, 317, 321

## Goal and scope

The five operations, expiry on the clock, an upload through the control plane.

## Context

Card 17 of [Actions cards](../backlog/actions-cards.md); the design is [GitHub Actions](../../docs/actions.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] A run's and a repository's lists are of the artifacts jobs left, newest first, with `name`, `direction` (a run's) and pages; one is read by its ID; each has its digest, size, times and `workflow_run`. The always empty list of card 305 is gone.
- [ ] A harness gives one in one call: in a job's report by its files or as a zip, by digest for a large one, and `POST /_twin/actions/artifacts` with the zip as its body. What isn't an artifact (a name twice in an attempt, what isn't a zip, too many days) is refused before anything is recorded.
- [ ] A download is a 302 to a link that needs no credential and ends after a minute on the twin's clock, answered while the twin is unlocked; the bytes have the digest the API says, before and after a replay.
- [ ] After its retention days on the clock an artifact is listed as expired and its download is a 410. Deleted, or with its run deleted, it is a 404.
- [ ] A re-run keeps the artifacts of the attempts before, and may leave one of the same name.
- [ ] Who may list, read, download and delete is tested for people, scopes, Apps and nobody.
- [ ] `gh run download` and `gh run view` work against the twin, and a test reads test reports from artifacts as an analytics backend does.
- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
