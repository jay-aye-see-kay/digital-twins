# npm cards

[The npm twin](../../docs/npm.md) is the design each of these builds and updates. Its [decisions](../../docs/npm.md#decisions) are taken as recommended, but for [three that are the owner's](../../docs/npm.md#what-is-the-owners), and none of slice 1 waits for those. In order, for the main session to number. Card 312 made the list. None is done.

Every card also: reads again the pages its rules come from and corrects what the design says of them; labels each rule documented, observed or believed; takes its refusals from the design's open questions by number; compares its answers with the [public evidence](../../docs/public-npm.md)'s files where there are any; uses the real `npm` where a command of its reaches; and ends with `mise run verify`. A card of the twin registers a [contract](../../docs/contracts.md) for the workflow it serves.

```mermaid
flowchart LR
    p1[1 npm's documents] --> p5[5 publish and read]
    p2[2 what twins share] --> p4[4 who and tokens]
    p3[3 the description] --> p4
    p4 --> p5
    p5 --> p6[6 tags, deprecate]
    p5 --> p7[7 downloads]
    p6 --> p8[8 a package's year]
    p7 --> p8
    p5 --> p9[9 staging]
    p9 --> p10[10 trusted publishing]
    p10 --> p11[11 signatures, provenance]
    p7 --> p12[12 search]
    p6 --> p13[13 owners, access, teams]
    p13 --> p14[14 two-factor, login]
    p14 --> p15[15 tokens]
    p14 --> p16[16 unpublish]
    p7 --> p16
    p12 --> p17[17 faults, staleness]
```

**Can run side by side**: 1, 2 and 3; 6 with 7; 9 with 12. Card 1 touches GitHub's packages, so not beside a card of theirs. Card 2 touches Buildkite's server and command, so not beside a card that does.

## Before the twin

Neither 1 nor 2 changes an answer of any twin.

### 1. npm's documents apart from GitHub's packages

Depends on: none.

`internal/npmdoc`, by [the design's table](../../docs/npm.md#what-moves-out-of-githubs-registry): the grammars, `Dist`, the reader of a manifest and of a publish's stream, the packument's pieces, the builder of tarballs, `npmtest`. The shared half gives a reason; GitHub's words, K numbers included, stay in GitHub's packages. A lint rule: it imports no twin.

Done when:

- Every npm test of GitHub's passes, and none expects anything else.
- A throwaway comparison of every answer of GitHub's npm registry over its stories, before and after, is the same byte for byte, the 501s' words among it.
- The reader takes a second attachment and gives it, and GitHub's twin still refuses that in the same words.
- A publish of an unscoped name is read.

Files: `pkgdomain/npm.go`, `pkgdomain/pkgnpm`, `registry/npm/{body,packument}.go`, `registry/npm/npmtest`, `pkgproj/apply_npm.go`, `.golangci.yml`, `docs/packages.md`, `docs/tools-and-shipping.md`.

### 2. What a third twin shares

Depends on: none.

Into the engine: the two steps of an origin that streams, and a blob's answer (`registry.go`); the buffered answer and the routing past `/__control` (Buildkite's `server.go`); a command's clock and seed flags, and its shutdown; the story builder's cursor. Buildkite's `restdesc` moves to where another twin may import it.

Done when:

- Both twins use them, and their tests change only in import paths.
- The engine's toy twin has an origin that streams a blob while its lock is free.
- The lint rule has three twins, and fails on a deliberate import between any two.

### 3. The description, and a route for every endpoint

Depends on: 2, for `restdesc`.

`specs/npm`: npm's description as its page has it, pinned by the page's hash, with the [terms](../../docs/npm.md#the-description) and the MIT text; and a file of ours for what it lacks, each member naming its source or its evidence file. The generated route table for both origins, answering "not implemented". A refresh script that says what the page changed.

Done when:

- Every endpoint of the description, and every one npm's client asks for, has a route or a line that says why not.
- Both files validate, and where ours differs from npm's it says what was observed.
- A test holds each answer in the evidence against the description of its endpoint.

## Slice 1: publishing, and asking about a package

### 4. Who there is, and tokens

Depends on: 2, 3.

`cmd/npm-twin` and `internal/npm`: users, organisations with their teams and access, granular and session tokens, as events, a projection and a story builder. Two listeners. `/-/ping`, `/`, `/-/whoami`, and the refusals of nobody.

Done when:

- `npm whoami` prints the user of a granular and of a session token, and npm says who isn't logged in.
- A token past its expiry, revoked, or used from another address than its `cidr` is a 401.
- Each 401 of files 035 to 037, 040 and 043 to 046 is the same, but for `npm-notice` and Cloudflare's headers.
- A seed loads and saves to the same bytes, and `/__control` is the engine's.

### 5. Publishing and reading a package

Depends on: 1, 4.

`version_published`; both packuments with their `ETag` and 304; one version by number and by tag; tarballs; the dist-tags' list; visibility, collaborators, a user's and an organisation's packages. A restricted package. No `dist.signatures` yet, and the design says so.

Done when:

- `npm publish` of an unscoped, a public scoped and a restricted package makes one event each, and `npm view` reads them back.
- Each row of [who may do what](../../docs/npm.md#who-may-do-what) for a publish is tested, for a token, a team and a stranger, and a refused one records nothing.
- The members of both packuments, and their order, are those of files 002, 003, 024 and 095, but for a list in the test with a reason each.
- A version that is there is refused, and a tarball of 100 MB is streamed with the memory in use bounded.
- What isn't there answers as files 012, 013, 018 to 021 and 079.
- A publish isn't read through `control.ReadBody`, whose `control.MaxBody` is 32 MB.
- `npm-twin` has a flag for the registry's public origin, which the addresses of tarballs are rooted at: it has none yet.

### 6. Dist-tags and deprecation

Depends on: 5. Not beside 13.

`PUT` and `DELETE` of a tag; the `PUT` of a packument as `npm deprecate` sends it, turned into what changed; `modified`.

Done when:

- `npm dist-tag add`, `rm` and `ls`, and `npm deprecate` of a range and its undoing, work, each one event.
- A body that changes anything else than a deprecation is refused by name and records nothing.
- A 405 for a `GET` of one tag, as file 016.
- Of two deprecations sent from the same packument, the first holds. The second is refused as npm refuses it, a 400 `deprecations must be strings`, records nothing, and holds once it is sent from a packument read again.

### 7. Download counts

Depends on: 5.

`downloads_counted` and `tarball_downloaded`, the counts by package, version and day, and all of `api.npmjs.org`: points, ranges, bulk, by version. The story builder's shapes of a year.

Done when:

- A year of a hundred packages is a hundred events, and the card states how long they take to load and how large the log is.
- For any seed, the versions' counts add up to the package's on each day, and the days' to the point's: a property test, over random runs and weights.
- Every rule of [reading them](../../docs/npm.md#reading-them) is tested at its edges on a manual clock: midnight, tomorrow, 2015-01-10, 18 months with a leap day, 128 and 129 names.
- The bodies and the 400s are those of files 022, 059 to 071, 073 to 076 and 084 to 089, in shape, and the 400s in every byte.
- A tarball downloaded today is in no answer for `last-day` until midnight, and is then 1. A saved log loads to the same bytes and counts.

### 8. A package's year, end to end

Depends on: 6, 7.

A small seed worth looking at: an organisation, a few packages with a year of releases, tags, one deprecated, and their downloads. A backend and a dashboard in a test, over HTTP alone: publish from CI, see the new version by polling with an `ETag`, tag it, deprecate the old one, draw the year and last week by version. The [contracts](../../docs/contracts.md). What shipping the binary takes, or a card for it.

Done when: the workflow runs with outbound access forbidden; following each address an answer has stays on the twin; the README says how to run it.

## Slice 2: how CI publishes next, and finding packages

9 to 11 come first because [direct publishing with a token is to end in January 2027](../../docs/npm.md#what-is-the-owners).

### 9. Staging

Depends on: 5.

`version_staged`, `stage_approved`, `stage_rejected`; the six endpoints and a version's status; stage-only tokens and `E_STAGE_REQUIRED`. An approval needs a code, so until card 14 a harness approves, by the event.

Done when: `npm stage publish`, `list`, `view` and `download` work; an approved stage is the same `version_published` as a direct one but for who approved; a stage holds its number until rejected; a new package gets its `0.0.0-stage`.

### 10. Trusted publishing

Depends on: 9.

`issuer_declared`, `trust_configured`, `trust_removed`; the exchange; the exchanged token and its three permissions; the configuration that expires after two days unused, as a deadline. The endpoints of `npm trust` read; their writes wait for a code.

Done when:

- `npm publish` in an environment that says it is GitHub Actions, with an identity token the test signs, publishes with no token configured, and the version's `_npmUser` is as file 024's.
- Each claim that doesn't match, a wrong audience, a token out of date and an issuer nobody declared are refused, one test each, and `/__control` says which it was.
- The exchanged token can't touch another package, and ends within its hour.

### 11. Signatures and provenance

Depends on: 10.

The registry's key from the seed, `dist.signatures`, `/-/npm/v1/keys`; a publish with a bundle, checked against its tarball, `dist.attestations` and `/-/npm/v1/attestations`.

Done when: `npm audit signatures` counts the twin's packages as signed, and a tampered tarball isn't; the same log gives the same signatures; the design says what a full check of an attestation misses.

### 12. Search

Depends on: 7.

`/-/v1/search` as [designed](../../docs/npm.md#search), with dependents and downloads.

Done when: files 050 to 057, 093 and 094 are matched in shape, and the 400s in every byte; a package deprecated whole leaves the results and comes back; the order is the same for the same log; the other qualifiers are a 501.

### 13. Owners, access, organisations and teams

Depends on: 6.

The writes: `npm owner`, `npm access`, `npm org`, `npm team`, for a session, and the 403 of a bypass token. A code is asked for where npm asks, so these are complete with card 14.

Done when: an owner added can publish and one removed can't; versions keep the maintainers they had; the last owner can't be removed; making a public package restricted needs a plan.

## Slice 3: people, and going back

### 14. Two-factor and signing in

Depends on: 13.

A user's mode and secret, the code on the simulated clock, `/__control/otp`, the 401 with `OTP`, and the web flow approved through `/__control`. `npm login`, `logout`. Every write that 9, 10 and 13 left waiting.

Done when: `npm publish --otp` with the harness's code publishes and one of a minute ago doesn't; `npm login` gives a session token that `whoami` knows; a bypass token never gets past an action that wants a person.

### 15. Tokens over the API

Depends on: 14.

`npm token list`, `create`, `revoke`, with every documented 400, the 90 days, and what a list shows of a token.

### 16. Unpublishing

Depends on: 7, 14.

The [four rules](../../docs/npm.md#unpublishing), of one version and of a package, on the clock and the counts.

Done when: 72 hours, 299 and 300 downloads, a dependent and a second maintainer are each tested on both sides; the name is free after 24 hours and the version never; `npm view` says when it was unpublished.

### 17. Faults and staleness

Depends on: 12, and [runner rules](../ready/311-script-runner-rules.md), which take the window of a rule out of GitHub's faults.

Fault rules for each origin; the settings that make a packument, a count, a search result, a revocation and a validation late.

Done when: a client that polls survives a 429 with `Retry-After` and a cut packument; each setting off is what the twin was.

## Not carded, and why

- **Captures**: a plan by [role](../../docs/npm.md#evidence), once the owner has an account.
- **The end of direct publishing** as a setting: once npm names the day (Q19).
- **The change feed** at `replicate.npmjs.com`: once a consumer follows it.
- **Identity tokens from the GitHub twin's Actions**: a card of Actions'.
- **Audits, stars, profiles, hooks**: in the design's [later](../../docs/npm.md#the-surfaces).
- **Shipping**: as [Buildkite's](../done/302-buildkite-people-tokens.md), and better once for both.
