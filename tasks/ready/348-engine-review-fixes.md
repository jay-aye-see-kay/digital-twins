# 348: What the review of the engine found

Depends on: 334, 339, 343

## Goal

A twin that runs for weeks doesn't grow for what nobody can read, no request stops it for good, and a failing test is never kept as passed.

## Context

[The review](../ideas/engine-review-2026-12-27.md), all seven findings, each with its reproduction and a fix.

## Done when

- [ ] 4: `scripts/suite` keeps a package by what `go test` says of it and not by what its tests print; the review's module is a test.
- [ ] 1: the events feed keeps what some feed can still show and no more; every feed answers as before, by a comparison over random worlds, and 20,000 comments cost what the review measured without it.
- [ ] 2: a webhook over GitHub's documented limit is refused with its words (the page read), and no number of webhooks or Apps breaks a twin; Buildkite's and npm's likewise.
- [ ] 3: a panic under the lock ends as a broken twin that says so, whose status and log can be read, in a projection's tick and in a domain; nothing waits for ever.
- [ ] 5, 6 and 7: fixed, or left with the reason in the Outcome, measured.
- [ ] The docs and `docs/releases/v0.0.9.md` say what a user sees change. `mise run verify`, `gen:check` and `contracts` pass; `mise run fidelity` 0 unexplained, no recording changed. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
