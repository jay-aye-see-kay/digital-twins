# 415: One state, reviewed and made nice

Depends on: 414

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

The code is in a really good state, and `one-state` merges to main.

## Context

Jack, 2026-12-30: once all cards are done, one agent on Fable (`claude-fable-5-2`) reviews, and another looks for opportunities. Add cards as needed for what they find.

## In scope

- **A review**, by an agent that wrote none of it: is it right, is it simple, does `docs/one-state.md` hold, what is left of two copies or of the log. It reports, and changes nothing.
- **Opportunities**, by another, at the same time: what the one state makes possible to delete, merge, rename or speed up. Each with what it gains and costs.
- The orchestrator picks: a card for each that makes the code simpler or mends a mistake, done before the merge. The rest is dropped, or a backlog note if somebody would miss it.
- Then the merge to main.

- To ask, from the cards:
  - A write of several refs at once is a write for each, and a table (`refs_writes`) says which belong together (401). One write of several would be simpler.
  - `owed` finds a write by its content (396).
  - `members` of `PUT orgs/{login}` in GitHub's twin, as Buildkite's and npm's have: to join takes two calls of the API, an invitation and its acceptance (411). Jack to say.
  - Buildkite's `create-cluster` and `update-cluster` over REST take some 45 lines, and then `clusters` can leave `PUT orgs` (412).
  - `--example-world` listens after 0.46 s for main's 0.25: a snapshot in the binary, or nothing (413).
  - The tests' time: `go test ./...` against main's 343 s, `prdomain` first (416, 413).
  - Whether `--db-in-memory` is worth keeping, and whether `reuse.go`, some 300 lines for tests alone, still pays (410).
  - What the packages and names should be, now that a domain is `internal/eventlog/<x>domain` and `internal/projection/<x>proj` (408 proposes).

## Out of scope

- New features, and anything that changes an API's answer without Jack.

## Done when

- [ ] Every finding is mended, carded or dropped with a reason.
- [ ] `mise run verify` and `mise run fidelity` pass, `one-state` is merged, and the milestone is marked done.
