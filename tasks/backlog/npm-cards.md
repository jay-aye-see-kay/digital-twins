# npm cards

[The npm twin](../../docs/npm.md) is the design each of these builds and updates. Card 312 made the list. Cards 1 to 8, publishing and asking about a package, are done, as cards 315 to 344; what is here is left, for the main session to number.

Every card also: reads again the pages its rules come from and corrects what the design says of them; labels each rule documented, observed or believed; takes its refusals from the design's open questions by number; uses the real `npm` where a command of its reaches; gives what npm has no API for a call of `/__control`; registers a [contract](../../docs/contracts.md) for the workflow it serves; and ends with `mise run verify`.

## Slice 2: how CI publishes next, and finding packages

9 to 11 come first because [direct publishing with a token is to end in January 2027](../../docs/npm.md#what-is-the-owners).

### 9. Staging

Depends on: none.

`version_staged`, `stage_approved`, `stage_rejected`; the six endpoints and a version's status; stage-only tokens and `E_STAGE_REQUIRED`. An approval needs a code, so until card 14 a harness approves, at `/__control`.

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

The registry's key from the twin's seeded source, `dist.signatures`, `/-/npm/v1/keys`; a publish with a bundle, checked against its tarball, `dist.attestations` and `/-/npm/v1/attestations`.

Done when: `npm audit signatures` counts the twin's packages as signed, and a tampered tarball isn't; the same script gives the same signatures; the design says what a full check of an attestation misses.

### 12. Search

Depends on: none.

`/-/v1/search` as [designed](../../docs/npm.md#search), with dependents and downloads.

Done when: files 050 to 057, 093 and 094 are matched in shape, and the 400s in every byte; a package deprecated whole leaves the results and comes back; the order is the same for the same script; the other qualifiers are a 501.

### 13. Owners, access, organisations and teams

Depends on: none.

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

Depends on: 14.

The [four rules](../../docs/npm.md#unpublishing), of one version and of a package, on the clock and the counts.

Done when: 72 hours, 299 and 300 downloads, a dependent and a second maintainer are each tested on both sides; the name is free after 24 hours and the version never; `npm view` says when it was unpublished.

### 17. Faults and staleness

Depends on: 12.

Fault rules for each origin; the settings that make a packument, a count, a search result, a revocation and a validation late.

Done when: a client that polls survives a 429 with `Retry-After` and a cut packument; each setting off is what the twin was.

## Not carded, and why

- **Captures**: a plan by [role](../../docs/npm.md#evidence), once the owner has an account.
- **The end of direct publishing** as a setting: once npm names the day (Q19).
- **The change feed** at `replicate.npmjs.com`: once a consumer follows it.
- **Identity tokens from the GitHub twin's Actions**: a card of Actions'.
- **Audits, stars, profiles, hooks**: in the design's [later](../../docs/npm.md#the-surfaces).
