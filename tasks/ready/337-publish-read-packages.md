# 337: npm: publishing and reading a package

Depends on: 315, 329

## Goal and scope

`version_published`; both packuments with their `ETag` and 304; one version by number and by tag; tarballs; the dist-tags' list; visibility, collaborators, a user's and an organisation's packages. A restricted package. No `dist.signatures` yet, and the design says so.

## Context

Card 5 of [npm cards](../backlog/npm-cards.md); the design is [the npm twin](../../docs/npm.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] `npm publish` of an unscoped, a public scoped and a restricted package makes one event each, and `npm view` reads them back.
- [ ] Each row of [who may do what](../../docs/npm.md#who-may-do-what) for a publish is tested, for a token, a team and a stranger, and a refused one records nothing.
- [ ] The members of both packuments, and their order, are those of files 002, 003, 024 and 095, but for a list in the test with a reason each.
- [ ] A version that is there is refused, and a tarball of 100 MB is streamed with the memory in use bounded.
- [ ] What isn't there answers as files 012, 013, 018 to 021 and 079.
- [ ] A publish isn't read through `control.ReadBody`, whose `control.MaxBody` is 32 MB.
- [ ] `npm-twin` has a flag for the registry's public origin, which the addresses of tarballs are rooted at: it has none yet.
- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
