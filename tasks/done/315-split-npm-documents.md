# 315: npm's documents apart from GitHub's packages

Depends on: 312

## Goal and scope

`internal/npmdoc`, by [the design's table](../../docs/npm.md#what-moves-out-of-githubs-registry): the grammars, `Dist`, the reader of a manifest and of a publish's stream, the packument's pieces, the builder of tarballs, `npmtest`. The shared half gives a reason; GitHub's words, K numbers included, stay in GitHub's packages. A lint rule: it imports no twin.

Files it is likely to touch: `pkgdomain/npm.go`, `pkgdomain/pkgnpm`, `registry/npm/{body,packument}.go`, `registry/npm/npmtest`, `pkgproj/apply_npm.go`, `.golangci.yml`, `docs/packages.md`, `docs/tools-and-shipping.md`.

## Context

Card 1 of [npm cards](../backlog/npm-cards.md); the design is [the npm twin](../../docs/npm.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [x] Every npm test of GitHub's passes, and none expects anything else.
- [x] A throwaway comparison of every answer of GitHub's npm registry over its stories, before and after, is the same byte for byte, the 501s' words among it.
- [x] The reader takes a second attachment and gives it, and GitHub's twin still refuses that in the same words.
- [x] A publish of an unscoped name is read.
- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**`internal/npmdoc` is what npm's protocol says, and GitHub's registry stands on it.** What it has, and what stayed GitHub's, is in [the design](../../docs/npm.md#npms-documents).

**The fifth box isn't ticked**: this machine had no network, so no page was read again. What was read instead is the code of the pinned npm 11.19.1 (`libnpmpublish`, `validate-npm-package-name`, `node-semver`), and the design's labels of what the card touches follow that and the public evidence. It corrected one rule: only a name with no scope is refused a leading `-` or `_`. It added one: the provenance beside a tarball is text, not base64, which the client names `.sigstore`; that npm's registry goes by the name is believed.

**Held byte for byte.** A throwaway test (not committed), written before anything moved, asked GitHub's registry and its log 127,900 things and wrote down each answer with its headers, how many events and files there were, and each world's saved log, 45 MB:

- every story, by every caller, method, path and `Accept`;
- npm's own publish cut short, failing, and with a character removed, replaced or added at each of its places;
- each value of a publish and of its event, replaced by 18 others, removed, repeated or renamed;
- grammars, repositories, second attachments, the limits of size, and packuments of manifests with every member they show.

Two runs before the change were the same, and so is the one after it. It found one slip on the way: a manifest with no `name` is said to have the name `null`, which came from how Go prints a missing value and is now written out.

**Decisions**

- Reasons are values and not errors, as [the steps reader's](../../internal/buildkite/steps/refusal.go) are, with a type for each thing read. So the linter names a reason that a twin's `switch` lacks, which was tried.
- The reader leaves attachments uncommitted, and the twin commits those it takes. GitHub's allows one, so a second is refused as its data begins, as before: what follows it isn't read.
- A manifest is read a member at a time, so that npm's twin needn't refuse what GitHub's does (K37).
- `ForInstall` leaves out `directories` and `_hasShrinkwrap`, as npm was seen to, and GitHub's twin names them.
- `pkgnpm` keeps its names for a field and a file, so stories and tests didn't change.

**Tests.** No expectation of GitHub's changed. Tests call `npmdoc.NewDistHash` where they called `pkgdomain`'s, `npmtest.New` is told the scope `@acme`, and `TestValidDistTag` moved with its code, with the same table. New: the grammars, the reasons, a body with two attachments, a packument's pieces, and the real `npm` publishing a package with no scope. The grammars were also compared once with npm's own code, on about 4,000 made-up texts, and agree but for the names of node's modules, which were left out.

**The race detector** found no race in the four packages. `TestLargePublishByRoute`, which bounds what is allocated, fails under it, as it does without this card.

**No saved log or seed stops loading**, so `v0.0.9.md` has nothing of this. Nothing changes what the agreement suite selects, samples or skips. No mutants were run.

**For later cards**

- npm 2: `registry.go` wasn't touched. Its lint rule for three twins should let each import `internal/npmdoc`: Buildkite's rule doesn't.
- npm 5: `Limits{Attachments: 1}` until provenance is taken, then 2 with `Text: Provenance`. `Attachment.Length` of a bundle is JavaScript's count, not bytes. A publish has `Member` for its name, versions and tags; that there is one version is each twin's to check.
- npm 5: whether npm refuses a new package named like a module of node's isn't known; `ParseName` takes one.

`mise run verify` exit 0. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained), unmoved; no recording changed.
