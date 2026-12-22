# 161: Agreement entities name their shard

Depends on: 160

## Goal

Adding an entity to the agreement suite touches the file the entity is in, and nothing central.

## Context

A new entity needs its list added to `allEntities` (`registry.go`), its name in `shards.go`, and often a line in `coverage_test.go` ([agreement tests](../../docs/api-agreement.md)). `shards.go` was touched by 23 of 71 feature commits.

## In scope

- Each entity says which shard it runs in. The shards keep their names, packages and measured costs.
- A new file of entities adds one line to `allEntities` at most; a new entity in an existing file adds none.
- Reasons an operation is not compared sit in a list per domain instead of one central list, if that can be done without weakening the coverage tests.
- `TestEveryEntityIsInOneShard` keeps failing on an entity with no shard, an unknown shard, and a shard without a package.

## Out of scope

Dealing the shards again; changing what is selected, sampled or skipped.

## Done when

- [ ] Every shard runs exactly the entities, in the same order, that it ran before, shown by a comparison with the code before the card.
- [ ] The mutation harness still finds what it patches and runs (its tests pass; the gate itself isn't run for this card).
- [ ] `mise run verify` passes.
