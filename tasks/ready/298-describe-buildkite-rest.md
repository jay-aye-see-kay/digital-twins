# 298: Buildkite's REST API described

Depends on: none

## Goal and scope

`specs/buildkite/rest.yaml`, written from the REST pages: an operation for each documented endpoint, and schemas for what slice 1 serves, each field with its page. The generated route table, answering "not implemented". `specs/buildkite/schema.graphql` pinned by commit, if K8 allows.

## Context

Card K1 of [Buildkite cards](../backlog/buildkite-cards.md); the design is [the Buildkite twin](../../docs/buildkite.md), its decisions accepted. K8 there is the licence of the schema: read it, and pin the schema only if it allows. Needs no account.

## Done when

- [ ] Every endpoint of the pages read has a route.
- [ ] A test names a documented endpoint that has none.
- [ ] The description validates.
- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
