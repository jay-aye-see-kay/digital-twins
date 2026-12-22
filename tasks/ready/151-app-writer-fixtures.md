# 151: Seed independent App writers

Depends on: 150

## Goal

Exercise realistic installation identities and permission boundaries entirely offline.

## Context

Reuse [App events](../../docs/server.md), [base world](../../docs/base-world.md) and the CI App precedent in [140](../done/140-check-runs-rest.md).

No test org needed. Follow the [App writer evidence boundaries](../backlog/app-writer-live-evidence.md); use synthetic fixtures, not private data. Keep documented or inferred rules distinct from recordings.

## In scope

- Build reusable test fixtures with a PR writer (contents read, pull requests write, checks write), a second App and a read-only control. Cover selected repositories, another installation of the same App, and a narrower token. Avoid changing base-world IDs or recordings.
- Seed a human-authored PR with a real diff, an unrelated private repo, human reviewers with distinct relationships and synthetic App keys. Use the twin’s normal token issuance path for the consumer fixture.

## Out of scope

Live credentials, production data, human impersonation or enabling new write paths.

## Done when

- [ ] Fresh and narrowed tokens preserve bot identity but have distinct effective grants; the second App has a different actor.
- [ ] A repeatable test demonstrates allowed reads, denied out-of-reach reads and an existing App check write. Replay preserves identities and event order.
