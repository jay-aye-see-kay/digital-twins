# What npm's public registry shows

> What an anonymous, read-only probe of `registry.npmjs.org` and `api.npmjs.org` showed, for the design of [the npm twin](npm.md): the plan, what was seen and in which file, and how far to trust it.

**It is observed, not captured.** The packages are other people's: we published nothing, so a cause is inferred. An observation can refute a rule and support one, never prove it. No recording is made from it, so [fidelity](fidelity.md) doesn't count it, and a test keeps it so.

## The plan

Written before the first request. At most 80 `GET`s in all, with no credential and no npm client, two seconds apart, by `scripts/capture/public-npm.sh`, which stops at the first sign of a limit.

| Question | Requests | What an answer means |
| --- | --- | --- |
| P1: the packument's two forms, their headers, and what the registry adds to a manifest | `tiny-tarball`, npm's own test package of one version, by three `Accept`s; `semver`, published by npm with provenance | The members the twin has to make, beside those a publisher sent |
| P2: conditional requests | The `ETag` of one form sent back, for the same form and for the other; `If-Modified-Since` | A 304 or not, and whether the two forms have a tag each |
| P3: one version | By number, by tag, by range, and one that isn't there | Which of them the path takes, and the words of the 404 |
| P4: dist-tags | The list, and one tag by itself | Whether a `GET` of one tag exists |
| P5: what isn't there | A name nobody has, scoped and not, through each surface; a name that can't be one | The statuses and words, and whether a scope's differ |
| P6: a package that is deprecated, and one unpublished whole | `request`; a package known to be unpublished, by packument, abbreviated, version and downloads | Where `deprecated` is, and what is left of an unpublished package |
| P7: provenance and signatures | `/-/npm/v1/attestations/…` of a version with and without, `/-/npm/v1/keys` | The bundle's outline, and what a trusted publisher leaves in `_npmUser` |
| P8: what needs an account | `whoami`, tokens, a profile, a user, visibility, collaborators, an organisation's packages, trust, stages, a version's status | The refusal of nobody, by surface |
| P9: search | Exact, by scope, by keyword and maintainer, sizes past the edges, no text, a deprecated package | The object's members, the order, the caps and the 400 |
| P10: downloads over a period | Each named period, a date, a range; reversed, malformed, in the future, before 2015, over 18 months | Which dates `last-week` is, which days are there, and the refusals |
| P11: downloads of several packages, and by version | Bulk with one missing and one scoped; `versions/{package}/last-week`; other periods | The shape of a bulk answer and what a missing one is in it; whether only `last-week` works |
| Writes, two-factor, what a token may do, `publish`'s refusals | None | They need an account, and stay open |

78 were sent, on 2026-12-26 between 16:19 and 16:26 UTC, and no limit or block was met, so what one looks like isn't known. Two calls of the script overlapped for nine of them, which were then one or two seconds apart, and once less; the script now refuses that.

## The files

`captures/20261226T162000Z-npm-public/`, cited here and in the design by number. `public-npm.jq` [reduces](raw-captures.md#redactions-of-npms-registry) them: people are numbers, and of a long list only its ends and its count are kept. So a file isn't what npm said, exactly. What a row says of a whole list or a whole body was read before the reduction, and is marked †. 073 to 082 are numbered by question, not in the order they were sent.

## Packages

| Seen | Files | Bears on |
| --- | --- | --- |
| The full form is `application/json`, whatever the `Accept` but one that names the abbreviated one, which has its own type. Both have an `ETag`, `Last-Modified`, `Cache-Control: public, max-age=300` and `Vary: accept-encoding, accept` | 002 to 004 | The packument |
| The `ETag` is the MD5 of the body †, so each form has its own. Sent back it is a 304, and for the other form a 200. `If-Modified-Since` with the exact date is a 200 | 002, 003, 006 to 008, 095 | Conditional requests |
| `_rev` and `Last-Modified` come from a copy: `?write=true`, which npm's client sends before a write, isn't cached and gave revision 6 where the plain request gave 5, with the rest the same † | 002, 090 | `_rev`, staleness |
| `versions` is in the order they were published, not by precedence: 6.3.2 and 5.7.3 come after 7.8.6 †. `time` begins with `created` and `modified`, in either order | 024, 031 | The packument |
| `latest` is on a version lower than others: `0.0.2-security` after 1.0.2 | 031 | Dist-tags |
| `modified` moves with no publish: 2026-05 for a package last published in 2023. After a publish it is a fraction of a second later than the version's time | 024, 029 | `modified` |
| A version keeps the maintainers it was published with. The package's own list is today's | 029, 031 | Who maintains what |
| A version published by a trusted publisher has `_npmUser` `GitHub Actions` with a `trustedPublisher` of `id` and `oidcConfigId`. One approved from staging has an `approver` beside it, seen in search alone, where another publisher has an `actor`. An `oidcConfigId` is a UUID, or one after `oidc:` | 024, 093, 094 | Trusted publishing |
| `dist` has `signatures`, in old versions too, and `attestations` with a URL where there is provenance. The three newest versions of `semver` have two signatures by one key †, and the others one. `npm-signature` is on some of 2018 to 2021 | 002, 024, 028, 031, 095 | Signatures |
| `deprecated` is a string in the version's manifest, in `/request/latest` too | 028 | Deprecation |
| The abbreviated form of three versions has no `directories` or `_hasShrinkwrap`, though npm's description lists both. The full manifest of one of them, `tiny-tarball`'s, has neither either, and those of the others weren't asked for | 002, 003, 095 | The packument |
| One version, by number or by tag. A range isn't taken: 404 with the JSON string `"version not found: ^1.0.0"`. No `ETag` | 010 to 013 | One version |
| A `GET` of one dist-tag: 405, `Allow: PUT, DELETE`, `{"code":"MethodNotAllowedError","message":"GET is not allowed"}` | 016 | Dist-tags |
| A package nobody has: 404 `{"error":"Not found"}`, scoped or not, and `"Not Found"`, a JSON string, for its dist-tags or one version | 018 to 021 | What isn't there |
| `/Semver` is not `/semver`: 404 | 082 | Names |
| A tarball is a 200 with the bytes, cached for a year and `immutable`, with no redirect. One that isn't there: 404 `{"error":"Not found"}` | 078, 079 | Tarballs |
| `/@npm/types` with its slash as it is answers as `%2f` does | 095 | Names |
| `/-/ping` and `/` are `{}`. npm's old description has the counts of a CouchDB at `/` | 080, 081 | Meta |
| Attestations: npm's own of the publish, signed by the key of `/-/npm/v1/keys`, then the provenance, with a certificate. None: 404 | 025, 026, 033 | Provenance |

No package that is unpublished whole was found: four names were tried, of which `kik` and `everything` have versions and two were plain 404s. What is left of one is open.

## Accounts, asked as nobody

| Asked | Answer | Files |
| --- | --- | --- |
| `whoami` | 401 `{"error":"Unauthorized"}` | 035 |
| Tokens, one's profile | 401, no body | 036, 037 |
| A user's document | 401 `{"ok":false}` | 040 |
| A package's trusted publishers | 401 `{"message":"Bearer token authorization is required"}` | 043 |
| Stages, a version's status | 401 `{"error":"Unauthorized","message":"Unauthorized"}`. A version that isn't exact is a 400 before that | 044 to 046 |
| Visibility | 200 `{"public":true}` | 038 |
| Collaborators | 200, `{"<user>":"write"}` | 039 |
| A user's packages, an organisation's | 200, a map of package to `write`, of 127 | 041, 042 |

npm's published description of its API says that the last three rows need a session, and that access is `read-write`. Eight of these answers, and none elsewhere, have an `npm-notice`: 036 to 038, 040 and 043 to 046.

## Search

| Seen | Files |
| --- | --- |
| No `text`, or an empty one: 400 `{"error":"'text' query parameter is required","code":"ERR_TEXT_MISSING"}` | 053, 054 |
| `size=251` gives 250, in silence. `from` past the end gives no objects and the true `total` | 052, 056 |
| `maintainer:` and `keywords:` narrow. **`scope:npmcli` finds nothing**, though the scope has packages and npm's old description has the qualifier | 051, 052, 093 |
| `request`, which is deprecated, is in neither of two searches it would lead †. `retry-request` leads the one for its name | 055, 056 |
| Results are by falling `searchScore`, which changes in its last digits from one minute to the next. `score.detail` is three ones and `insecure` 0 | 050, 056 |
| `dependents` is a string in 174 of 250 objects and a number in 76 † | 056 |
| `downloads.weekly` isn't the downloads API's: 1,236,731,576 against 1,178,531,071 for `semver` in the same minutes. The object's `updated` is between seconds and a week old † | 050, 056, 060 |

## Downloads

Asked at 16:22 UTC on 2026-12-26.

| Seen | Files |
| --- | --- |
| `last-day` is the 25th, `last-week` the 19th to the 25th, `last-month` 30 days to the 25th, `last-year` 365 | 059 to 063 |
| Today, asked for by date, is a 200 with 0 | 066 |
| A range into the future ends on the 27th, tomorrow, with a 0 for each day there is nothing for | 065 |
| One from before 2015-01-10 starts there. January 2015 is all zeros for `semver`, which was four years old | 067 |
| One of 35 months keeps its end and starts 18 months before it: 2025-06-01 to 2026-12-01, 549 days | 068 |
| 400s: `{"error":"end date > start date"}` for one reversed, `{"error":"invalid date"}` for 2026-13-45 and for `yesterday` | 069 to 071 |
| No package: the registry's total, with no `package` member | 064 |
| Several: a map by name, `null` for one that isn't there. A scoped one: 400 `scoped packages are not currently supported in bulk lookups`. Over 365 days: 400 `exceeded max days of 365 for bulk query`. 129 names: 400 `exceeded max bulk size of 128` | 073 to 075, 084, 085 |
| One that isn't there, by itself: 404 `{"error":"package … not found"}` | 022 |
| By version, `last-week` alone: another period is a 404 `{"error":"Not Found","statusCode":404}`. A package that isn't there is a 200 with `"downloads":{}`. The versions are in the order of their bytes: `1.0.1`, `1.0.10` | 086 to 089 |
| **The versions' counts add up to the package's**, exactly, for both packages asked: 1,178,531,071 and 470,486 | 060, 076, 086, 087 |

Every answer of this origin has a `Request-Id` and four headers of CORS, and those that may be cached an `Expires`, five minutes on. A search has two of the four, with `Access-Control-Allow-Headers: X-Requested-With`.

## What is left

| Question | What it would take |
| --- | --- |
| What a package unpublished whole answers, through each surface | One request each, with a name known to be so |
| A 429, or a block | Not looked for |
| When yesterday's count lands | Two requests an hour, past midnight UTC, on one night |
| Publishing, tokens, two-factor, staging and every refusal of theirs | An [account](npm.md#evidence) |
