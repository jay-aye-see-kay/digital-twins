# 337: npm: publishing and reading a package

Depends on: 315, 329

## Goal and scope

`version_published`; both packuments with their `ETag` and 304; one version by number and by tag; tarballs; the dist-tags' list; visibility, collaborators, a user's and an organisation's packages. A restricted package. No `dist.signatures` yet, and the design says so.

## Context

Card 5 of [npm cards](../backlog/npm-cards.md); the design is [the npm twin](../../docs/npm.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [x] `npm publish` of an unscoped, a public scoped and a restricted package makes one event each, and `npm view` reads them back.
- [x] Each row of [who may do what](../../docs/npm.md#who-may-do-what) for a publish is tested, for a token, a team and a stranger, and a refused one records nothing.
- [x] The members of both packuments, and their order, are those of files 002, 003, 024 and 095, but for a list in the test with a reason each.
- [x] A version that is there is refused, and a tarball of 100 MB is streamed with the memory in use bounded.
- [x] What isn't there answers as files 012, 013, 018 to 021 and 079.
- [x] A publish isn't read through `control.ReadBody`, whose `control.MaxBody` is 32 MB.
- [x] `npm-twin` has a flag for the registry's public origin, which the addresses of tarballs are rooted at: it has none yet.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**`npm publish` works against the twin, and what it published is read back**: both packuments, one version by number or tag, tarballs, dist-tags, visibility, collaborators, a user's and an organisation's packages, public and restricted. How, and how sure each rule is, is in [the design](../../docs/npm.md#publishing).

**The conditions, by test**

- `TestConsumerPublishesToNPMsRegistry` is npm's own client: an unscoped, a public scoped and a restricted package, one event each, then `view`, `pack`, `dist-tag ls`, `access` and `owner ls`, by who may see them and who may not.
- `TestWhoPublishes` has every place a user can have (owner, admin, member, a team that reads, one that writes, a member of no team, a stranger), and `TestWhatATokenPublishes` every kind of token there is. An exchanged token and a package that disallows tokens aren't built, so aren't tested. A refusal records nothing.
- `TestPackagesAsNpmWasSeenToHaveThem` publishes the evidence's packages and compares 22 files: status, headers, members at each depth and their order. Its list of differences has a reason each. File 002 is an old copy in another order: the twin has file 090's, which is the same package made anew.
- `TestALargePublishIsStreamed`: 100 MiB published with 2 MiB allocated by the twin and its client together.
- `TestAnswersAsNpmWasSeenTo` has 018 to 021, 048, 079, 082 and 091 to the byte, and the one above 012 and 013.

**What was found, that the design didn't have**

- npm takes `files` off a manifest. npm/node-semver's `package.json` has it at three tags, the client sends it, and file 024 has it in none.
- It puts members in the order of PostgreSQL's `jsonb`, in every object that was seen.
- `readmeFilename` is `""` in a modern packument, and is taken off a version published as `latest` alone.
- Another's public package is a 403 with words of its own, and not the 404 that the design had. The words of six refusals of a publish are in issues of `npm/cli`, with the version that is there among them: the design had that one as remembered.
- A tarball of 229.9 MB was a 413, so the 256 MB that the design took from GitHub's was wrong. The twin's 200 MiB is a guess under it.
- A stage-only token is told so before a code is asked for: the design's order had it after, and D1 says it flatly.

**Decisions**

- **The domain judges once.** `pkgdomain`'s `Check` refuses with one error for each reason, and one table in `registry/publish.go` says them. What npm refuses between "whose is it" and the rest (the token, a code) is the request's, so `Check`'s first question is a function the handler may ask too, `MayPublish`. Nothing is worked out from the projection.
- **What is in a tarball isn't in the event**: it follows from the bytes. It is worked out once for each digest, before the twin is held.
- **A version is written once**, as it is published, in both forms but for its address; a packument is those pieces, kept in memory, and hashed and sent with the twin let go.
- **A publish says who**: not the harness, as a version has an `_npmUser`.
- **`--access` on a package that is there changes it**, as the client's documentation says, for who owns the scope.
- **Names too alike**: only where `-`, `_` and `.` tell them apart. npm refuses more, by a rule nobody has.
- `-blob-dir` came with this card too: without it a saved log with a large tarball wouldn't load.

**Measured**, on a package of 1,000 versions, over loopback, two cores of a busy machine (`BenchmarkPackument`; 20.2 MB, and 20.0 MB abbreviated). With the machine four times busier they were four to five times as long:

|                                                       |               |
| ----------------------------------------------------- | ------------- |
| A 304                                                 | 0.1 ms        |
| The whole packument, or the abbreviated one (17.4 MB) | 8 to 18 ms    |
| One version                                           | 0.3 to 0.4 ms |
| Dist-tags                                             | 0.07 ms       |
| The first time it is asked for                        | 91 ms         |
| A publish of one more, and the new `ETag`             | 40 ms         |

**For later cards**

- npm 6: a change of a version sets `versions.changed` and `packages.changed`, `changes`, `rev` and `modified_at`, and writes both pieces again from `full_text`. Then what is kept follows by itself. A 405 for a `GET` of one tag is still a 501. `npm deprecate` is told from a publish in `Handler.read`, by having no tarball.
- npm 7: a tarball is served by `Handler.tarball`. `origin.Blob` answers a range and a 304 itself, so what counts as a whole 200 has to be seen from there.
- npm 9 and 10: the words of a stage-only token are `msgStageOnly`. A staged version's 409 is reported in `npm/cli#9889`.
- npm 11: `Limits.Attachments` to 2; `Provenance` is passed already. `dist` is made in `pkgproj/manifest.go`, and `unsigned` in the server's tests goes.
- npm 13: `package_users` has who may write what isn't an organisation's. Who may give a team access is D26 against D14 still.
- npm 14: `enter` in `publish.go` is where a code is looked at, and answers an `npm-otp` with a 501. The web flow's `authUrl` isn't sent.
- npm 16: what is kept of a packument has no way to lose a version yet (`document` adds and replaces). The words for a number used before and for the 24 hours are in the design's sources.
- Card 335's `refusal`: each error of `pkgdomain` becomes a kind of its own, and the table in `publish.go` goes by it. The one that is second to merge does it.

**For a capture**, what a consumer of CI meets most and has the weakest source: the words of a token that isn't over the package and of the 402, both remembered, and what a bypass token is told where the package can't be seen.

**Network**: clones of npm's `cli`, `registry` and `documentation`, `package.json` files of `npm/node-semver`, `npm/types` and `request/request` on GitHub (the last wasn't there), issues of `npm/cli` over GitHub's API, and `gen:specs`. Nothing of `registry.npmjs.org` or `api.npmjs.org`.

`mise run verify` and `gen:check` exit 0, and `contracts` 244 of 244. The race detector passed on npm's server, registry and command. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained), unmoved; no recording changed. Nothing changes what the agreement suite selects, samples or skips, and no mutants were run. Nothing of v0.0.8 stops loading, as it had no such twin, so `v0.0.9.md` has nothing of this.
