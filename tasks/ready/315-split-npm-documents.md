# 315: npm's documents apart from GitHub's packages

Depends on: 312

## Goal and scope

`internal/npmdoc`, by [the design's table](../../docs/npm.md#what-moves-out-of-githubs-registry): the grammars, `Dist`, the reader of a manifest and of a publish's stream, the packument's pieces, the builder of tarballs, `npmtest`. The shared half gives a reason; GitHub's words, K numbers included, stay in GitHub's packages. A lint rule: it imports no twin.

Files it is likely to touch: `pkgdomain/npm.go`, `pkgdomain/pkgnpm`, `registry/npm/{body,packument}.go`, `registry/npm/npmtest`, `pkgproj/apply_npm.go`, `.golangci.yml`, `docs/packages.md`, `docs/tools-and-shipping.md`.

## Context

Card 1 of [npm cards](../backlog/npm-cards.md); the design is [the npm twin](../../docs/npm.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] Every npm test of GitHub's passes, and none expects anything else.
- [ ] A throwaway comparison of every answer of GitHub's npm registry over its stories, before and after, is the same byte for byte, the 501s' words among it.
- [ ] The reader takes a second attachment and gives it, and GitHub's twin still refuses that in the same words.
- [ ] A publish of an unscoped name is read.
- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
