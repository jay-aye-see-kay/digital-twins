# 151: Seed independent App writers

Depends on: 150

## Goal

Exercise realistic installation identities and permission boundaries entirely offline.

## Context

Reuse [App events](../../docs/server.md), [base world](../../docs/base-world.md) and the CI App precedent in [140](140-check-runs-rest.md).

No test org needed. Follow the [App writer evidence boundaries](../backlog/app-writer-live-evidence.md); use synthetic fixtures, not private data. Keep documented or inferred rules distinct from recordings.

## In scope

- Build reusable test fixtures with a PR writer (contents read, pull requests write, checks write), a second App and a read-only control. Cover selected repositories, another installation of the same App, and a narrower token. Avoid changing base-world IDs or recordings.
- Seed a human-authored PR with a real diff, an unrelated private repo, human reviewers with distinct relationships and synthetic App keys. Use the twin’s normal token issuance path for the consumer fixture.

## Out of scope

Live credentials, production data, human impersonation or enabling new write paths.

## Done when

- [x] Fresh and narrowed tokens preserve bot identity but have distinct effective grants; the second App has a different actor.
- [x] A repeatable test demonstrates allowed reads, denied out-of-reach reads and an existing App check write. Replay preserves identities and event order.

## Outcome

A story, `app-writers`, layered on the base world, and `internal/github/apptest`, which makes its Apps' tokens by exchanging a JWT. [Base world: App writers](../../docs/base-world.md#app-writers) has the cast and how to use them. No write was enabled, and the base seed, the other stories' seeds and the recordings are unchanged.

- **Apps.** `gate` is the pull request writer. `critic` has its grants, `mender` adds `contents:write`, and `watcher` only reads. All are installed on `acme/shop` and `acme/api` only; `gate` is public and installed on `globex` too.
- **Tests.** `TestAppWriterReach` and `TestAppWriterReachGraphQL` try check runs from each token, repository and installation, and the refusals append nothing. `TestAppWriterGrants` pins what sets the Apps apart. `TestAppWriterIdentities` does the reads, a second token, a narrowed one, the second App and a replay over the public server. `TestAppWritersPeople` pins the people and the diff.

Decisions: the tokens aren't in the seed, so none skips the twin's issuance. The story appends `app_registered` itself, because the builder has no step for a public App and one caller doesn't justify it. `TestAppWriterIdentities` isn't a registered contract: 158 registers the whole workflow.

Not in the fixture, for the cards that need it: a review rule or a standing verdict (156), a team asked to review (155, 157), a locked conversation (154), and a pull request a bot opened (155's own-pull-request refusal). Every refusal here is believed, none recorded. Agreement suite selection, sampling and skipping are unchanged.

`mise run verify` and `mise run contracts` (51 of 51) passed; offline `mise run fidelity` reported 0 unexplained differences.
