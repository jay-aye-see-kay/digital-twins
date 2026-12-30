# 414: One state, checked

Depends on: 413, 417

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

We know that the twins answer as they did.

## Context

The suites are the proof; this is the random look at what they miss.

## In scope

- The same random requests to main's last build and to this one, for each twin, from the example world, with clock moves, comparing answers. Each difference is a bug, or listed for Jack.
- An adversarial read, as the reviews in `tasks/ideas/` were: refused writes that leave a trace, snapshots that miss something, two writers, slow queries.
- Sizes and times against main: lines by package, `check`, starting on the example world, a write.
- The release note, and the cards in `ready/` and `backlog/` that are no longer true.

- In the release note: every twin now needs a temporary directory that it can write to, or `--db-dir`; what 409 did to flags and paths.

## Out of scope

- The simplifications this uncovers: noted for [415](415-one-state-review.md).
- Merging to main: 415.

## Done when

- [ ] No unexplained difference.
- [ ] `mise run verify` and `mise run fidelity` pass.
