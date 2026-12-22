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

- [x] Every shard runs exactly the entities, in the same order, that it ran before, shown by a comparison with the code before the card.
- [x] The mutation harness still finds what it patches and runs (its tests pass; the gate itself isn't run for this card).
- [x] `mise run verify` passes.

## Outcome

**An entity names its shard**: `entity.shard`, beside its name, is one of the constants in [shards.go](../../internal/github/agreement/shards.go) (`shardOrg` to `shardStars`), for example `name: "issue assignees", shard: shardIssues, ops: ...`. Entities made by a helper get it from the helper (`linkEntity`, `viewerCheck`) or beside their `ops` (`pullChild`'s). It is said per entity, not defaulted per list, because several lists span shards (the pull request's entities are in seven), and an empty shard must fail, not inherit. What was known of each shard, its measured cost and why its entities are together, is now the comment on its constant.

- `allEntities` is one list a line, in the same order; only a new file of entities adds one. A shard still runs its entities in that order, never in `shards.go`'s, so the order couldn't change with where the shard is said.
- `TestEveryEntityIsInOneShard` fails on an entity with no shard, an unknown shard, a name used twice, a shard without its package and a package without its shard, as before, and now on a shard with no entity. Each was tried.
- **The reasons nothing is compared** are a list per domain, `coverage_<domain>_test.go` for org, issue, git, pull and check, which `coverage_test.go` puts together. The coverage tests check the same whole lists. As a stale line is harder to see across five files, `checkReasons` now fails on a reason for what is compared (before, REST's only), for what isn't served, and on a second reason for one name. It found one stale line, `OrganizationInvitation.id`, which the team invitations entity compares: removed.

So a new entity in an existing file touches that file. It also touches what it needs of the shared model: new columns, a new kind of subject in `readCast`. An operation or field that can't be compared touches its domain's reasons.

**Equivalence**, against the code before the card:

- A dump of every shard's entities in order, with each one's operations, columns, REST-only keys, variants and declared differences, and of `allEntities`' order and every reason, is identical but for the line removed.
- Every shard was run in full with `-agreement.cells` before and after: the 223,654 cells are the same records, down to each one's request count, whether `check` skips it and how many reads it answers from the record. So what the suite selects, samples and skips is unchanged, and this card gives the mutation gate nothing new to score.
- The mutation harness runs `./internal/github/agreement/...`, so it finds the shards by their packages, which didn't move; no mutant patches a file of the suite.

**Not done**: dealing the shards again. `teams`, `social` and `checks` have never been measured, and several others grew after they were.
