# npm twin

> The design of a twin of npm's own registry, for whoever publishes to it and asks it about packages: the decisions, the surfaces, what is recorded and what is derived, download counts, who may do what, refusals and their order, what the GitHub twin's npm registry gives it, and the open questions. Built so far: [who there is and their tokens, publishing and reading a package, its dist-tags and what is deprecated, and all of the downloads API](#what-is-built), served by `npm-twin`, with [an example world](#the-example-world), with a refusal by name for the rest, [the description of npm's API and a route for every endpoint](#the-description), the half of npm's protocol that it shares with the GitHub twin, and what it shares with every twin.

[Card 312](../tasks/done/312-design-npm-twin.md) asked for it, and the cards that build it are [npm cards](../tasks/backlog/npm-cards.md). It isn't GitHub's npm registry, which is [in the GitHub twin](packages.md#the-npm-registry).

**What it is for** (the owner, 2026-12-26): "we're building high fidelity simulators, we do what npm does. the main use cases here is not installing a project from fake npm, it's publishing and querying package stats/history, and that sort of api use". So the consumers are backends and dashboards: publishing from CI, watching versions and dist-tags, downloads by day and by version, search, deprecations, who maintains what. A package nobody published is npm's 404. Nothing is fetched from the real registry, and there is no way to seed a project's dependencies but to publish them.

[How sure each rule is](labels.md) is a label beside it. What was observed is of the [public registry](public-npm.md) on 2026-12-26; the rest are [the sources](#sources).

**Nothing is captured.** No account was made and nothing was written.

## Decisions

The owner accepted the direction. These are taken as recommended, but for the [three that are his](#what-is-the-owners).

**1. In this repository, a binary of its own, a log of its own.** `npm-twin` beside the other two, its packages under `internal/npm`, on [the engine](server.md#the-engine). As [Buildkite's first two decisions](buildkite.md#decisions-to-make), for the same reasons. The lint rule that keeps twins apart has a third.

**2. Two origins, as npm has.** `registry.npmjs.org` and `api.npmjs.org` are two listeners with an address flag each, since a client is told each host by itself. `/__control` is on the registry's: no package's name starts with `_` [C].

**3. npm's own description where it has one, ours for the rest.** npm publishes an OpenAPI description of 33 operations (access, organisations, teams, tokens, trust, staging, publish, search) [A]. Its [terms](#the-description) let it be copied. The packument, dist-tags, `whoami`, attestations, keys and all of the downloads API aren't in it, so [a second file](#the-description) is ours, as [Buildkite's](buildkite.md#the-description) is.

- _Not taken_: generating Go types. A packument is an open object whose members are the publisher's, and handlers of a few JSON shapes are short. What is generated is the route table that says "not implemented"; what is checked against both files, in tests, is every body.

**4. What npm's protocol says is written once.** GitHub's twin has read publishes and written packuments since milestone 8. The half that is npm's is [a package both twins may import](#npms-documents), and no answer of GitHub's changed. The model (who owns a scope, who may read) stays GitHub's: npm's is another.

**5. Downloads are told as a run of days, and the twin counts its own.** A year of a package's downloads is [one event](#download-counts) with its 365 numbers. A tarball that the twin itself serves is one more download, as it is on npm.

- _Options_: only what a harness tells, as GitHub's twin has it. There no API shows the count, and here it is a main use: a consumer that publishes, downloads and asks the next day should see 1.
- _Cost_: reading a tarball writes an event. It doesn't step the clock, and [no ID counts it](#what-is-derived), so a read changes no other answer.

**6. Search answers which packages, and in an order of the twin's own.** npm's is OpenSearch over a readme's text, and its scores are nobody's to reproduce. The twin matches, narrows, counts and pages as documented and observed, and orders by [a rule it states](#search).

**7. Rules with a date are the ones in force in December 2026.** npm is changing how CI publishes, month by month ([below](#what-is-the-owners)). The twin doesn't read its simulated clock to pick a rule, as npm gives months and no days.

**8. An identity token is checked against keys the world declares.** A trusted publisher's token is a JWT from a CI provider. The twin holds the public half of each issuer's key, as an event, like [a GitHub App's](server.md#apps), and calls nobody. A test signs as the CI.

**9. Registry signatures are real, under the twin's own key; provenance is kept, and not verified.** `npm audit signatures` can then pass against the twin's `/-/npm/v1/keys`. A provenance bundle leads to Sigstore's public log, which a simulation has no part in: the twin checks what the bundle says of the tarball, and says that it checked no more.

**10. Two-factor is a code from a secret, on the simulated clock.** The harness asks `/__control` for the code that a person would read from their device, or approves a web sign-in there. Until that is built, a request that needs one gets npm's own refusal.

### What is the owner's

1. **What should happen in January 2027?** "The ability to publish new package versions directly with a granular access token will be removed in **January 2027**" [D1]. That is a main use named in the brief, and it is weeks away. What replaces it is [trusted publishing](#trusted-publishing), or [staging](#staging) that a maintainer approves. _Recommended_: build the direct publish first, as it works today and every other way ends in the same event; build staging and trusted publishing right after it; and when npm names the day, make the rule a setting of the twin's, on by default, so a consumer can be tested on both sides of it.
2. **An npm account for evidence?** Publishing tests npm's real refusals, and [what it would take](#evidence) includes publishing real packages, which stay public for ever in part: a version's number is never free again [D9]. _Recommended_: an organisation of its own and packages that say what they are, when a consumer is about to depend on a refusal's words.
3. **Do his backends follow npm's change feed?** `replicate.npmjs.com` is a third host, for whoever watches every package [R4]. It wasn't probed, as it wasn't in the card's leave, and its documentation is old. _Recommended_: not until one does. Watching named packages by polling is served without it.

## The surfaces

"Shape" is where the form of an answer is known from.

| Surface | Requests | Shape | Slice |
| --- | --- | --- | --- |
| Packuments, full and abbreviated; one version by number or tag | `GET /{package}`, `/{package}/{version}` | [R2], O002 to O013, O024 | 1 |
| Tarballs | `GET /{package}/-/{name}-{version}.tgz` | O078 | 1 |
| Publishing | `PUT /{package}` | [A] [C] | 1 |
| Dist-tags | `/-/package/{package}/dist-tags`, `…/{tag}` | [C], O015, O016 | 1 |
| Deprecating | `PUT /{package}` with no tarball | [C] [D11] | 1 |
| Who is asking, and who has what | `/-/whoami`; `/-/package/{package}/collaborators`, `…/visibility`; `/-/user/{user}/package`, `/-/org/{org}/package` | [A] [C], O035 to O042 | 1 |
| Download counts | `api.npmjs.org`: `/downloads/point/…`, `/downloads/range/…`, `/versions/{package}/last-week` | [R1], O059 to O089 | 1 |
| Staging, and a version's status | `/-/stage…`, `/-/package/{package}/version/{version}/status` | [A] | 2 |
| Trusted publishing | `/-/npm/v1/oidc/token/exchange/package/{package}`, `/-/package/{package}/trust` | [A] | 2 |
| Signatures and provenance | `/-/npm/v1/keys`, `/-/npm/v1/attestations/{package}@{version}` | O025, O026, O033 | 2 |
| Search | `GET /-/v1/search` | [A], O050 to O057, O093 | 2 |
| Owners, access, organisations and teams | `PUT /{package}/-rev/{rev}`; `/-/package/{package}/access`; `/-/org/…`, `/-/team/…` | [A] [C] | 2 |
| Tokens over the API | `/-/npm/v1/tokens…` | [A] | 3 |
| Signing in, two-factor | `/-/v1/login`, `/-/user/org.couchdb.user:{user}`, `npm-otp` | [A] [C] [R6] | 3 |
| Unpublishing | `PUT` and `DELETE …/-rev/{rev}` | [C] [D9] | 3 |

**Left for later, and refused by name**: audits (`/-/npm/v1/security/advisories/bulk` [A]: advisories are GitHub's data, and an empty answer would say that a package is safe); the profile (`/-/npm/v1/user`); stars (`users`, and `/-/_view/starredByUser`, which npm 11 asks for and npm 12 doesn't); the change feed. **Not planned**: npm's website and its private endpoints, billing, invitations by email, npm Enterprise, and webhooks: npm's repository documents hooks [R5], but its client no longer has the command [C], so whether they still exist is Q20.

**Conventions of the registry's origin**

- **There is no one shape of error.** Each part of npm has its own: `{"error"}`, `{"message"}`, both, `{"code","message"}`, a bare JSON string, or no body (O012, O016, O018, O020, O035 to O046). The table of [refusals](#refusals-and-their-order) says which is whose. npm's client reads `error`, then `message` [C].
- **`npm-notice`** is a line npm's client prints. The accounts' endpoints send the news of the day in it (O036 to O038, O040, O043 to O046), and the twin sends none of that (twin). It sends one notice, with the 404 of [a publish with a bad token](#who-may-not-ask).
- **The path of a scoped name** is taken with its slash as `%2f` or as it is where the name comes first (O019, O095) and in the counts of a period (O076). Everywhere else it is documented to need `%2f` ([A] [R1]), and the twin takes no other (Q22). Names are matched with their case (O082).
- **Headers** differ by endpoint, and [the description](#the-description) has each one's. Of a packument they are `Content-Type`, `Cache-Control: public, max-age=300`, `Vary: accept-encoding, accept`, `ETag`, `Last-Modified` and `Access-Control-Allow-Origin: *`; a 404 for a scoped name has none of these but the first (O019, O048). Cloudflare's own aren't sent (twin).
- **Conditional requests**: `If-None-Match` with the `ETag`, which is the MD5 of the body, is a 304, and `If-Modified-Since` isn't looked at (O002 to O008). A single version has no `ETag` (O010).

## A first slice

**A CI job publishes a version with a granular token, moves a dist-tag and deprecates an old version; a backend reads the packument, the versions, the tags and the maintainers; and a dashboard draws a year of downloads and last week's by version.** In slice 1:

- **Served**: the rows marked 1 above, on both origins, and `/__control`.
- **Tokens** are told by a seed or [`/__control`](#setting-a-world-up): granular ones of each kind, and sessions. One that would need a code gets npm's 401 for it, which nothing in this slice can answer.
- **Everybody has a package** as npm has it: users, organisations, teams and their access are events from the start, since who may publish depends on them. Changing them over the API is slice 2.
- **Checked with** the real `npm` (`publish`, `view`, `dist-tag`, `deprecate`, `owner ls`, `whoami`, `access list`), a client in a test, and the public evidence file by file.

Slice 2 is what publishing from CI is becoming (staging, trusted publishing, provenance), then search and who may do what. Slice 3 is two-factor, tokens over the API and unpublishing. The cards are [in the backlog](../tasks/backlog/npm-cards.md).

## What is built

`npm-twin` says whose a token is (`/-/whoami`), takes [a publish](#publishing), [moves dist-tags](#dist-tags), [deprecates versions](#deprecating), and answers for a package: [both packuments, one version, its tarball, its dist-tags, and who has which access](#reading-a-package). It answers `/` and `/-/ping`, and [refuses nobody](#who-may-not-ask) where npm was seen or is documented to. It counts what is downloaded, and serves all of [the downloads API](#download-counts). Every other endpoint answers a 501 that names it. [Binaries and an image](releasing.md) are released beside the other twins', and the [README](../README.md#running-the-npm-twin) has commands to try.

### Running it

    go run ./cmd/npm-twin --seed-file internal/npm/world/base.jsonl

That is [the example world](#the-example-world). A seed of your own is a line for each event, and `POST /__control/events` takes the same lines, with `at` left out for now:

```jsonl
{"at":"2026-01-01T00:00:00Z","actor":"alice","type":"user_created","payload":{"name":"alice","email":"alice@acme.test"}}
{"at":"2026-01-01T00:00:01Z","actor":"alice","type":"org_created","payload":{"name":"acme"}}
{"at":"2026-01-01T00:00:02Z","actor":"alice","type":"token_issued","payload":{"token":"alice-ci","user":"alice","kind":"granular","name":"CI","packages":["*"],"packages_and_scopes_permission":"read-write","bypass_2fa":true}}
{"at":"2026-01-01T00:00:03Z","actor":"alice","type":"token_issued","payload":{"token":"alice-session","user":"alice","kind":"session"}}
```

npm's client finds the twin and the token in an `.npmrc` ([and what may beat it](#pointing-npm-at-it)):

```ini
registry=http://127.0.0.1:8084/
//127.0.0.1:8084/:_authToken=alice-ci
```

    npm whoami
    npm publish --access=public    # in a directory whose package.json is of @acme, or has no scope
    npm dist-tag add @acme/web@1.0.0 lts
    npm deprecate "@acme/web@<1.0.0" "Use 1.x"
    npm view @acme/web

and a dashboard finds the counts on the other origin, once [the harness has told some](#telling-them) or a day with a download in it is over:

    curl http://127.0.0.1:8085/downloads/range/last-month/@acme/web

`npm install` reads the twin as any registry; a package that nobody published to it isn't there. A `bypass_2fa` of `true` is what lets a job publish [with no code](#who-may-do-what), and a `paid` organisation is what has [restricted packages](#what-a-publish-is-refused-with), which is what npm makes a new scoped package unless it is told `--access=public`.

The flags are the [GitHub twin's](server.md#running-it) of the same names, with `NPM_TWIN_` for the environment: `--addr` (the registry and `/__control`, default `127.0.0.1:8084`), `--seed-file`, `--clock-start`, `--clock-step`, `--clock-run`, `--from-snapshot`, `--db-in-memory`, `--db-dir` and `--version`; `--downloads-addr` (default `127.0.0.1:8085`), where `api.npmjs.org`'s endpoints are; `--registry-url`, the registry's public origin, where that isn't the one that a request reached (behind a proxy, say): the addresses of tarballs are rooted there. `/__control` is [the engine's](server.md#the-engine): status and the clock, with [accounts and downloads](#setting-a-world-up). Fault rules aren't there yet, and of consistency settings [one](#when-a-day-lands).

**At the machine's time** (`--clock-run`) a granular token of an old seed [has ended](#tokens): issue one [by `/__control`](#setting-a-world-up), or use a session.

| Package | Has |
| --- | --- |
| `internal/npm/orgdomain`, `orgproj` | Who there is: a module of the [one state](one-state.md) with its tables and its writes, each with its rules (`check`) and what it changes (`apply`), and in `orgproj` the reads. A later domain is a pair like it, listed in `twin.Modules` |
| `internal/npm/pkgdomain`, `pkgproj` | Packages: a publish and what changes later (`changes.go`), what is in a tarball, and each version as the registry shows it (`manifest.go`); and the reads |
| `internal/npm/countdomain`, `countproj` | Download counts: the writes, how a day is shared out, which days there are; and the reads |
| `internal/npm/twin` | The engine with the modules and the readers |
| `internal/npm/registry` | The registry's API: an operation is served by its ID (`serves`), once its caller is known (`accounts.go`). A publish is `publish.go`, where who may change a package is asked (`enter`) and what a domain refuses is said in one table (`refusal`). `tags.go`, and `deprecate.go` for the packument that is sent back |
| `internal/npm/downloads` | The downloads API: `period.go` has which days a period is of |
| `internal/npm/route`, `spec`, `seen` | [The route table](#the-route-table), [the description](#the-description), the evidence |
| `internal/npm/server`, `cmd/npm-twin` | HTTP on two origins, flags |
| `internal/npm/story` | The story builder, for tests and seeds |
| `internal/npm/world` | [The example world](#the-example-world) |

### Setting a world up

A script tells a world with npm's client or its API, and with `/__control` for what npm has a website for, or asks a one-time code for: accounts, organisations, teams and what they have access to, and tokens. And nobody can tell npm how often something was downloaded.

```sh
twin=http://localhost:8084  # npm-twin --clock-start 2026-01-05T09:00:00Z
put() { curl -sSf -X PUT "$twin/__control/$1" -d "$2"; }
post() { curl -sSf "$twin/__control/$1" -d "$2"; }

put users/ada '{"email": "ada@initech.test", "two_factor": "auth-and-writes"}'
put users/ben '{"email": "ben@initech.test", "tokens": {"ben-session": {}}}'
put orgs/initech '{"owner": "ada", "paid": true, "members": {"ben": "developer"}, "teams": {"readers": {"members": ["ben"]}}}'
put users/ada '{"tokens": {"ada-ci": {"name": "CI", "scopes": ["@initech"], "packages_and_scopes_permission": "read-write", "bypass_2fa": true}}}'

mkdir -p hello && echo '{"name": "@initech/hello", "version": "1.0.0"}' > hello/package.json
npm publish ./hello --access=public --registry=$twin --//localhost:8084/:_authToken=ada-ci

put orgs/initech '{"teams": {"readers": {"packages": {"@initech/hello": "read-only"}}}}'
post downloads '{"package": "@initech/hello", "from": "2026-01-06", "days": [120, 95, 140], "versions": "1.0.0"}'
post clock '{"advance": "96h"}'
```

A release of another day is the clock moved there, and then a publish. A token that writes lasts 90 days at most, so a year of releases takes a few. `TestExampleWorldByRequests` tells all of [the example world](#the-example-world) so.

These work as [every twin's](server.md#setting-a-world-up) do, and answer a 204, as npm shows no ID:

| `PUT users/{name}` |  |
| --- | --- |
| `email` | Said once. Needed for a new one |
| `two_factor`, `paid` | Said once: `auth-and-writes`, `auth-only` or `""` for none, which is the default; and whether they have a paid plan |
| `tokens` | By their own strings: any word, never a real one. A [granular](#tokens) one has the members of `POST /-/npm/v1/tokens`, `name` and so on, and `expires_at`. One that has none of them but `expires_at` is a session. `null` revokes one |

| `PUT orgs/{name}` |  |
| --- | --- |
| `owner` | Who makes it. Needed for a new one |
| `paid` | Said once: whether it has a paid plan |
| `members` | Who has which role: `{"ben": "developer", "cleo": null}` |
| `teams` | By name, `null` for one that goes. `members` is all who are in it, and `packages` what it has access to: `{"@initech/web": "read-only", "@initech/api": null}` |

`POST downloads` is [below](#telling-them), and `PUT consistency` [there too](#when-a-day-lands). Dist-tags and deprecations are the API's.

### The example world

`acme`, as in [the GitHub twin's base world](base-world.md), told in [`internal/npm/world`](../internal/npm/world/world.go) with the story builder and committed as a seed, which `mise run gen` writes. It is in the container image.

| Who | Token | Can |
| --- | --- | --- |
| `owen`, who owns `acme`, which pays | `fake-token-owen`, a session | Read everything of `acme`'s. To write he is asked for a code, as is `alice` |
|  | `fake-token-dashboard`, granular | Read `acme`'s packages, `@acme/billing` too, until the end of 2026 |
| `alice`, a developer there | `fake-token-alice`, a session | Read the same |
|  | `fake-token-ci`, granular | Publish, tag and deprecate in `@acme`, and `acme-cli`, with no code, for 90 days: the most npm gives |
|  | `fake-token-ended`, granular | Nothing: it ended in September, and [a publish with it is a 404](#who-may-not-ask) |
| `bob`, in the team `readers` alone | `fake-token-bob`, a session | Read `@acme/web` and `@acme/billing`, and write his own `acme-charts` |

| Package | What happened to it |
| --- | --- |
| `@acme/web` | 13 versions. 1.1.0 was broken and is deprecated; 2.0.0 came after two release candidates, under `next`; 1.2.1 is a fix for those who stayed on 1.x, under `legacy`; 2.1.1 lacked its tables, so `latest` went back to 2.1.0 for a day; 1.x is deprecated; 3.0.0-beta.1 is under `next`. A quarter of last week's downloads are still of 1.x |
| `@acme/charts` | `acme-charts` under a new name since June, and growing. It needs `@acme/web` 2 |
| `acme-charts` | `bob`'s, deprecated whole, and still installed |
| `acme-cli` | `alice`'s own, with no scope, and a `bin` |
| `@acme/billing` | Restricted: a 404 to a stranger, and to the downloads API for everybody |

- **The clock starts where the seed ends**, on 2026-01-01 at 08:00, so npm's `last-year` is 2025, whole. The seed has the downloads of January 2026 too, which are ahead: with each day that the clock is moved there is [one day more](#when-a-day-lands).
- **The image has the command's own clock**: a second for each write, and none for a read. So every run draws the same charts, the tokens are good, and what a job publishes has a time of its own. Buildkite's twin, on such a clock, [stops at its limit of requests](buildkite.md#rate-limits); this one has no limit, and so no switch for it. What it costs is that no day ends until somebody moves the clock.
- **At the machine's time** (`--clock-run`) `fake-token-ci` has ended, and `last-week` has downloads of nothing but what the twin served itself. Take a seed of your own, or tell the tokens and the days anew.
- **To add to it**, write a chapter in `Base`. A tarball's address and hashes are its version's own, so what is there keeps them.

### Pointing npm at it

An `.npmrc` as above, in the project or the user's own, or the same by other ways:

| Where | What |
| --- | --- |
| `actions/setup-node` | `registry-url: http://localhost:8084`, and `NODE_AUTH_TOKEN` in the step that publishes. It writes an `.npmrc` with `registry` and `//localhost:8084/:_authToken=${NODE_AUTH_TOKEN}`, or `@acme:registry` with its input `scope` |
| Flags | `--registry=http://localhost:8084/ --@acme:registry=http://localhost:8084/` |
| The environment | `npm_config_registry`. A token has no variable of npm's own, as its key has the host in it: write `${NODE_AUTH_TOKEN}` in an `.npmrc` |
| The downloads API | npm's client never asks it. A dashboard's own setting for `https://api.npmjs.org` is `http://localhost:8085` |
| Docker | Publish both ports, on any of the host's: tarballs' addresses have the one that the client used. In a network of containers it is the twin's name there. Behind a proxy that changes the `Host`, [`--registry-url`](#running-it) says it |

**What a trial must not do is publish to the real npm.** The more special setting wins, and then the nearer one (`TestWhichRegistryNPMAsks`, with npm 11.19.1):

| The `package.json` has, in `publishConfig` | And these are the twin's | Then it is published to |
| --- | --- | --- |
| `registry` | `registry` in the `.npmrc` or the environment | **The package's** |
| `registry` | `@acme:registry` in the `.npmrc`, or `--registry` | The twin |
| `@acme:registry` | `--registry`, or anything in the `.npmrc` | **The package's** |
| Either | `--registry` and `--@acme:registry` | The twin |
| None, but the `.npmrc` has another `@acme:registry` | `--registry` | **The `.npmrc`'s** |

So a job gives both flags, as [`examples/npm`](../examples/npm/release/release.go) does. A token is kept by host, so one of the twin's never goes to npm; a real one in the user's own `.npmrc` does, so keep it out of the environment of a trial.

**What a job trips on**

- **npm tries a 501 again**, for over a minute before it prints it. `--fetch-retries=0`, or `fetch-retries=0` in the `.npmrc`, has it said at once.
- **A publish that is a 404** is a token that has ended, or is none: where `NODE_AUTH_TOKEN` isn't set npm sends its name, `${NODE_AUTH_TOKEN}`, as the token, and older versions of `setup-node` a placeholder [I1]. The clock moved on by 90 days ends the example world's too.
- **`npm deprecate` of what says so already is a 422**, so a job that is run again looks first.
- **In GitHub's Actions with `id-token: write`** npm tries [trusted publishing](#trusted-publishing) first. The twin's 501 to that is taken as a no, and it goes on with the token.
- **`npm install`** ends well, though its audit is a 501. `npm audit` by itself doesn't.
- **A package needs what it needs**: a dependency that isn't on the twin is a 404.

**What a dashboard trips on**

- **It takes today from its own clock**: days that are all after the twin's tomorrow are a 501 that says the twin's day. Ask for `last-week` and its like, or read the `Date` header, which is the twin's.
- **One request for all its packages**: a scoped one among several is a 400, and one that isn't there a `null`. A restricted one is a 404.
- **The slash of a scoped name** is `%2f` for versions' counts and under `/-/package/`: the twin's 501 for another says so.
- **A page that asks from a browser**: a plain `GET` of a packument, a version, a tarball or a count can be read by any page, and so can the twin's 501s. What is under `/-/` can't, as npm's wasn't seen to allow it (O015, O035). A `GET` with an `If-None-Match` or a token is first asked for by an `OPTIONS`, whose answer nobody has seen: a 501 (Q44). Ask from a backend.
- **Search** is a 501, so there is no list of an organisation's packages but `/-/org/acme/package`, of those that who asks may see.

[`npm.txt`](../cmd/npm-twin/testdata/npm.txt) has what each command of npm's comes to on the example world, and `TestFetchesOfNpmsPages` what the requests in npm's own pages do. [What npm's client lacks here](../tasks/backlog/npm-client-gaps.md) is in the order that a consumer meets it.

### Who there is

| Event | Payload | Rules |
| --- | --- | --- |
| `user_created` | `name`, `email`, perhaps `two_factor` and `paid` | By the user or the harness. `two_factor` is `auth-and-writes` or `auth-only` [D8]; left out, they have none, which is how an account begins |
| `org_created` | `name`, perhaps `paid` | By a user, who owns it (believed), or the harness, and then nobody is in it. It has a team `developers` [D15] |
| `org_member_set` | `org`, `user`, `role` | By an owner [D14]. `owner`, `admin` or `developer` [A], which npm's website calls a member. Who is new is put in `developers` [D15]. npm's invitation isn't modelled: this is one accepted |
| `org_member_removed` | `org`, `user` | By an owner [D14]. They leave its teams too (believed) |
| `team_created`, `team_deleted` | `org`, `team` | By an owner or an admin [D14]. `developers` can't be deleted [D15] [D21] |
| `team_member_added`, `team_member_removed` | `org`, `team`, `user` | By an owner or an admin [D14]. A member of the organisation [A] [D22]. Out of `developers` too [D15] |
| `team_access_set`, `team_access_removed` | `org`, `team`, `package`, `permission` | By an owner or an admin [D14]. `read-only` or `read-write` [A], of a package that is there. `developers` have `read-write` on each new one of the scope [D15] |
| `token_issued`, `token_revoked` | [Below](#tokens) | By the token's user, or the harness |

The harness may do what anybody may.

- **A name is a scope** [D23], so users and organisations share them, and none is taken twice. It is what a package's name can begin with: lowercase letters, digits, `-`, `_` and `.`, with no `.` first. The page for new accounts has letters, hyphens and digits alone [D24]; older names have more, and npm's client takes them [C]. `twin` and `anonymous` are the twin's own names for who isn't a user, and refused (twin).
- **A team's name** is lowercase letters and digits: "must be lower case and cannot contain spaces or punctuation" [D20]. Whether a hyphen is punctuation there is Q26.
- **The last owner** can't be removed [D14], nor given another role (believed), by the harness either.
- **Another role** doesn't put back in `developers` a member who was taken out (believed).
- **Not modelled, and refused by name**: a team's access to a package outside its organisation's scope, though an organisation can manage one [D25]. That a package's maintainer may give a team access, as one page says [D26] and the table of roles doesn't [D14], waits for the card of owners and access.
- **Whether somebody pays**, and their two-factor mode, are as their account began: nothing changes them yet.

### Who may not ask

An endpoint that needs an account answers a 401 to a request with no token, and, but for a publish, to one whose token isn't good: nobody issued it, it was revoked, it has ended, or it isn't for the caller's address. That comes before the twin says that it doesn't serve the endpoint, so a consumer's handling of a bad token can be tested on all of them.

| Endpoint | With no token | With a bad one |
| --- | --- | --- |
| `whoami` | `{"error":"Unauthorized"}` (O035) | The same (believed) |
| One's tokens, one's profile | No body (O036, O037) | The same (believed) |
| Making or revoking a token | `{"error":"Unauthorized"}` [A] | The same: [A] for making one, believed for the other |
| A user's document | `{"ok":false}` (O040) | The same (believed) |
| A package's trusted publishers | `{"message":"Bearer token authorization is required"}` (O043). Their two writes the same (believed; [A] has `Unauthorized`) | `{"message":"Unauthorized"}` [A] |
| What is staged, and a version's status | `{"error":"Unauthorized","message":"Unauthorized"}` (O044, O045). The rest of staging the same (believed; [A] has the message alone) | The same: [A] for staging, believed for the status |
| A publish | `{"error":"Missing \"Bearer\" header."}` [A] | **404** `{"error":"Not found"}` (reported [I1], Q27) |
| Setting or removing a dist-tag | `{"error":"Unauthorized"}` (believed: that it is a 401 is reported [I12], and no words) | The same (believed) |
| A package's access, organisations and teams | `{"error":"Missing \"Bearer\" header."}` [A]. At [the client's own addresses](#where-npms-own-is-wrong) of teams too (believed) | `{"error":"Unauthorized"}` (believed, Q27) |

- **A publish with a bad token is a 404**, as if there were no such package. npm's client then says that it "could not be found or you do not have permission to access it", and the only word of the token is the line above it, `npm notice Access token expired or revoked. Please try logging in again.`: the registry's `npm-notice`, which the client has nowhere itself and prints [C]. The twin sends both. Neither is in npm's documentation. People report them, of a publish with a placeholder for a token, in the issues of npm's client [I1], and it fits [A], where what a caller may not see is a 404. That a revoked token and an ended one are answered alike is believed. Another's reports, not something we saw: a capture would settle it.
- **A bad token's 401s have no such notice** (believed, Q27): nobody reports one there, and a notice that npm doesn't send would teach a consumer to look for it.
- **What answers nobody** asks for nothing, and a bad token there changes nothing (believed): packages, dist-tags, visibility, collaborators, a user's and an organisation's packages, search, attestations, keys, and all of the downloads API.
- **A 501 to nobody too**, as no source has the words of their 401: the `PUT` and `DELETE` of a package's revision, a tarball's `DELETE`, `logout`, changing a profile, hooks, and the exchange of an identity token, which takes no token of npm's. The card that serves one decides.
- **From an address outside the token's `cidr`** the 401 has `WWW-Authenticate: ipaddress`, for which npm's client says "Login is not allowed from your IP address" [C]. That the registry sends it for a token's ranges is believed (Q27). The address is that of the connection, so behind a proxy or a container's network it is theirs. Ranges are IPv4 [C], and a client on `::1` is in none.
- **A username and a password**, `Basic`, is a 501, only where an account is needed.
- **All of a request's body is read before it is refused**, and none is kept: npm's client sends a whole publish before it looks for an answer.

## The model

```mermaid
flowchart LR
    ci["CI, a person:<br/>npm publish"] -->|"PUT, a token"| ev["version_published"]
    st["npm stage publish"] --> sp["version_staged"] -->|"a maintainer, two-factor"| ap["stage_approved"]
    ev --> pk["packument: versions,<br/>time, dist-tags"]
    ap --> pk
    h["the harness:<br/>a run of days"] --> dl["downloads_counted"]
    tgz["a tarball is served"] --> td["tarball_downloaded"]
    dl --> dc["counts by package,<br/>version and day"]
    td --> dc
    pk --> r["registry.npmjs.org"]
    dc --> a["api.npmjs.org"]
    dc --> s["search"]
    pk --> s
```

### Causes

| Event | Actor | What it says |
| --- | --- | --- |
| `user_created` | The user, or the harness | `name`, `email`, the two-factor mode, whether they pay, and later the secret |
| `org_created`, `org_member_set`, `org_member_removed` | An owner | A scope of the same name, with a `developers` team that has everybody [D15]; roles `owner`, `admin`, `developer` [A] |
| `team_created`, `team_deleted`, `team_member_added`, `team_member_removed`, `team_access_set`, `team_access_removed` | An owner or an admin [D14] | `read-only` or `read-write` on a package [A] |
| `token_issued`, `token_revoked` | The user, or the harness | [A token](#tokens): its kind and what it may do |
| `version_published` (built) | Who published: a user, and later a trusted publisher. Not the harness: a version says who | `package`, `version`, `manifest` as sent, `tags`, `tarball` by digest, `access`, and later `provenance` by digest |
| `dist_tag_set`, `dist_tag_removed` (built) | A user who may write it, or the harness | `package`, `tag`, and the `version` that it is put on |
| `versions_deprecated` (built) | The same | `package`, and `versions`, a map of each to what is said of it, `""` to undo it. A map, as [one request can say several things](#deprecating) |
| `owner_added`, `owner_removed`, `package_access_changed`, `package_publishing_changed` | A user, with two-factor | Who maintains it; `public` or `restricted`; whether tokens may publish it |
| `version_staged`, `stage_approved`, `stage_rejected` | Whoever may stage; a maintainer, with two-factor | [Staging](#staging) |
| `issuer_declared` | The harness | A CI provider's name and public key |
| `trust_configured`, `trust_removed` | A user, with two-factor | [A trusted publisher](#trusted-publishing) |
| `version_unpublished`, `package_unpublished` | A user, with two-factor | [Unpublishing](#unpublishing) |
| `downloads_counted` (built) | The harness | [A run of days](#download-counts) |
| `consistency_set` (built) | The harness | How far npm's twin lags. So far `downloads_delay` alone, [when a day lands](#when-a-day-lands) |
| `tarball_downloaded` (built) | Whoever asked, or `anonymous` | One download of one version. Made by the twin, though a harness may tell one, and unstepped |

- **An actor is a username.** A trusted publisher is the configuration that let it in, `trust:<id>`, which every answer shows as `GitHub Actions` (O024). Nobody is `anonymous`, for a download alone (twin).
- **A publish is one event**, whichever way it came: a direct one, or the approval of a staged one, which names the staged bytes.
- **`npm deprecate` sends the whole packument back** [C], and `npm owner` its new list of maintainers. The event is what changed, worked out against what is there: [how](#deprecating).

### What is derived

| Thing | Rule | Evidence |
| --- | --- | --- |
| The package | Made by its first publish. An unscoped name is the publisher's, and always public; a scoped one belongs to its user or organisation and is `restricted` unless the publish says `public`. Said of one that is there, `access` changes it, as `npm access set status` would [C], which takes the user or an owner of the organisation [D19] | [D13] [C] |
| `versions` | In the order they were published | O024 |
| A version's manifest | As sent, but for: [what is added, taken off and put in order](#what-the-registry-does-to-a-manifest) | O010, O024, O029, O090 |
| `dist.fileCount`, `dist.unpackedSize`, `_hasShrinkwrap` | From the tarball | [R2] |
| The top of the full packument | `maintainers` are those who may write it now. `description`, `license`, `homepage`, `keywords`, `repository`, `bugs`, `author`, `contributors` and `readme`, its first 64 KiB, are the latest version's | [R2], O029. Whether "latest" is the tag or the newest is Q3 |
| `maintainers` | Who may write the package: its publisher, or those in a team of the organisation with `read-write`, which for a new package are its `developers`. The first to sign up first (twin) | [D15]; O024 has the same four, in the same order, as O039's collaborators |
| `time` | `created`, `modified` and each version's, in milliseconds | O002. An unpublished version's stays (remembered, Q4) |
| `modified` | Moves with a publish, and with a dist-tag, a deprecation and an owner | That it moves with no publish O029; a deprecation did [S]; the rest believed (Q5) |
| `latest` | On what a publish with no tag publishes, and on the first version whatever its tag. It can be on a lower version than others. It can be moved and never taken off. Tags are listed in the order they were first set, and one that was taken off and is set again is last (twin: O024's order is by nothing that was seen) | [D12] [R2], O031 |
| `_rev` | The number of changes the package has had, `-`, and 32 hexadecimal digits, made from them | The form O002; the count believed. What a change's hash is made from is the hash before it, the package, the count, and the change's kind and time: no event of another package's moves it (twin) |
| The abbreviated packument | `name`, `dist-tags`, `versions` with the members an install needs, in [R2]'s order, and `hasInstallScript` if it has one, `modified` | [R2], and the order O003, O095. Without `directories` and `_hasShrinkwrap`, which none of three versions had (O003, O095). That is weak: the one of them whose full manifest was seen has neither there either (O002) |
| A trusted publisher's `_npmUser` | `{"name":"GitHub Actions","email":"npm-oidc-no-reply@github.com","trustedPublisher":{"id":"github","oidcConfigId"}}` | O024. The `oidcConfigId` is a UUID, or one after `oidc:` (O093) |
| Who has which access | `write` or `read`, by user, of a package; and by package, of a user or an organisation | `write` O039, O041, O042; `read` [C]. The client shows them as `read-write` and `read-only`, which is what [A] has |

- **Milliseconds**: the clock has whole seconds, so times end in `.000Z` (twin).
- **IDs** (a token's key, a stage's, a trusted publisher's) are UUIDs hashed from the event's type and how many of that type came before it. Not from its sequence number, as the other twins' are: a download that is counted would move them (twin).
- **Names**: 214 characters at most, lowercase, URL-safe but for `~'!()*`, with no leading `.` [C] [D18]. One with no scope has no leading `-` or `_` either, and isn't `node_modules` or `favicon.ico` [C]. The client warns of the name of a module of node's own too, which the twin takes, as packages have them (believed). npm refuses a new unscoped name too like another [D18], by a rule it doesn't give: the twin does where `-`, `_` and `.` alone tell the two apart (Q6).

### What the registry does to a manifest

npm's client normalises a `package.json` before it sends it (a `bin` that is a text becomes an object, and so on), and the twin takes what comes. Then the registry has its turn, once, as a version is published, but for the last word on its deprecation:

| What | Evidence |
| --- | --- |
| **Adds** `_id`, `_npmUser`, `maintainers` as they are then, `_hasShrinkwrap`, `directories` if there is none, over what was sent of them; and a `dist` of its own: `shasum`, `tarball`, `fileCount`, `integrity`, `unpackedSize` | O024, O029, against what the pinned client sends. That a member of those names is written over is believed |
| **Takes off** `files` | Observed: `package.json` has it in npm/node-semver at `v7.8.6`, `v6.3.2` and `v5.7.3`, the client sends it, and none of the three has it in O024. A version of 2011 does |
| **Takes off** `readme`, which is the package's | Observed: in none of the versions seen, and the client sends it |
| **Takes off** `readmeFilename`, of what is published as `latest` | From three versions of `semver`: 7.8.6 was `latest` and lacks it, 6.3.2 and 5.7.3 weren't and have it, all from one client. The rule is believed |
| **Says** `readmeFilename` `""` of the package | O024, O029. The client stopped sending one beside the versions ([I7]) |
| **Adds** `deprecated`, and takes it off, long after: the one member of a version that [changes](#deprecating) | Where it is among the others O028; that undoing it leaves none [S] (Q35) |
| **Orders** the members of every object by the length of their names, then their bytes, as PostgreSQL's `jsonb` does | Observed of a version's own members, `dist`, a signature and `_npmUser` (O010, O024, O090); believed of what the publisher has inside theirs, as `dependencies`, which the reduction left out |
| **Before those**, in a packument: `name`, `version`, `keywords`, `author`, `license`, `_id`, `maintainers`, `contributors`, `homepage`, `bugs`. In the answer of one version `_id` and `version` are last | O024, O029, O090; O010, O028 |

- **Left out** (twin): `_npmOperationalInternal`, npm's own storage; `dist.signatures` and `dist.attestations`, until [the card that makes them](#provenance-and-signatures), so `npm audit signatures` has nothing to check yet.
- **An old copy has another order** (O002, O031): npm made it before, and hasn't since. The same package asked for with `write=true` has this one (O090). And of O024 the newest version alone has no members before the rest: the twin doesn't.
- The test that holds the twin to all of this is `TestPackagesAsNpmWasSeenToHaveThem`: it publishes the packages of the evidence and compares each file, but for a list with a reason each.

### Reading a package

| Asked | Answer | Evidence |
| --- | --- | --- |
| `GET /{package}` | The full packument, or the abbreviated one for an `Accept` that names it and doesn't prefer JSON. `ETag`, the MD5 of the body, so it has the tarballs' origin in it; `Last-Modified`, which is `modified` | O002 to O004 |
| With `If-None-Match` | A 304, by the weak comparison, of the same form alone. `If-Modified-Since` isn't looked at | O006 to O008; weak and lists are HTTP's |
| With `write=true` | The same body with no `ETag` nor `Last-Modified`, never a 304 | O090; that it is never a 304 is believed |
| `GET /{package}/{version}` | One version, by number or by tag, with no `ETag` | O010, O011 |
| `GET /{package}/-/{name}-{version}.tgz` | The bytes, whole or a range, with the MD5 of them as `ETag` | O078; the `ETag`'s make is believed |
| `/-/package/{package}/dist-tags/{tag}` | A 405, whether or not there is one: it is only written | O016 |
| `/-/package/{package}/dist-tags`, `…/visibility`, `…/collaborators` | The tags; `{"public":true}`; access by user, `write` or `read` | O015, O038, O039 |
| `/-/user/{user}/package`, `/-/org/{org}/package` | Access by package. An organisation has `write` on those of its scope. A user isn't an organisation: 404, and npm's client asks for the user's then [C] | O041, O042; the 404's words believed |

- **What a caller can't see isn't in an answer**: a restricted package is a 404 in each, as one that isn't there, and in no list. A [granular token](#tokens) that isn't over a package sees of it what nobody would (believed).
- **A packument is put together, not made.** Each version is written as it is published, in both forms but for its address, and again if it is deprecated. What is read of the projection while the twin is held is the versions that changed since the last time; hashing all of it and sending it come after. The pieces are kept in memory, up to 256 MB of them, the least lately asked for dropped first. `BenchmarkPackument` measures it.

## Download counts

`api.npmjs.org` shows how often a package was downloaded on each day of UTC, and each version over the last seven. All of it is built.

### Telling them

```sh
curl localhost:8084/__control/downloads -d '{"package": "@acme/web", "from": "2025-01-01", "days": [120, 131, 40, 38, 155], "versions": {"1.4.0": 9, "1.3.2": 1}}'
```

- **`days` are downloads of `from`, the day after it, and so on.** A year is 365 numbers, about 2 KB, so a hundred packages with a year each are a hundred requests. A run is at most 1,100 days, which is more than any answer shows, and a day at most 10¹² downloads (twin).
- **`versions` shares each day out by weight**: here nine to one, to whole numbers, the largest remainders first and then the later version. What a package has is the sum of what its versions have, which is npm's own arithmetic: both sums were equal to the last digit (O060, O086, and O076, O087). So it can't say one without the other. A single version may be a text in place of the map: `"versions":"1.4.0"`.
- **They add up.** The event is a cause, "these downloads happened", so two for one day are both counted, and a correction is a new world.
- **A day may be ahead of the clock.** No answer has it until the clock has passed it, so one event can also tell the year to come.
- **Refused**: a package or a version that isn't there; downloads on a day before one of the versions was published, though a day of none may be; a negative number; a day before 2015-01-10, which npm never counted. So a year with a dozen releases in it is a dozen runs, or one shared among the versions that were there throughout. Once a version can be unpublished, one that is keeps what was told up to that day.
- **The story builder makes the numbers**, for a test or a seed. The seed has only what came out, so nothing is drawn as it is done:

```go
w.Downloads("@acme/web", "2025-01-01", 365,
	story.Daily(1200).Weekends(0.3).Growing(1.5).Noise(7).
		Spike("2025-06-03", 8).            // a mention somewhere, and the week it takes to pass
		Flood("2025-09-01", 3, 40_000))    // a bot, the same on each of three days
```

It gives each day to the version `latest` was on at its end, a run for each stretch. Many who install a package have an older version: for that, `Adopted` takes the weights of each stretch.

**The twin's own**: each `GET` of a tarball that is answered 200 is a `tarball_downloaded`, before its bytes are sent. A `HEAD`, a 304 and a request for part of one aren't. That npm counts the 200s of its logs is remembered, of a page of its blog [R1] that wasn't read here (Q7); that it counts mirrors and robots too was said by somebody of npm's [W3], so a package that people don't know of has hundreds on its first day [I20] [W3], and the twin invents none of them.

### Reading them

| Rule | Evidence |
| --- | --- |
| A period is `last-day`, `last-week` (7 days), `last-month` (30), `last-year` (365), a date, or two with a colon, both included. Anything else is a 400 | [R1], O059 to O063, O070, O071 |
| The named ones end on the last day that [has landed](#when-a-day-lands) | [R1], O059 |
| A day that hasn't landed, asked for by date, is 0 | O065, O066 |
| An end after tomorrow is tomorrow | O065; why tomorrow isn't known |
| A start before 2015-01-10 is that day | [R1], O067 |
| A start more than 18 months before the end is 18 months before it, with no word of it: the same day of that month, 549 days for 2026-12-01 | [R1], O068. Counted from the end as it was cut, and the last of a month that is too short (2024-02-29 for 2025-08-31): believed |
| Dates the wrong way round are a 400; one date twice is that day | O069; the second believed, as the refusal's words, `end date > start date`, could be read otherwise (Q40) |
| All of it before 2015-01-10, or after tomorrow: a 501, as nobody has seen what npm answers | Q41 |
| `range` has every day, those with nothing as 0, and those before the package was | O065, O067: `semver` was four years old, so the zeros there are of days that weren't counted. A package's own first days are believed |
| `point`: `downloads`, `start`, `end`, `package`. `range`: `start`, `end`, `package`, and `downloads` as a list of `{"downloads","day"}`. `start` and `end` are what was used, not what was asked | O059, O063, O068 |
| With no package, the total of every package the twin has, restricted ones too, and no `package` | The shape [R1], O064; the total (twin) |
| Several names with commas: a map in the order they were asked for, `null` for one that isn't there. One that is asked for twice is there once (believed). A name that is empty, as after a comma too many, is a 501 (Q45) | [R1], O073, O074 |
| Of several, a scoped one is a 400, and so are 129 names or 366 days. The days are those left once the end and the start are cut (believed), and there is no cut to 18 months | [R1], O075, O084, O085 |
| Which of several faults is told: the period's, then a scope, then too many names, then too many days, then a package that isn't there | Believed |
| By version: `{"package","downloads":{"<version>":n}}`, for `last-week` alone, whose names are in the order of their bytes | [R1], O086 to O088. That a version nobody downloaded is left out is believed (Q9) |
| By version a scoped name needs its slash as `%2f`; elsewhere either will do | [R1], O087; O076 |
| A package that isn't there: a 404 by itself, `null` among several, no versions by version | O022, O073, O089 |
| Every answer, a refusal too, has a `Request-Id` and the headers of CORS: `Access-Control-Allow-Origin`, `-Allow-Headers`, `-Allow-Methods` and `-Expose-Headers`. One that may be cached, any but a 400, has `Cache-Control` for five minutes and `Expires` too | O022, O059 to O089 |

**A package that is**

- **new** is there from its publish, with 0 until its first day is over (believed, Q42). A person was shown 0 for one in 2018 [W2], and another had its publish day's own downloads two days later [I20].
- **restricted** isn't there for anybody: the API has no way to say who is asking, and a token changes nothing (believed, Q43). In the total it is counted.
- **deprecated** is counted as any (believed): a deprecation is a word in a manifest, and people go on installing it.
- **renamed** is two packages. npm renames nothing: people publish under a new name and deprecate the old one, and each has its own history. A dashboard that wants one line adds the two.

Search shows a week's and a month's too, from its own copy: its numbers for `semver` were 5% off the API's in the same minutes (O050, O060). The twin's are to be the same, unless a consistency setting has search lag.

### When a day lands

Days are UTC's. The page has the counts of a day made "once per day, soon after UTC midnight", and `last-day` as "usually yesterday, but if stats for that day have not yet landed, it will be the day before", and likewise "the last 7 available days" and the rest [R1]. O059, at 16:22, had yesterday. No source has the hour (Q8).

So **a day lands at midnight**, and a harness that wants it later says by how much:

```sh
curl -X PUT localhost:8084/__control/consistency -d '{"downloads_delay": 21600}'
```

Until six in the morning `last-day` is then the day before yesterday, all named periods and the versions' week end there, and yesterday by date is 0. It holds from then on, for every day, up to a week late (twin); 0 is the default. What people have met too, in the issues of npm's website, is a `last-day` that is yesterday and 0 for every package [W1], and days that never got their counts [W4]: tell those as days of 0.

## Tokens

| Kind | From | What it may do |
| --- | --- | --- |
| **Granular** | npm's website, or `POST /-/npm/v1/tokens` | What it says, and never more than its user may [D1] |
| **Session** | `npm login` | What its user may, and the only kind that reads tokens, organisations and teams [A] |
| **Exchanged** | [A trusted publisher's](#trusted-publishing) identity token, for one package and an hour [A] | What its configuration says |

A **granular** token has [A] [D1] [D2]:

- `packages_and_scopes_permission`: `no-access`, `read-only`, `read-write`, or `read-write-stage-only`, over at most 50 `packages` and `scopes`, or all;
- `orgs_permission`: `no-access`, `read-only`, `read-write`, over at most 50 organisations. It is for managing them, and gives no right to publish their packages;
- `expires`: 90 days at most with write and 7 if not said; with read alone, no most, and 30;
- `bypass_2fa`, off unless said, and `cidr`, the addresses it may be used from.

It is `npm_` and 36 letters and digits, and a list shows the first eight characters and the last four [A]. A revoked one stops at once: npm says "up to an hour" on one page [D3] and "immediately" on another [C], so the hour is to be a consistency setting (Q10).

**As an event**, `token_issued` has the `token`, its `user` and its `kind`, `granular` or `session`. A granular one also has a `name`, perhaps a `description`, `bypass_2fa` and `cidr`, and says what it may do under the names above. `expires_at` is a time.

- **The token is any word** of up to 255 letters, digits, `_`, `.` and `-`, kept as it is written: a fixture, never a real one, as [GitHub's](server.md#tokens) are. One that npm made is taken too, and an older one, which is a UUID. **Write none of either shape in this repository**, in a seed, a test or a page (the copy of npm's own description, `specs/npm/npm.json`, has npm's examples, and stays as npm has it): GitHub's push protection takes it for somebody's and refuses the push. `alice-ci` reads better anyway, and a test of the real shape puts it together as it runs.
- **What isn't said is npm's default** [A]: `read-only` for packages and scopes, or for organisations, if any is named, and `no-access` if not; an end after 7 days with write, and 30 without. So a token of a seed ends on the simulated clock, as npm's would. It lasts a day at least [D1] and 90 at most with write [A]. A permission over organisations counts as write too (believed).
- **Refused as npm's API refuses it** [A]: no name, no access to anything, a permission over nothing, over 90 days. And more than 50 of a kind [D1].
- **`packages` of `["*"]`** is all that the user has [A]. A scope may have its `@` or not [C], and has to be somebody's; an organisation has to be one the user is in (believed: npm's website offers those). A package need not be there (believed).
- **`cidr` is IPv4 ranges**, as npm's client refuses others [C].
- **A session** says no more than its end, if it has one. npm's "have limited expiration" [A], and how long isn't said: one that doesn't say lasts (twin, Q28).
- **Not enforced**: 1,000 tokens for a user [D1].

## Who may do what

**Reading.** Anybody reads a public package, whatever they send. A restricted one is read by its owner, its collaborators, and members of a team that has it [D13]. To anybody else it is a 404, like one that isn't there (believed: npm's client words its 404 as "could not be found or you do not have permission" [C]).

**Writing** takes write on the package, through being its owner or in a team with `read-write`, and then what the token allows:

|  | Session, or granular without bypass | Granular with bypass | Granular, stage only | Exchanged |
| --- | --- | --- | --- | --- |
| Publish (built) | With a code [D7] | Yes, unless the package disallows tokens [D7] | 403 `E_STAGE_REQUIRED`, whether it bypasses or not [A] [D1] | If `createPackage` [A] |
| Stage | Yes, no code [C] | Yes | Yes | If `createStagedPackage`; always, for one made since 2026-09-03 [D4] |
| Move a dist-tag (built) | With a code, of who has `auth-and-writes` [C] | Yes | Yes [D1], likewise | If `manageDistTags` [A] |
| Deprecate (built) | The same [D8] | Yes (believed) | Yes [D1], likewise | No [D4] |
| Unpublish, owners, access, teams, organisations, tokens, trust | With a code [D1] [A] | 403 [A] | 403 if it bypasses | No [D4] |
| Approve or reject a stage | With a code [A] | With a code [A] | With a code [A] | No [D4] |

- **A code is asked for by the action**, and by the user's mode: `auth-and-writes`, the default, or `auth-only`, where writes to packages aren't in the list [D8]. Yet "all packages now require two-factor authentication or a granular token with bypass" to publish [D7], so a publish always asks. With `auth-only`, or with no two-factor at all, a dist-tag and a deprecation need no code: npm's client says of a tag that "if you have two-factor authentication on auth-and-writes then you'll need" one [C]. That who has none may is believed (Q11).
- **A user with no two-factor** can't publish with a session, nor with a token that doesn't bypass it: 403 [`Two-factor authentication or granular access token…`](#what-a-publish-is-refused-with), reported.
- **Organisations**: an owner manages members, an owner or an admin teams and their packages, and any member makes packages in the scope [D14].
- **`restricted` needs a paid plan**: 402 without one [C]. An unscoped package is never restricted [D19]. A user or an organisation says in its event whether it pays. That a reader of one has to pay too [D27] isn't modelled.

## Publishing

`PUT /{package}` with one version's manifest, its tags, `access` and the tarball in base64, and a Sigstore bundle beside it if there is provenance [A] [C]. It is read [as a stream](packages.md#npms-model), as GitHub's is. The bundle is text in the JSON, where the tarball is base64, and is told by its name, `web-1.0.0.sigstore`: that is how the client sends one ([C], and npm 11.19.1's own code), and that npm's registry goes by the name is believed.

- **Built**, but for provenance: a publish with a bundle is a 501. A body with no tarball is [a deprecation](#deprecating), sent to the same address.
- **The caller is let in twice**: before the body is read, and as the event is appended, since a tarball may take minutes. All of a body is taken, whatever the answer. The tarball goes to the store as it comes, and is there still if the event is then refused: no package names it.
- **Answer**: 200 `{"success":true}` [A].
- **Then it is there**, in every read. npm validates a version for some time first (`validating` [A]), and its cache may be five minutes behind (`max-age`, and two revisions at once: O002, O090). Both are consistency settings, off by default.
- **A version is never taken twice**, though it was unpublished [D9].
- **The client asks first**: `npm publish` reads the packument, and refuses a version that is there or lower than the highest without a tag [C]. So the registry's own answer to one shows with `--force`, or to another client.

### What a publish is refused with

In this order, which is believed, but that what the body says by itself (not JSON, of another package, a tag on another version, too large) comes before what the state has to be asked. Everything is `{"error":"…"}`, believed too: npm's client prints it whatever it is in. Each records nothing.

| Why | Answer | Evidence |
| --- | --- | --- |
| No token, a bad one, one for other addresses | [401, 404 and 401](#who-may-not-ask) | [A], [I1] |
| A name no package may have | 400, in the twin's words | (twin) (Q14) |
| A scope nobody has | 404 `Scope not found` | reported, 2020 [I4] |
| A new package in another's scope; a restricted one that the caller can't see | 404 `Not found` | [A] has the status |
| Another's package that the caller can see | 403 `You do not have permission to publish "web". Are you logged in as the correct user?` | reported, 2020 and 2022 [I3] |
| A token that isn't over the package, or only reads | 403 `You may not perform that action with these credentials.` | remembered |
| A token that only stages | 403 with `E_STAGE_REQUIRED` | the code [A] [D1]; the rest (twin) |
| No bypass, and the user has no two-factor | 403 `Two-factor authentication or granular access token with bypass 2fa enabled is required to publish packages.` | reported, 2025 and 2026 [I5] |
| No bypass, and they have it | 401, `www-authenticate: OTP`. With an `npm-otp`, a 501 until the twin has codes | [A] [C]; the words remembered |
| A body that isn't a publish of the package | 400 `Bad Request: ` and why | `Bad Request` alone is reported (npm/cli#2248); why is the twin's |
| `--access` changed by who may publish and doesn't own the scope | 403, as another's package | the rule [D19]; the answer believed |
| No scope, and `restricted` | 400 `Can't restrict access to unscoped packages.` | the rule [D19]; the words are the client's own, which asks first [C] |
| Restricted, and the scope doesn't pay | 402 `You must sign up for private packages` | the status [C]; the words remembered |
| A version that isn't one, a tag that is a range or on another version | 400, in the twin's words. npm's client refuses a range itself | [A] for the other version |
| A version that is there | 403 `You cannot publish over the previously published versions: 1.0.0.` | reported many times, 2019 to 2025 [I2] |
| A name too like another | 403 `Package name too similar to existing package react-dom` | reported, 2026 [I8]; when, Q6 |
| A manifest or a tarball that doesn't fit | 400, in the twin's words | (twin) |
| A tarball of 200 MiB or more, a manifest of 4 MiB | 413 `Payload Too Large` | reported, 2022, for a tarball of 229.9 MB [I6]; the limits (twin) (Q16) |

**One place judges**: `pkgdomain`'s `Check` says each with an error of its own, for a line of a seed too, and `registry/publish.go` has one table from those to a status and words. What it says before the token's part is a function that `Check` calls first (`MayPublish`), so that the handler can ask it with no body yet.

### Dist-tags

`PUT /-/package/{package}/dist-tags/{tag}` has the version as a JSON string, and `DELETE` no body [C]. npm's client asks for the list first, and refuses by itself a tag that could be a range, one that is on that version already (a warning, and it ends well), and the removal of one that isn't there [C]. So what follows of those shows to another client.

| Asked | Answer | Evidence |
| --- | --- | --- |
| A tag put on a version, or taken off | 201 `{"ok":"dist-tags updated"}` | [S]: npm's client reads nothing of it (Q24) |
| One put where it is, or taken off where it isn't | The same, and nothing is recorded: no `modified`, no `_rev`, no `ETag` moves | The answer [S]; that nothing moves is the twin's |
| `latest` taken off | 400 `must have a "latest" dist-tag` | The 400 reported [I11]; the words [S], which had them in a 403 (Q31) |
| A version that isn't there | 400 `tag points to invalid version: next` | The words [S], likewise a 403 there; the status as `latest`'s (believed) |
| A tag that is a range, or can't be in an address | 400, in the twin's words | That they "will be rejected" [C] |
| A body that isn't a JSON string | 400, in the twin's words | (twin) |
| Of a package that isn't there, or isn't to be seen | 404 `"Not Found"` | As the list's, O020 (believed) |
| Of another's, or with a token that only reads | 403, in [a publish's words](#what-a-publish-is-refused-with) | The 403 reported [I12]; the words believed |

- **A range is anything that npm's `semver` reads as one**: `1.x`, `v1.4`, `1.0.0`, and also `x` alone.
- **`latest` may go to a lower version** (O031), and what the package says of itself (description, readme, keywords) is then that version's.
- **Setting all the tags at once**, which the old registry had [S] and npm's client doesn't use, is no endpoint of the twin's.

### Deprecating

`npm deprecate` has no endpoint of its own [C]. It reads the packument with `write=true`, writes `deprecated` into each version in the range, prereleases too, and sends all of it to `PUT /{package}`. `npm undeprecate`, or an empty text, writes `""`. No range reaches the registry. If no version is in it, nothing is sent.

```mermaid
sequenceDiagram
    participant A as Ann
    participant N as The registry
    participant B as Bob
    A->>N: GET /web?write=true
    B->>N: GET /web?write=true
    A->>N: PUT /web, 1.0.0 deprecated
    N-->>A: 200, and versions_deprecated
    B->>N: PUT /web, 1.1.0 deprecated, and nothing said of 1.0.0
    N-->>B: 400 deprecations must be strings
    B->>N: GET /web?write=true, and PUT again
    N-->>B: 200, and both hold
```

**What each version says**, against what it says now:

| Sent | Then | Evidence |
| --- | --- | --- |
| Another text | It is deprecated with it | [C] [D11] |
| `""`, where there is one | It no longer is, and has no member `deprecated` | [D11]; no member [S] (Q35) |
| **None, where there is one**; or a value that is no text | 400 `{"success":false,"error":"deprecations must be strings"}`, of all of it | Reported from 2020 to 2026, and once with a plain `PUT` taken apart [I9] |
| The same | Nothing |  |
| The same, or no text, of every version | **422 `Unprocessable Entity`**: nothing is new | Reported [I10]. When is inferred (Q32) |
| No such version in the body, which is there | It is left as it is: it was published since | [S], where the `_rev` is an old one |

- **So a packument is good until somebody else deprecates.** The second of two people is refused if the first deprecated a version that theirs has no text for, and nothing of theirs is recorded. The first holds, and theirs does once it is read again and sent. The old registry took the second, and lost the first [S].
- **An older text wins if it is sent later.** What a packument has is what is said, so one that was read before a text was changed, or taken off, puts the old one back (believed). That may be several texts in one request, and so in one event.
- **What was published since isn't deprecated**, by `npm deprecate web "…"` for all versions neither.
- **`npm deprecate` twice with the same text fails** the second time, with that 422: a CI job that repeats itself ends with an error, and the version is deprecated. The reports fit: npm's client of the time sent the packument though no version was in the range, which the reporters' ranges had none of, or theirs was deprecated already.

**`_rev`** is in the body, as it is all sent back. A stale one is no reason to refuse: npm's registry was made so that there is "no 409 PUTGETPUT dance" [S]. The twin goes by it for one thing, to tell what is old from what is a change:

| Changed in the body | With the `_rev` there is now | With another, or none |
| --- | --- | --- |
| A version's manifest, but for its text; a version that isn't there; a member that no packument has (`access`, `users`) | 501, by name | The same: age explains none of them |
| Tags, times, maintainers, the readme and the like; a version that is missing | 501, by name | Left as they are: they may have moved since |

- **The 501s are the twin's** (Q34). npm's registry may do something with each, as the old one put tags where the body had them, and took out the missing versions if the `_rev` was the last [S]. npm's client sends none of those here: a version is taken out at `/-rev/` [C].
- **Maintainers move no `_rev`** when a team or its organisation changes them, so a packument read just before that is a 501 too, until it is read again (twin).
- **A tarball's address** may be at any origin, as long as its path is the version's.
- **A body may be 256 MiB** (twin). On two cores of a busy machine a packument of 20 MB is deprecated in about a second, and `BenchmarkPackument` measures it.
- **Two writes at the very same time** are a 409 on npm, `Failed to save packument. A common cause is if you try to publish a new package before the previous package has been fully processed.` [I13]. The twin takes one after another, so it has none of that yet (Q36).

### Staging

`POST /-/stage/package/{package}` takes the same body and answers with a `stageId` [A] [C]. A maintainer lists, looks at, downloads, approves or rejects it. An approval publishes the version, with an `approver` in what search shows of its publisher (O093).

- A staged version holds its number: it can't be published, nor staged again, until it is rejected [C].
- Staging a package that isn't there makes it, with a public placeholder at `0.0.0-stage` [D5].
- `GET /-/package/{package}/version/{version}/status` is `staged`, then `published`; `deleted` once unpublished [A]. `validating` and `blocked` need npm's scanner: a harness may say so with an event, later.

### Trusted publishing

```mermaid
sequenceDiagram
    participant J as A CI job
    participant N as npm twin
    Note over N: trust_configured: this repository, this workflow file
    J->>N: POST /-/npm/v1/oidc/token/exchange/package/web<br/>Bearer the CI's JWT
    N->>N: signed by a declared issuer, in date,<br/>for this audience, claims match a configuration
    N-->>J: 201, a token for an hour and this package
    J->>N: PUT /web, with that token
    N-->>J: 200, version_published by trust:<id>
```

- **A configuration** is `github`, `gitlab` or `circleci` with claims: for GitHub the `repository`, the workflow's file name and perhaps an `environment`, and what it permits [A]. Up to 10 a package [D4], though the API's description still says one, with a 409 for a second (Q12).
- **It expires** if nothing is published through it for 2 days after it was made [D4], which is a [deadline](event-log.md#a-deadline).
- **The audience** is `npm:registry.npmjs.org` [A]. npm's client asks GitHub for one named after the registry it talks to [C], so the twin takes its own host's name too (twin).
- **From a self-hosted runner** it is refused [D4], which GitHub's token says in `runner_environment` (remembered).
- **What isn't told apart**: npm answers 401 or 404 for the exchange [A], and its client drops the reason and goes on with no token [C]. The twin's log says why (twin).
- **From the GitHub twin**: its Actions runs have no identity tokens yet. Once they do, its issuer's key is one more `issuer_declared`, and nothing here changes.

### Provenance and signatures

- `dist.signatures` has an ECDSA P-256 signature of `name@version:integrity` [D17], by a key the twin makes from its seed. Go signs the same bytes to the same signature when given no random source (RFC 6979), so the same script has the same.
- A publish with a bundle [D6] gets `dist.attestations`, and `/-/npm/v1/attestations/…` has the bundle and npm's own of the publish (O033). The twin's own has no entry in a transparency log, so a full check of it fails, and that is said in the refusals (twin).
- The bundle's subject has to be this package, this version and this tarball's SHA-512, or it is a 400 (believed).

### Unpublishing

The rules need time and downloads, which a simulation has [D9] [D10]:

| Rule |  |
| --- | --- |
| Within 72 hours of the package's publication | If no other package of the registry depends on it |
| After them | If none does, it had fewer than 300 downloads in the last week, and one maintainer |
| A name whose package was unpublished whole | Can't be published for 24 hours |
| A version | Its number is never free again |

What is left of a package is Q4: npm's client looks for `time.unpublished` in its packument [C].

## Search

`GET /-/v1/search?text=…&size=…&from=…` [A].

- **Matches**: the words of `text` in the name, the description, the readme and the keywords [D16]. `keywords:`, `maintainer:` and `author:` narrow [R3], the first two O052, O093. `scope:` is documented [R3] and finds nothing (O051): the twin finds nothing too. `not:`, `is:` and `boost-exact:` are refused by name (Q13).
- **Out**: a package that is deprecated whole [D9] [D11], and one that isn't public.
- **Order** (twin): the package of that very name, then by how many of the words the name has, then downloads of the last week, then the name. `searchScore` falls in that order, and its size means nothing.
- **Pages**: `size` is 20 if not said and 250 at most, in silence [R3], O056. `from` past the end is an empty page with the true `total` (O052).
- **Each object** has `downloads`, `dependents`, `updated`, `searchScore`, `package`, `score` with three ones, and `flags.insecure` 0 [A], O050. `dependents` was a string in most and a number in the rest: the description says a number, and the twin sends that.
- **A new package may take two weeks to appear** [D16]: a consistency setting.

## Refusals and their order

The order is believed, but for its first two steps. The first three are built, and of a publish [all of them](#what-a-publish-is-refused-with), of a dist-tag and of a deprecation.

1. A path that no source has: 501, in the words of the twin.
2. What can be told from the path alone: a version that isn't exact, on the status endpoint, is a 400 before anybody is asked who they are [A], O046.
3. No credential where one is needed, or one [that isn't good](#who-may-not-ask): 401, but for a publish with a bad one, a 404. Then an endpoint that isn't built: 501.
4. A package that isn't there, or that the caller can't see: 404 [A]. One that they see and can't write to: 403 [I3].
5. What the token may not do, stage only among it: 403. [D1] has a stage-only token told so whether or not it bypasses two-factor.
6. A code that is missing or wrong: 401 with `www-authenticate: OTP` [A].
7. The package's own setting: 403.
8. The body: 400. The version is there: 403 [I2], and for a stage 409 [A].

| Refusal | Answer | Evidence |
| --- | --- | --- |
| A package that isn't there | 404 `{"error":"Not found"}` | O018, O019 |
| Its dist-tags, or one version of it | 404 `"Not Found"` | O020, O021 |
| A version that isn't there | 404 `"version not found: 9.9.9"` | O013 |
| No credential, or a bad one | 401, [by endpoint](#who-may-not-ask) | O035 to O045 [A] |
| A version that isn't exact, of its status | 400 `{"error":"version must be an exact semver version","message":"version must be an exact semver version"}` | O046 |
| A bypass token at what it may not do | 403 `{"error":"Granular access tokens that bypass two-factor authentication may not perform this action. For more info, visit: https://gh.io/npm-gat-bypass2fa-deprecation"}` | [A] |
| Stage only | 403, with `E_STAGE_REQUIRED` in the message | [A]; the rest of the words Q14 |
| A code is needed | 401, `www-authenticate: OTP`, and for a client that says `npm-auth-type: web`, `authUrl` and `doneUrl` | [A] [C] |
| A version that exists | 403 `You cannot publish over the previously published versions: 1.0.0.` | [I2]; the same words are the client's own [C] |
| The exchange | `OIDC token exchange error - ` and `bad request`, `unauthorized` or `package not found` | [A] |
| A bad period, too many names | The 400s of [downloads](public-npm.md#downloads) | O069 to O071, O075, O084, O085 |
| A dist-tag, a deprecation | [Dist-tags](#dist-tags), [Deprecating](#deprecating) |  |
| `GET` of what is only written | 405 `{"code":"MethodNotAllowedError","message":"GET is not allowed"}`, with `Allow` | O016 |

**Refused by name (501)**, before anything is recorded: every surface [left for later](#the-surfaces); a packument that [changes more than its deprecations](#deprecating); `Basic`, which npm's client sends for `_auth`; an account's own endpoints; search's other qualifiers.

**Faults** are the twin's own, by path, on either origin: too many requests, 502, 503, an answer cut off, a count that hasn't landed. npm's 429 wasn't seen, and documentation has only `{"message":"Too Many Requests - Rate limit exceeded."}` for staging [A] (Q15). The windows and hit counts are what [runner rules](../tasks/done/311-script-runner-rules.md) take out of GitHub's faults.

## What moves out of GitHub's registry

### npm's documents

Built: `internal/npmdoc`, which both twins may import, and which a lint rule lets import `blob` and no twin.

- **It gives reasons, not words.** What can't be read is a value: a `BodyRefusal`, a `ManifestRefusal` or a `VersionReason`, each with its own list of reasons, so a twin's `switch` is told by the linter which it lacks. GitHub's words, K numbers among them, are in `pkgdomain/npm.go` and `registry/npm/body.go`.
- **`Read(body, store, Limits)`** gives a publish's document and its attachments, in their order, each with its size and hashes. The twin says how many it takes, how large, how much of the rest is held, and which are text (`Provenance`, for what npm's client sends). None is in the store until the twin commits it.
- **A `Manifest` is read a member at a time**, as a `package.json` can have anything in it: GitHub's twin refuses a `license` that is an object (K37), and npm's need not look.
- **`ParseName` takes a name with a scope or without.** That GitHub's has to have one is GitHub's.
- **`ForInstall`** is the members an install needs, without `directories` and `_hasShrinkwrap`, which npm's registry leaves out (O003, O095). GitHub's twin asks for both, as npm's description has them (K13).
- **`npmpack`** makes tarballs and manifests for stories and tests, and **`npmtest`** is the real `npm`, for a registry of the scopes named, or of every package.

| File | What moved | What stays GitHub's |
| --- | --- | --- |
| `internal/eventlog/pkgdomain/npm.go` | The grammars of names, versions, tags and ranges; `Dist`, `DistHash`; the reading of a manifest and its `dist` | That a name must have a scope; 256 MB; `SourceRepo`, which links a repository; which gaps are K15 or K37 |
| `internal/github/registry/npm/body.go` | The stream reader: one JSON document, its attachments decoded to the store as they come. It gives what the document says, with any second attachment | `publish`: one version, one attachment, the package of the URL, and the event |
| `internal/github/registry/npm/packument.go` | The object that keeps its order, `wantsShort`, the media types, the times' form, a manifest with its tarball's address replaced, the list of members an install needs, `hasInstallScript` | `full` and `abbreviated`: which members the top has |
| `internal/eventlog/pkgdomain/pkgnpm/pkgnpm.go` | The builder of tarballs and manifests | `Publish`, which makes GitHub's event |
| `internal/github/registry/npm/npmtest/npmtest.go` | All of it | Nothing |

- **Not moved**: `registry/npm/npm.go`, `installs.go`, `publishes.go`, `events_npm.go`, `pkgproj/apply_npm.go`, `access.go` and `tickets.go`. They are GitHub's scopes, tokens, words and [redirect](packages.md#where-blobs-come-from). npm serves a tarball itself (O078).

### What a third twin shares

Built. The GitHub and Buildkite twins stand on each but for `control.Beside`, which GitHub's doesn't use, `internal/restdesc`, which GitHub's has no use for, and `Holding`: GitHub's API has [a wrapper of its own](server.md#answering) around the same `Buffer`.

| Piece | Where | For npm's twin |
| --- | --- | --- |
| Deciding while holding the twin, and streaming without it; a stored blob as an answer | `origin.Origin.Run`, `Blob`, `Whole` ([answering](server.md#answering)) | A tarball, which npm serves itself (O078), and a publish's body. GitHub's count of requests, request ID and faults (`registry.Origin.Front`) stay GitHub's |
| An answer held in memory | `origin.Origin.Holding`, `origin.Buffer` | Everything small, on both origins |
| `/__control` beside an API | `control.Beside` | The registry's origin. `control.ReadBody` holds 32 MB at most and reads all of it first, so it can't be around a publish |
| Signed addresses | `signed.Key` | None planned: a tarball needs no redirect |
| Flags of the seed and the clock, and the stop | `command.Seeded`, `command.Serve` ([a twin's command](server.md#a-twins-command)) | Two `Server`s, one for each origin |
| A statement that has to change one row, a stored time read | `projection.ExecOne`, `ScanTime` | Its projections. Buildkite's use them too, and GitHub's has its own |
| A story's log and cursor | `storyline.Line` | Under its builder |
| A description, and bodies held against it | `internal/restdesc` | Both files: npm's, and [ours](#the-description). For npm's it also takes a value of one shape or another, and holds a text to its form |

- **The lint rule** lets `internal/npm` and `cmd/npm-twin` import the engine, `npmdoc` and `restdesc`, and no twin.
- **What npm's evidence says of GitHub's twin**: nothing is changed by it. GitHub's packuments remain K13's question, as GitHub isn't npm.

## The description

Two files in `specs/npm/`, both OpenAPI 3.0, are what npm's API is held to be, on both of its origins.

| File | What | Who changes it |
| --- | --- | --- |
| `npm.json` | npm's own description, as its page has it but for a logo | `refresh.sh update`, and nobody by hand |
| `ours.yaml` | What that lacks: packuments, versions, tarballs, dist-tags, who is asking, signing in, attestations, keys, and all of the downloads API. And what it says otherwise than was seen | By hand |

**npm's.** `api-docs.npmjs.com` is one page with the description inside it, OpenAPI 3.0.3, version 1.0.0, last changed on 2026-11-30. There is no address for the file alone, so `pins.env` has the page's hash and the copy's.

- **Its terms**: `info.license` in the description itself says MIT, with a link to its text, and names no copyright holder. Nothing else on the page states terms. So it is copied with that statement and the MIT text beside it (`specs/npm/LICENSE`). OpenAPI has that member for "the exposed API", so it is npm's word for the description only as far as the two are one: that is a reading, and nobody was asked.
- **npm's logo isn't copied**: the page has it in the description, and it is a trademark, with [a policy of its own](https://docs.npmjs.com/policies/logos-and-usage).
- **The rest of npm's documentation isn't copied.** The documentation's text is CC BY 4.0, the client's source under the Artistic License 2.0, and the registry's repository states no licence. They are cited.
- **When the page changes**: `specs/npm/refresh.sh diff` says what, an operation or a value to a line with where it is, and `update` copies it. Both refuse a page whose licence is another. Then the tests of `internal/npm/spec` name what of ours no longer goes with it.

**Ours.**

- **It wins, status by status.** An endpoint that both have is npm's, under npm's ID, but for the answers, the body and the parameters that ours has. Each such difference says what was observed (`x-differs`).
- **Everything says where it is known from**: `x-seen` has the numbers of the evidence's files, which for an answer are all of them; `x-from` a source by the letters used here; `x-believed` why nobody has it. What a source has and the evidence hasn't (`x-absent`), and what each object seen had and need not (`x-optional`), say why.
- **A schema is closed**, but for a version's manifest and what the client reads of a user. Of a manifest, the members that were seen and are the publisher's own are listed (`x-publishers`).
- **`required` is what every object seen had**, but for those with a reason.
- **A refusal's body is an example of its answer**, as it was seen, in every member and word. The words of one that wasn't aren't made up.
- **An answer nobody knows is `default`**, and says why (`x-unknown`): the client reads nothing of most successes (Q24).
- **The publish that npm's client sends** is described from its source and from what the pinned npm sent.

#### Where npm's own is wrong

Or was not what was seen:

| npm's description | What is so | Evidence |
| --- | --- | --- |
| Collaborators, and an organisation's packages, need a session | Nobody is answered, of what is public | O038, O039, O042 |
| Access is `read-write` or `read-only` | `write` or `read`. The other words are what the client shows | O039, O042 [C] |
| Visibility is a map of packages | `{"public":true}` | O038 |
| `dependents` is a number | A text in most results | O050 |
| A 401 for one's tokens has a body, that for a package's trust says `Unauthorized`, those of stages and of a version's status have one member | None; other words; both `error` and `message` | O036, O043 to O046 |
| A publish's `_id` has the version, its `length` is that of the base64, and its provenance is base64 | The name alone; the tarball's bytes; text | [C] |
| A package's `access` is made `private`, and a stage's is `public` or `private` | The client sends `restricted`, and `null` where nobody said | [C] |
| A package is taken from a team by a `DELETE` with no body | The body names the package | [C] |
| A token is asked for with `cidr` and `token_description` | `cidr_whitelist` and `description` | [C] |
| A team is deleted, and its members are, at `/-/org/{org}/{team}` | The client asks at `/-/team/{org}/{team}` (Q23) | [C] |

### The route table

`internal/npm/route/routes_gen.go` is made from both by `mise run gen`: each endpoint with its origin, its ID and where it is documented. `route.New(origin)` finds which one a request is for, with the names in its path unescaped, and as a handler answers a 501 with the twin's own words, which npm's client shows: `not implemented: getsearch (GET /-/v1/search)`. A path that no source has is a 501 too, as what npm answers there wasn't seen.

- **`-` is no package's name** in a path, as npm's own endpoints are under it; nor is a scope alone.
- **A `HEAD` is its path's `GET`**, and a slash at the end is ignored (believed; an example in [R5] has one).
- **Every endpoint that npm's client asks for is in it**, of 12.2.3 and of the pinned 11.19.1. What a source names and has no route is in `ours.yaml`, with why (`x-left-out`): `/-/all`, the change feed's host, and hosts that aren't npm's.

### What holds it to the evidence

`compare`, in `internal/npm/spec`, goes both ways: each of the [78 answers](public-npm.md) against its endpoint's status, type, headers, schema and, for a refusal, its words; and each thing that ours says against the answers, or against a source. It also takes what the pinned npm sends, which `testdata/sent.json` has and a test holds the real npm to: a run of each command that needs neither a person nor an installed project. `mistakes_test.go` breaks ours one way at a time, to show that each kind is seen.

**What it doesn't see**: free text (summaries, descriptions, reasons); a source cited wrongly, or no more, for what was seen as well; the addresses in `x-sources`. What the evidence hasn't got (an install's rarer members, a day by day total, signing in) is held against lists in `facts_test.go`, written from the sources again: that is our reading twice, and catches a slip and not a misreading. npm's own description isn't held to anything where nothing was seen of it, which is most of it: publishing, stages, tokens and teams.

## Evidence

- **What there is**: [78 anonymous requests](public-npm.md), of public packages. [The description](#what-holds-it-to-the-evidence) is held against them, and a test of each card compares the twin's answer with the file's: the members, types and statuses, and for a refusal every byte. `internal/npm/seen` reads them, with what the reduction added taken out and what it left out marked.
- **Offline**: the real `npm`, pinned, as an oracle ([what each command comes to](../cmd/npm-twin/testdata/npm.txt)): publish, view, dist-tag, deprecate, search, access, stage. The flake's is 11.19.1. Staging needs 11.15 and dist-tags by a trusted publisher 11.21 [D12].
- **What captures would take**, by role, each from [configuration](capture-plans.md#configuration):

| Role | Who or what | For |
| --- | --- | --- |
| `maintainer` | An npm user with two-factor, who owns a new organisation | Everything that writes |
| `member` | A second user, a developer there | Who may do what |
| `outsider` | A third, with nothing | What a stranger is told |
| `ci-token`, `stage-token`, `read-token` | Granular tokens of the maintainer's, a week long | Each column of [who may do what](#who-may-do-what) |
| `workflow` | A public repository with a workflow and `id-token: write` | Trusted publishing, provenance |

A plan publishes under one scope, packages whose readme says they are a test, and unpublishes within the 72 hours. The version numbers stay used.

## Open questions

Until a question is settled, the last column holds.

|  | Question | What is known | Until then |
| --- | --- | --- | --- |
| Q1 | What does a restricted package answer to a stranger: a 404 as one that isn't there? And what `Cache-Control` has it to who may read it? | [A] says so of a version's status | 404, the same. `public`, as any |
| Q2 | Does the registry write over a `_npmUser`, `maintainers` or `directories` that was sent, take `readmeFilename` off only what is `latest`, and put the publisher's own objects in its order? | [What was seen](#what-the-registry-does-to-a-manifest) of three versions and the client's requests | It does; but `directories` stays as sent |
| Q3 | Is the top of a packument the version `latest` is on, or the newest? | [R2]: "from the latest version published" | The one `latest` is on |
| Q4 | What is left of an unpublished version, and of a package unpublished whole? | The client reads `time.unpublished` [C] | The version's `time`; a packument of `_id`, `name` and `time` with `unpublished` |
| Q5 | What moves `modified`? | It moves without a publish: O024, O029. In the old registry a deprecation moved it, and a tag didn't [S] | A tag, a deprecation, an owner, not a download |
| Q6 | When is a name too like another? | [D18] says it is refused. That `-`, `_` and `.` don't count is remembered. More than that does: `audio-encode` was refused for `audio-decode` [I8] | Refused where only those three characters differ, and else allowed |
| Q7 | What counts as a download: an anonymous one, a repeat, a part of a file? | [R1] refers to a post on npm's old blog, not read, which is remembered to say each 200 of a tarball. Mirrors do count [W3] | Each whole 200 |
| Q8 | When does a day land, and do all packages' at once? | "Soon after UTC midnight" [R1]; by 16:22 (O059) | At midnight, all at once, or [as much later as is set](#when-a-day-lands) |
| Q9 | Does the list by version have versions with none? | All 122 of `semver` were there, the least with 34 | Left out |
| Q10 | How long does a revoked token work? | "Up to an hour" [D3], "immediately" [C] | Not at all |
| Q11 | Does a dist-tag other than `latest` need a code? The client's page says yes [C], an old one no [R6], and the list of what `auth-and-writes` asks for has no tags [D8]. And may who has no two-factor move one? | Open | Yes, with `auth-and-writes`. Yes |
| Q12 | How many trusted publishers may a package have? | 10 [D4]; one, with a 409 [A]. The page says the change was rolling out | 10 |
| Q13 | What do `is:`, `not:` and `boost-exact:` do now, and why does `scope:` find nothing? | [R3], of the old search | Refused by name; nothing |
| Q14 | The words of a publish's refusals: stage only, a bad name or tag, a token that isn't over the package, not paying, a code | [The table](#what-a-publish-is-refused-with) has whose each is. `"name" … Bad Request` and `Invalid request` are all that was reported of a 400 | Those, or the twin's own that say what is wrong |
| Q15 | A 429's body and headers on each origin, and the limits | Not seen in 78 requests | A 429 with `{"error"}` and `Retry-After`, believed |
| Q16 | How large may a publish be? | Not in the pages read. A tarball of 229.9 MB was a 413 in 2022 [I6] | Under 200 MiB |
| Q17 | What do downloads of an unpublished package answer? | Open | The counts there were |
| Q18 | Does `Last-Modified` follow the copy or the change? | One or two seconds after `modified`: O002, O024 | `modified`, to the second |
| Q19 | On which day in January 2027 does a granular token stop publishing, and what does it answer? | [D1] gives the month | [As today](#what-is-the-owners) |
| Q20 | Do npm's webhooks still exist? | Documented [R5], and gone from the client [C] | Refused by name |
| Q21 | What does the change feed have in it now? | [R4], of a CouchDB that is gone | Refused by name |
| Q22 | Does an endpoint under `/-/package/` take a scoped name with its slash as it is? | A packument does (O095), and [A] says that these need `%2f`. npm's client always sends `%2f` | It is no endpoint the twin knows |
| Q23 | Do both addresses of a team's members answer, [A]'s `/-/org/{org}/{team}/user` and the client's `/-/team/{org}/{team}/user`? And of deleting a team? | The client can't work without its own | Both have a route |
| Q24 | What do a success of a dist-tag's `PUT` and `DELETE`, of `/-rev/`, of a logout and of a deprecation answer? | The client reads nothing of them [C]. The old registry's of a tag [S] | [A]'s `{"success":true}` for what goes to `PUT /{package}`, and the old one's for a tag; the rest is the card's that serves it, labelled believed |
| Q25 | When has the publisher of a search result an `actor`, `{"name","type":"user","email"}`? | On one of 15 that were kept, which nobody approved and no CI published (O094) | Left out |
| Q26 | May a team's name have a hyphen? | "Cannot contain spaces or punctuation" [D20] | No |
| Q27 | What is a bad token told where [A] has only `Missing "Bearer" header.`, and one used from another address? | For a publish, reports of a 404 with a notice [I1]; for the rest, nothing, nor whether their 401s have the notice. For the address, a class of error in the client [C] | For a publish 404 and the notice, for the rest 401 `Unauthorized` and no notice; a 401 with the challenge `ipaddress`, of a publish too |
| Q28 | How long does a session last? | "Have limited expiration" [A] | What its event says, or for good |
| Q29 | In which order are dist-tags, collaborators and a user's packages listed? | O024 has `legacy`, `latest`, `latest-6`; O039 the order of `maintainers`; O041 none that is known | Tags as they were first set, people as they signed up, packages as they were made |
| Q30 | May who isn't in `developers` read a restricted package they made in their organisation? | [D13] gives access to teams alone, and [D15] a new package to `developers` | No |
| Q31 | What is said to who takes `latest` off, or tags a version that isn't there? | A 400 of the first [I11], with no words; the old registry's words, in a 403 [S]. In 2016 a tag went on a version that wasn't there (npm/npm#11002) | 400s, with those words |
| Q32 | When is a deprecation a 422 `Unprocessable Entity`? | Six reports from 2018 to 2026 [I10]. In those that say enough, no version's text was new. One says that the text was there afterwards | When nothing is new |
| Q33 | Does a packument asked for with `write=true` lack `deprecated`? | In July 2026 one had none, where the plain one had 40, in the same minute; others say it passes after a quarter of an hour, or from another address [I9], as an old copy would. If so, `npm deprecate` fails with the 400 until the copy is new | It has it. An old copy is for the consistency settings |
| Q34 | What does npm do with a packument that has other tags, or lacks a version, or has another manifest? | What the old registry did [S] | A 501, by name |
| Q35 | Does undoing a deprecation take the member off, or leave `""`? | Off, in the old registry [S] | Off |
| Q36 | When are two writes at once a 409? | Two publishes "in quick succession" [I13] | Never |
| Q40 | Is a period of one date twice taken? | The refusal of dates the wrong way round is `end date > start date` (O069) | It is that day |
| Q41 | What does a period that is all before 2015-01-10, or all after tomorrow, answer? | Each end is moved by itself (O065, O067), which would leave them the wrong way round | A 501 that says so |
| Q42 | Is a package that was published today a 404 to the downloads API, until it has a count? | 0 in 2018 [W2]. By version, one that nobody has is no 404 (O089), so that table at least knows nothing of packages | It is there, with 0 |
| Q43 | What does the downloads API say of a restricted package, and of one to who may read it? | It has `Authorization` among the headers it allows (O059), and no page has a word of a token | A 404, as one that isn't there, to everybody |
| Q44 | What does an `OPTIONS` answer, on each origin? The downloads API's answers name the methods and headers it allows (O059), `If-None-Match` and `Authorization` among them, and the registry's the origin alone (O002) | Open | A 501 |
| Q45 | What does a list of packages with an empty name, `web,`, answer? | O073 has `null` for a name that is no package's | A 501 that says so |

## Sources

Read 2026-12-26 and 27.

- **[A]**: `https://api-docs.npmjs.com/`, whose description was read whole (SHA-256 of the page `e49ed618…a4b4f346`).
- **[C]**: `github.com/npm/cli` at `7acc3775`, npm 12.2.3: `lib/commands` (`publish`, `unpublish`, `deprecate`, `owner`, `dist-tag`, `token`, `stage`, `trust`, `view`), `lib/utils` (`oidc`, `auth`, `get-identity`, `error-message`), `workspaces/libnpm*`, `node_modules/npm-profile` and `npm-registry-fetch`, `mock-registry`, and the commands' pages in `docs/lib/content/commands`. `ours.yaml` has C11 for the pinned 11.19.1, where the two differ.
- **[D*n*]**: pages of `docs.npmjs.com`, from their source, `github.com/npm/documentation` at `c8e4e53d`.
- **[I1]**: `github.com/npm/cli/issues/8976`, read 2026-12-27: the report has the 404 of a `PUT`, its words and the notice, and a comment lays it to `actions/setup-node`'s placeholder for `NODE_AUTH_TOKEN`. `#8730` has the same answer. Both are what people say.
- **[I2]** to **[I8]**, read 2026-12-27, are what others reported of the registry's answers to a publish, in the same place: [I2] `#4927`, and `#6693`, `#3617` and `#8286`; [I3] `#1269` and `#5517`; [I4] a comment on `#1637`; [I5] `#9268`, and a comment on `#8869`; [I6] `#4794`; [I7] `#4252` and `#1475`, of `readmeFilename`; [I8] `#9134` and `#9188`. [I9] to [I13], read likewise, are of dist-tags and deprecation: [I9] `#9803`, which has the request taken apart, and `#2282`, `#3449`, `#3838`, `#3839`; [I10] `#2581`, `#7982`, `#9795`, and in `npm/registry-issue-archive` `#301` and `#313`, in `npm/www` `#417`; [I11] `#8490`; [I12] a comment on `#8547` of the 401, and `npm/registry-issue-archive#359` of the 403; [I13] `#7109`. For the cards to come: a version that was unpublished is a 400 `Cannot publish over previously published version "1.0.0".` (`#3076`, `#5058`, `#8194`), a package a day too early a 403 `web cannot be republished until 24 hours have passed.` (`#8860`), and one that is staged a 409 (`#9889`).
- **[I20]**: `github.com/npm/cli/issues/9991`, of 2026-09-16: a package published on the 13th had 289 downloads on the 13th and 18 on the 14th, by `/downloads/range/`.
- **[W1]** to **[W4]**: issues of `github.com/npm/www`, npm's website, read 2026-12-27, all of 2017 and 2018. [W1] `#280` and `#293`; [W2] `#432`; [W3] `#270`, with the answer of somebody who wrote for npm; [W4] `#424`.
- **[S]**: `github.com/npm/npm-registry-couchapp` at `5a47400a`, of March 2020: `registry/updates.js` and `validate_doc_update.js`, and its tests. It was "a core part" of npm's registry, and by then "only a small part". Nobody says what of it is still so, and its statuses aren't: it has a 403 where a 400 is reported now.
- **`actions/setup-node`** at `ebcb37d8`, read 2026-12-27: `src/authutil.ts`, for the `.npmrc` that it writes.
- **npm/node-semver** at `v7.8.6`, `v6.3.2` and `v5.7.3`: the `package.json` of three versions in O024.
- **[R*n*]**: files of `github.com/npm/registry` at `ae49abf1`, last changed in May 2024 and mostly much older.

|     | Page                                                                    |
| --- | ----------------------------------------------------------------------- |
| D1  | `about-access-tokens`                                                   |
| D2  | `creating-and-viewing-access-tokens`                                    |
| D3  | `revoking-access-tokens`                                                |
| D4  | `trusted-publishers`                                                    |
| D5  | `staged-publishing`                                                     |
| D6  | `generating-provenance-statements`                                      |
| D7  | `requiring-2fa-for-package-publishing-and-settings-modification`        |
| D8  | `about-two-factor-authentication`                                       |
| D9  | `policies/unpublish`                                                    |
| D10 | `unpublishing-packages-from-the-registry`                               |
| D11 | `deprecating-and-undeprecating-packages-or-package-versions`            |
| D12 | `adding-dist-tags-to-packages`                                          |
| D13 | `package-scope-access-level-and-visibility`                             |
| D14 | `org-roles-and-permissions`                                             |
| D15 | `about-developers-team`                                                 |
| D16 | `searching-for-and-choosing-packages-to-download`                       |
| D17 | `about-registry-signatures`, `verifying-registry-signatures`            |
| D18 | `package-name-guidelines`                                               |
| D19 | `changing-package-visibility`                                           |
| D20 | `creating-teams`                                                        |
| D21 | `removing-teams`                                                        |
| D22 | `adding-organization-members-to-teams`                                  |
| D23 | `about-scopes`                                                          |
| D24 | `creating-a-new-npm-user-account`                                       |
| D25 | `about-organization-scopes-and-packages`                                |
| D26 | `managing-team-access-to-organization-packages`                         |
| D27 | `about-private-packages`                                                |
| R1  | `docs/download-counts.md`                                               |
| R2  | `docs/responses/package-metadata.md`                                    |
| R3  | `docs/REGISTRY-API.md`                                                  |
| R4  | `docs/REPLICATE-API.md`, and `docs/follower.md`, whose text wasn't read |
| R5  | `docs/hooks`                                                            |
| R6  | `docs/user/authentication.md`, `docs/user/profile.md`                   |

**Not read**: npm's old blog, which says what a download is and why names are refused; its website; `replicate.npmjs.com`; the text of GitHub's own pages on tokens that npm's link to.
