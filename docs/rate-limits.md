# Rate limits and conditional requests

> How the twin spends and reports GitHub's rate-limit budgets on REST and GraphQL, what a GraphQL query costs, the node limit, and REST's ETags, `Last-Modified` and 304s, with the evidence from `captures/20261201T083900Z-limits`.

Budgets are rows that requests use up, like the [fault](faults.md) counters: the table `budgets` (`internal/ratelimit`), changed only while the server holds the twin, in serialised request order, and by no write. A budget nobody has spent from is full. Time is the simulated clock, so a test moves a window to its reset by moving the clock. [`/__control/rate-limits`](server.md#control-plane) turns all of it off: no request spends anything then, every budget reads full, and a [fault rule](faults.md) still says that one has run out. On again, every budget is full.

```mermaid
flowchart LR
    req[request] --> auth[authenticate]
    auth --> meter["budget.Meters.For<br/>whose budget"]
    meter --> refuse{"cost > remaining?"}
    refuse -- yes --> limited["403 / RATE_LIMITED<br/>with the budget's headers"]
    refuse -- no --> serve[serve]
    serve --> spend["spend, X-RateLimit-* headers"]
```

## Whose budget

| Caller | Budget keyed by | Core | GraphQL |
| --- | --- | --- | --- |
| No token | the client address | 60 an hour | 0 (anonymous GraphQL is a 403) |
| A user's token | the user | 5000 | 5000 points |
| The App's bot | the bot (the twin's token names no installation) | 5000 (believed) | 5000 (believed) |
| A GitHub Actions [job's token](actions.md#job-tokens) | the repository, all its jobs together | 1000 (documented) | 1000 (documented) |

`GET /rate_limit` lists GitHub's resources in GitHub's order: 15 for a user, 5 for an anonymous caller (`code_search`, an alias of `core`, then `core`, `graphql`, `integration_manifest`, `search`). `search`, `source_import`, `code_scanning_autofix`, `dependency_snapshots`, `dependency_sbom` and a user's `code_search` reset each minute, the rest each hour. `core`, `graphql` and `search` are spent: a search (`GET /search/users`, `GET /search/repositories`) costs 1 on `search`, not `core` (captured: `X-RateLimit-Resource: search`, 30 a minute for a token and 10 anonymously). An installation's limits are believed from GitHub's docs: no capture has an App persona yet.

`twin.Config.RateLimits` overrides limits (`ratelimit.Raised` raises core, GraphQL and search for every caller), for a harness that reads more than an hour (or a minute, for search) of twin time allows. The package and agreement tests raise them; the budget tests don't.

## Windows (observed)

- A window opens at the first spend and resets 3600 s (or 60 s) later. Before it opens, `reset` is now plus the period.
- Every REST request costs 1 on `core`, including 404s and 400s. `GET /rate_limit` costs nothing. So does `GET /octocat`, whose headers report a core budget with nothing used and a window starting now, whatever the caller has spent (captured: org-users; an anonymous caller's is believed the same). A 304 costs nothing for a token and 1 for an anonymous caller.
- A request the budget can't pay for gets the primary rate limit in [the fault's shape](faults.md#effects-and-their-evidence): 403, and for GraphQL a 200 with `RATE_LIMITED` and no data, with the exhausted budget's headers. It spends nothing.
- 401s and unknown routes carry no rate-limit headers, on GitHub and the twin.
- GitHub keeps two counters per resource (its resets differ and its counts interleave), and its counts include traffic outside a capture. The twin keeps one and counts only its own requests, so the replay compares the headers' presence, limits and resources, and declares the counts.

## GraphQL cost (observed)

Worked out from the document before it runs (`internal/github/graphql/cost.go`):

- A connection is a field of a `*Connection` type with `first` and `last`. Each is one request for every item its parent connections can return, and up to its page size times that many nodes.
- `cost` is the requests divided by 100, rounded half up, and at least 1: 150 requests cost 2, 149 cost 1. `nodeCount` is the sum of the nodes. A fragment counts each time it's spread.
- `rateLimit` alone spends nothing, though its `cost` reads 1. `rateLimit(dryRun: true)` costs the query, spends nothing, and answers only `rateLimit`: the rest of the query isn't run.
- A query that doesn't parse or validate costs 1. So does `EXCESSIVE_PAGINATION`, which still runs (its `nodeCount` counts the 101).
- `rateLimit.used` and `remaining` include this query's cost.

**Node limit.** Over 500,000 nodes the query is refused before it runs, with `type: MAX_NODE_LIMIT_EXCEEDED`, no `data`, and a cost of 1 (0 on a dry run):

- If one connection is over by itself: "By the time this query traverses to the reactions connection, it is requesting up to 510,000 possible nodes which exceeds the maximum limit of 500,000.", with the connection's location.
- Otherwise, if the total is over: "This query requests up to 510,100 possible nodes which exceeds the maximum limit of 500,000.", with no location.

Three levels of 100 are 1,010,100 nodes, so a consumer (and the twin's agreement tests) nests smaller pages.

## Conditional requests (observed)

Every successful REST `GET` (`internal/github/rest/conditional.go`):

| Header | Value |
| --- | --- |
| `ETag` | A hash of the body, the viewer, the API version and `Accept`. It changes exactly when the body does and differs between viewers, as GitHub's does. Weak (`W/`) where GitHub's is (below), strong otherwise |
| `Last-Modified` | The resource's `updated_at`: a pull request (also on its `/files` and `/commits`), a repository (not `pushed_at`), a user (`/user`, `/users/{user}`) and an organisation (captured 2026-12-01); a ref and the refs lists, the repository's, with `X-Poll-Interval: 300` (captured, `git-rest`). Other lists have none |
| `X-Poll-Interval` | 60 on the [events feed](events-feed.md#reading-it) (believed), and 300 on the lists of refs, above |
| `Cache-Control` | `private, max-age=60, s-maxage=60`; `public, ...` anonymous; `no-cache` on `/rate_limit`, which has no ETag |
| `Vary` | `Accept, Authorization, Cookie, X-GitHub-OTP, Accept-Encoding, Accept, X-Requested-With`; anonymous `Accept, Accept-Encoding, Accept, X-Requested-With` |
| `Accept-Ranges` | `bytes`, anonymous only (from GitHub's shared cache) |

- `If-None-Match` is compared exactly, against each tag in a list, and `*` matches. `W/` in front of a strong tag is a 200.
- Otherwise `If-Modified-Since`: a 304 if `Last-Modified` isn't after it (the same second and a future date are 304s). Which wins when both are sent is RFC 9110's rule (believed).
- A 304 has no body and keeps `ETag`, `Last-Modified`, `Cache-Control` and `Vary`. It drops `Link`, and for a token also `Content-Type` and `X-GitHub-Media-Type`. An anonymous 304 keeps both on GitHub, but Go's server deletes `Content-Type` from every 304 (declared).

**Weak ETags** (`conditional.go`'s `weakTag`), from every capture's 3,036 tagged answers (2026-12-08):

- Anonymously, a 200 with a body longer than a few bytes has a weak tag: 52 of 52 (organisations, repositories, users, every list with items, issues, comments, labels, milestones, git objects, `GET /` and its `HEAD`, `GET /meta`), with a `Content-Length`, so it comes from GitHub's shared cache, not from streaming. The empty ones (`[]`, `{"names":[]}`: 16) are strong. GitHub's boundary is somewhere between 12 bytes and 255 (a label); the twin's is 20 bytes, nginx's default `gzip_min_length` (nginx weakens a strong tag when it compresses), which is a guess at the mechanism (believed). A pull request (`pulls/get`) is the exception: strong in every media type (6 of 6).
- With a token, a non-empty list of pull requests (`pulls/list`) is weak, streamed with no `Content-Length` (30 of 31, as alpha and charlie in seven captures); everything else is strong (2,916 of 2,918). Admin's one `pulls/list` read was strong and two of 319 `issues/get` reads were weak: no rule tells them apart, declared (nothing to fix).
- A weak tag sent back as `W/"x"` is a 304 (captured: limits 024, root 006). A token's 304 sends the strong form `"x"` (limits 024: no body, so nothing streamed); an anonymous one, from the cache, keeps `W/"x"` (root 006), as it keeps `Content-Type`. The strong form of a weak tag sent back is a 200, as `W/` in front of a strong one is (believed: GitHub compares tags exactly).

**Declared, not modelled:** GitHub's `Last-Modified` on a pull request sometimes stays at an earlier `updated_at` after a bump the body already shows. The anonymous `GET /rate_limit` comes from GitHub's edge (`Server: fasthttp`) with other headers.

## Invitations

GitHub limits how many invitations an organisation makes in 24 hours: 50, or 500 "if the organization is more than one month old or on a paid plan" ([set-membership's description](https://docs.github.com/en/rest/orgs/members#set-organization-membership-for-a-user); the 50 is captured, the 500 believed). The twin works out which from the organisation's creation, its plan and the clock (`InvitationBudget`), unless the harness set one limit for all with `PUT /__control/limits` `{"invitation_rate_limit": N}` (an `invitation_limits_set` event; `GET /__control/limits` shows it, null until then). An invitation and a role change count, through either `POST /orgs/{org}/invitations` or `PUT /orgs/{org}/memberships/{username}` (believed: the captured 403 comes from the role change); cancelling doesn't. Each counts for 24 hours on the simulated clock. Once the organisation has made N in the last 24 hours, the create is 422 "Over invitation rate limit" and set-membership 403 "You have exceeded the organization invitation rate limit of N per 24 hours" (both captured, card 049). The limit is a handler's check, not the domain's: an invitation in a seed or through `/__control/events` counts and is never refused.

A repository has its own limit, 50 invitations in 24 hours (`orgdomain.RepoInvitationLimit`; [add-collaborator's description](https://docs.github.com/en/rest/collaborators/collaborators#add-a-repository-collaborator), believed). Every invitation sent counts, accepted, declined and cancelled ones too (believed); an organisation's member is added without one, so doesn't. The 51st is 422 "Validation Failed" (the description's 422 is for when "validation failed, or the endpoint has been spammed"; the wording is open). This too is a handler's check, and the harness can't change it.

The same event sets the invitation lifetime, `invitation_lifetime` in seconds: GitHub's invitations expire after 7 days (`orgdomain.OrgInvitationLifetime`), and 0 means they never do. It is read when asked, so a change applies to the invitations already made. The base world sets 0 ([base world](base-world.md)), as its invitation is from 2025.

## Replay

The normaliser keys ETags by their tag (`{{etag:3:weak}}`). A recorded `If-None-Match` sends the twin's latest tag for GitHub's (`{{etag:3}}`), and an `If-Modified-Since` that was a `Last-Modified` sends the twin's moment for it, so the 304s are replayed, not assumed. ETags aren't bound as strictly as IDs, since GitHub's change with fields the twin doesn't serve. Bodies are compared before headers, so a lagging `Last-Modified` diverges alone. See [fidelity](fidelity.md).

## Not modelled

- An installation's budget scaling with repositories and users, and any App capture ([backlog](../tasks/backlog/app-rate-limits.md)).
- Code search and the other resources' spending: the twin serves none of their operations.
- Budgets of another size, from the command line or `/__control`: only `twin.Config` sets them ([backlog](../tasks/backlog/app-rate-limits.md)).
- Secondary rate limits from real load: they come only from [scripted faults](faults.md).
