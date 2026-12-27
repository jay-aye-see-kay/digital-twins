# 341: npm: dist-tags and deprecation

Depends on: 337

## Goal and scope

`PUT` and `DELETE` of a tag; the `PUT` of a packument as `npm deprecate` sends it, turned into what changed; `modified`.

## Context

Card 6 of [npm cards](../backlog/npm-cards.md); the design is [the npm twin](../../docs/npm.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [x] `npm dist-tag add`, `rm` and `ls`, and `npm deprecate` of a range and its undoing, work, each one event.
- [x] A body that changes anything else than a deprecation is refused by name and records nothing.
- [x] A 405 for a `GET` of one tag, as file 016.
- [x] Of two deprecations sent from the same packument, the first holds. The second is refused as npm refuses it, a 400 `deprecations must be strings`, records nothing, and holds once it is sent from a packument read again.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**A CI job can move a dist-tag and deprecate a version against the twin**, with npm's own client or over HTTP. How, and how sure each rule is: [dist-tags](../../docs/npm.md#dist-tags) and [deprecating](../../docs/npm.md#deprecating).

**One condition was changed, with the main session's word**: it was "Two deprecations sent from the same packument both hold". npm doesn't do that. Five reports from 2020 to 2026, one with the request taken apart ([npm/cli#9803](https://github.com/npm/cli/issues/9803)), have a 400 `{"success":false,"error":"deprecations must be strings"}` for a packument that has no text for a version that is deprecated by now. The registry of before 2020 took the second and lost the first. The design had guessed that both succeed; what npm does decides.

**The conditions, by test**

- `TestConsumerMovesTagsAndDeprecates` is npm 11.19.1: `dist-tag add`, `rm` and `ls`, `deprecate` of a range, of one version and of all, `deprecate ""` and `undeprecate`, each one event with what it says; and npm's own words for what is refused.
- `TestAPackumentThatChangesMore` has 24 ways to change or spoil what is sent back, each with the `_rev` of now and an old one, and none recorded that isn't a deprecation.
- `TestDeprecatingFromAnOldPackument` is the condition that was changed, and `TestAReleaseWhileDeprecating` a version published, a tag moved and a member added between the reading and the writing.
- `TestAnswersAsNpmWasSeenTo` has file 016 now, and `TestPackagesAsNpmWasSeenToHaveThem` the `deprecated` of file 028 in its place, which was on the list of differences.
- `TestWhoChangesAPackage` and `TestWhatATokenChanges` are the matrix: every place of a user, and sessions and granular tokens of each kind under each two-factor setting.
- `TestWhatAChangeMoves` holds `modified`, `_rev`, both `ETag`s and `Last-Modified`.
- `TestRandomChangesAreKeptRight` makes 60 random writes over each of six seeds, some from packuments read long before, holds each against a plain model of the rules, and the kept packument against one made anew from the log, to the byte.

**What was found, that the design didn't have**

- npm's old registry is public, `npm/npm-registry-couchapp`: a new source, **[S]**, for what no page says. It has the words of three refusals, the answer of a tag, that a stale `_rev` is no conflict ("no 409 PUTGETPUT dance"), and that a deprecation moves `modified` and a tag didn't.
- **A deprecation that says nothing new is a 422**, `Unprocessable Entity`. Six reports have the 422 and none knows why. In those that say enough, no version was in the range (npm's client of the time sent the packument all the same), or it was deprecated with that already. That this is the cause is my inference (Q32).
- With `auth-only`, a tag or a deprecation needs no code: the design's table had no setting in it.

**Decisions**

- `versions_deprecated` has a map, `{"1.0.0":"Use 2.x"}`, where the design had a list and one message: a packument read before a text was changed puts the old one back beside the new, in one request, which has to be one event.
- **The `_rev` tells age from intent.** With the one there is now, any difference in the packument is a change, and refused by name. With an old one, tags, times and missing versions are left as they are.
- A tag that is there already, or gone already, is a success and no event. npm's client doesn't ask then.
- `latest` taken off, and a tag on a version that isn't there, are 400s with the old registry's words. The 400 is reported for the first, without words.
- `modified` moves with a tag, as the design had it, though the old registry's didn't (Q5).
- A `_rev`'s hash is of the change and no longer of the event's sequence number, so that an event of another package's, or a download of card 342's, moves none. The `_rev`s of a log saved before this card are others now; no release has the twin.
- A packument sent back may be 256 MiB. What a publish has beside its tarball is still held to 4 MiB.

**Measured**, on 1,000 versions and 20 MB, two cores of a machine with three times its load (`BenchmarkPackument`, client included): a tag moved and the new `ETag` 45 ms, one version deprecated 0.6 s, all of them 1.1 s. Most of it is reading the 20 MB; what holds the twin is under half.

**For later cards**

- npm 8 (a year end to end): `story` has `Tag`, `Untag` and `Deprecate`.
- npm 10: an exchanged token that `manageDistTags` lets in goes through `enter(r, changing)`, in `publish.go`; it may not deprecate, which `changing` doesn't tell apart yet.
- npm 12: a package that is deprecated whole is one with no version whose text is missing.
- npm 13: the packument with new maintainers comes at `/-rev/`, and `document.changedAround` finds what differs. The old registry took maintainers only with the last `_rev`.
- npm 14: `enter` is still the one place that looks at a code.
- npm 16: a version that was unpublished since a packument was read is "a version that isn't there" in it, a 501 now.
- npm 17, consistency: `write=true` from an old copy, without the last `deprecated` (Q33): it makes `npm deprecate` fail twice in a row, as reported since 2020, and is what a consumer would most want to try. Faults: the 409 `Failed to save packument…` of two writes at once (Q36).

**For a capture**, the weakest that a consumer depends on: when the 422 comes; the words of the two 400s of tags, and the status of a success; whether `write=true` has `deprecated`.

**Network**: clones of npm's `cli`, `documentation`, `registry` and `npm-registry-couchapp`; issues of npm's repositories on GitHub, as nobody; `gen:specs`. Nothing of `registry.npmjs.org` or `api.npmjs.org`.

`mise run verify` and `gen:check` exit 0, and `contracts` 254 of 254. The race detector passed on npm's server, registry, domain, twin and command. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained), unmoved; no recording changed. Nothing changes what the agreement suite selects, samples or skips, and no mutants were run. Nothing of v0.0.8 stops loading, as it had no such twin, so `v0.0.9.md` has nothing of this.

### With card 342

Merged with main once 342 was there. A version in the domain has when it was published, which 342's `Published` gives, beside its deprecation. `story.Downloads` follows a `latest` that a dist-tag moved, and [npm cards](../backlog/npm-cards.md) has the condition as npm has it. `TestRandomChangesAreKeptRight` now has downloads among its writes, some by the address that `latest` gives and some told, and holds together the kept packument, a twin made anew, a plain model, the counts by version and by day, and what the domain goes by; no download moves a `_rev` or an `ETag`. `TestDownloadsFollowTags` does the same for a story's year, over random moves of `latest`.
