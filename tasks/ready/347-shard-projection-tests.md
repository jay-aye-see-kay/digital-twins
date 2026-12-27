# 347: The projection's tests in shards

Depends on: 339

## Goal

The longest test package no longer decides how long `verify` takes, and a change to one part of the projection runs again what can see it.

## Context

`internal/projection/prproj` takes 279 s of wall time under load, the longest of all; 41% of its CPU is one test that rebuilds after every event, by design ([339](../done/339-reuse-test-results.md), [test time](../backlog/test-time-after-webhooks.md), finding 13 of [the tech health review](../ideas/tech-health-2026-12-27.md)). The agreement suite was cut in shards before ([api agreement](../../docs/api-agreement.md)).

## Done when

- [ ] The tests of `prproj` stand in packages that run side by side, none over a third of today's time, with what they share in one place; a test that belongs to no shard fails.
- [ ] The same tests run, by a comparison of their names and of the worlds and events they cover, before and after; coverage of `prproj` by its tests is no lower.
- [ ] `internal/server` likewise if its profile says so, or the Outcome says why not.
- [ ] CPU and wall time of `verify` with nothing kept, before and after, are in the Outcome.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
