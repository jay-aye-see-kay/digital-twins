# 342: npm: download counts

Depends on: 337

## Goal and scope

`downloads_counted` and `tarball_downloaded`, the counts by package, version and day, and all of `api.npmjs.org`: points, ranges, bulk, by version. The story builder's shapes of a year.

## Context

Card 7 of [npm cards](../backlog/npm-cards.md); the design is [the npm twin](../../docs/npm.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [x] A year of a hundred packages is a hundred events, and the card states how long they take to load and how large the log is.
- [x] For any seed, the versions' counts add up to the package's on each day, and the days' to the point's: a property test, over random runs and weights.
- [x] Every rule of [reading them](../../docs/npm.md#reading-them) is tested at its edges on a manual clock: midnight, tomorrow, 2015-01-10, 18 months with a leap day, 128 and 129 names.
- [x] The bodies and the 400s are those of files 022, 059 to 071, 073 to 076 and 084 to 089, in shape, and the 400s in every byte.
- [x] A tarball downloaded today is in no answer for `last-day` until midnight, and is then 1. A saved log loads to the same bytes and counts.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**The twin counts downloads, and serves all of `api.npmjs.org`**: points and ranges over each period, of one package, several, or all of npm, and the last week by version. What it does and how sure each rule is: [download counts](../../docs/npm.md#download-counts).

**The conditions, by test**

- `TestCountsAsNpmWasSeenToHaveThem` tells the twin the evidence's own numbers and asks the 24 requests it has of this origin, at the times they were made. Each answer is npm's to the byte, headers and `Content-Length` too. What the capture cut out of a long list is told as a sum, so of files 068 and 086 the length isn't compared, and of 086 there are 7 versions for 122.
- `TestPeriods` has the edges, a second before midnight and at it, and which are refused; `TestSeveralPackages` 128 and 129 names, 365 and 366 days; `TestVersionsAddUp` the property, over 12 worlds of 20 days with tarballs fetched as they go; `TestATarballIsADownload` what counts and when, and that a saved log loads and saves alike; `TestADownloadMovesNoOtherAnswer`.
- `TestConsumerChartsDownloads`, a contract, is a dashboard, and npm's own client whose `npm pack` is 1 a day later.
- The page [R1] was read again: its clone is at the commit the design names. Nothing of v0.0.8 stops loading, as it had no such twin, so `v0.0.9.md` has nothing of this.

**Measured** (`BenchmarkCounts`, over loopback, two cores of a machine that was busy with other cards): a hundred packages with a year each.

|  |  |
| --- | --- |
| The log | 531 KB, of which 199 KB are the 100 events of downloads; most of the rest is tarballs |
| Loading it into a twin | 29 ms, which without the downloads was no faster |
| A point of a year; a range of one | 0.11 ms; 0.23 ms |
| A hundred ranges of a year, one by one; in one request | 41 ms; 30 ms |
| A week's points of a hundred, in one request | 4.5 ms |
| A year of all of npm, by day | 1.2 ms |
| The last week by version | 0.13 ms |
| A tarball, counted | 0.43 ms |

**Decisions**

- **A run is kept as it was told, a row for a year**, and shared out among versions only for who asks by version. That is why a load costs nothing to speak of and why there is no table of days.
- **When a day lands can be set**, `consistency_set` with `downloads_delay`, though the design left consistency settings to npm 17: "yesterday isn't there yet" is what the page warns of and what breaks a dashboard. It is an event with room for the other settings, with no endpoint of its own yet.
- **What nobody has seen is a 501**: a period that is all before 2015-01-10 or all after tomorrow.
- **A restricted package isn't there, for its owner too**, as the API asks nobody who they are. The total has it.
- **A new package is there with 0.** What people reported of npm says so, from 2018 (Q42).
- **A day before a version was published may be in its run, if it has none**, so a year can begin before the package did.
- **`_rev` is no longer made from an event's sequence number**: a download that is counted takes one, and would have changed the revision of every later publish. The design said that a read changes no other answer, and it wasn't so.
- The words of refusals that were seen of a point and not of a range, or the other way, are taken for both, and `ours.yaml` says believed.

**Found in the issues of npm's website**, which the design hadn't read: days that are 0 for every package while npm's counting was broken, days lost for good, mirrors that give a new package hundreds on its first day. The twin invents none; a harness can tell them.

**For later cards**

- npm 6 (341): a moved `latest` has to be known to `latestOn` in `internal/npm/story/downloads.go`, which walks publishes alone. Whoever merges second adds it, and to `TestAPackageRenamedOrDeprecated` a deprecation made by its own event: it has one that was published so. Its events are `DistTagSet` and `DistTagRemoved`. `rev` is hashed alike in both cards, by agreement: the old one, the package, the number of the change, the event's type and its time. Its struct for a version, with `at`, takes the place of the times in `pkgdomain`'s `versions`; `Published` stays.
- npm 8: the numbers for its seed are `World.Downloads` with a `Shape`.
- npm 12 and 16: `countproj.Reader` has `Days`, `AllDays` and `Versions`, which give what was told, days ahead too: ask up to `countdomain.Landed`. 300 downloads in a week is one such sum.
- npm 16: `pkgdomain.Published` is what a run is held against. A version that is gone has to stay in `versions`, or be kept elsewhere, as its counts name it; and a run for days after it went is to be refused, which nothing does yet.
- npm 17: `consistency_set` is in `countdomain` and holds one setting. Move it to a domain of its own, with the others.

**For a capture**, which needs no account: two requests an hour past midnight UTC on one night (Q8); a period wholly in the future, one before 2015, and one of a date twice (Q40, Q41); and a package on the day it is published (Q42). It is a card's leave to give: none was asked here.

**Network**: a clone of `npm/registry`, issues and pull requests of `npm/registry`, `npm/documentation`, `npm/cli` and `npm/www` over GitHub's API, and `gen:specs`. Nothing of `registry.npmjs.org` or `api.npmjs.org`. The page's own link to npm's old blog, which says what a download is, wasn't followed: it is neither documentation nor a repository, so Q7 rests on memory.

`mise run verify` and `gen:check` exit 0, and `contracts` 253 of 253. The race detector passed on npm's server, registry, twin and command. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained), unmoved; no recording changed. Nothing changes what the agreement suite selects, samples or skips, and no mutants were run.
