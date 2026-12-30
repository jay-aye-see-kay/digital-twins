# Faults

> How a harness scripts GitHub's failures through `/_twin/faults`: rules that are events, how calls are matched and counted, each effect's shape and its evidence, and what replay means when firings depend on requests.

A consumer meets GitHub's failures (rate limits, gateway errors, timeouts) at exactly the points a test chooses, with no change to the consumer: no special headers, no randomness. The harness scripts a **rule**; the twin counts the calls that match it and answers the ones in its window with the fault instead of the real response.

```mermaid
flowchart LR
    h[harness] -->|"POST /_twin/faults"| ev["fault_scripted event<br/>(the one append function)"]
    ev --> proj[(fault_rules, projection)]
    req[API request] --> ex["exclusive: lock"]
    ex --> m{"MatchFault:<br/>every matching rule counts,<br/>oldest in window fires"}
    proj --> m
    m -->|fires| f["GitHub's failure shape<br/>internal/github/faults"]
    m -->|none| api[GraphQL or REST handler]
```

## Scripting a rule

```sh
curl -X POST localhost:8080/_twin/faults -d '{
  "method": "GET", "path": "/repos/{owner}/{repo}/pulls",
  "after": 2, "times": 1,
  "effect": "secondary_rate_limit", "retry_after": 30
}'
```

The third matching call gets a secondary rate limit; the calls before and after it get the real answer.

| Field | Meaning |
| --- | --- |
| `path` | A pattern of the request's path, query string ignored. A segment `*` or `{name}` matches one segment, a final `**` any number (none included); other segments match their own text, ignoring case. A trailing slash is ignored. `/graphql` matches every GraphQL call |
| `method` | An upper-case HTTP method, or left out for any |
| `registry` | `container` or `npm`: requests to that [package registry](#registries) instead of the API, by `path`, with effects of their own |
| `git` | [Git's requests](#git) instead of the API's, by repository, with effects of their own |
| `webhook` | Webhook deliveries instead of calls, with effects of their own: [webhooks](webhooks.md#faults-and-disorder) |
| `operation` | A GraphQL operation name instead of `path`: the request's `operationName`, or the name of the document's only operation. Exact (GraphQL names are case-sensitive). Anonymous operations and documents that don't parse have no name |
| `after` | Matching calls to let through first (default 0) |
| `times` | Matching calls to fault after those; left out, every one after |
| `effect` | `primary_rate_limit`, `secondary_rate_limit`, `content_creation_limit`, `repository_creation_limit` (GraphQL only), `timeout`, `bad_gateway`, `service_unavailable`, or GraphQL's [`graphql_error` and `query_timeout`](#graphql-errors) |
| `status` | The effect's other allowed status: 429 for a rate limit (default 403), 504 for a timeout (default 502), 502 for a `query_timeout` (default 200) |
| `retry_after` | A secondary limit's `Retry-After`, or a registry's `too_many_requests`', in seconds (default 60) |
| `reset_after` | How many seconds after the clock's now a primary limit's `X-RateLimit-Reset` is (default 3600) |
| `error` | A `graphql_error`'s [`path`, `type` and `message`](#graphql-errors) |
| `over_nodes` | Makes a `query_timeout` the [size rule](#the-size-rule) |
| `at` | Optional: when the rule starts. A time after the clock's now schedules it, like any event |

What a [link to a job's logs](actions.md#logs) leads to is a call too, at `/_logs/**`, and what one to [an artifact](actions.md#artifacts) does, at `/_artifacts/**`, and one to [a release's asset](domain-releases.md#downloads), at `/_release-assets/**`.

So the nth call is `{"after": n-1, "times": 1}`, the next N calls `{"times": N}`, and every call from the kth on `{"after": k-1}`.

| Endpoint |  |
| --- | --- |
| `POST /_twin/faults` | Script a rule: appends a `fault_scripted` event and answers as `POST /_twin/events` does (`{"appended": [event]}`; the event's `seq` is the rule's ID, 0 if scheduled). 400 for a body it can't read or an unknown field, 422 for a rule the log refuses |
| `GET /_twin/faults` | `{"rules": [...]}`: the rules in force, oldest first, each with `id`, `at`, its fields, `matched` (calls or deliveries it matched) and `fired` (those it faulted). A scheduled rule isn't listed until the clock reaches it |
| `DELETE /_twin/faults` | Clear: appends a `faults_cleared` event, which removes every rule before it. A rule scheduled for later is after it, so it stays |

`POST /_twin/events` with a `fault_scripted` or `faults_cleared` line does the same as the first and last; only the harness (`twin`) may cause them.

## Matching and counting

Which calls a window holds, and which rule wins, is `internal/engine/rules`, shared with [runner rules](runners.md).

- A rule counts the calls it matches **from when it is in force** (recorded, so visible at the clock's now), in the order the twin serialises requests under its one mutex. Every API request is counted once, before the handler; control-plane requests never are.
- **Every** matching rule counts a call, whether or not it faults it, so one rule's window doesn't depend on another. Of the rules whose window holds the call, the **oldest** (lowest ID) fires. Rules come from SQL in ID order, so nothing depends on map order.
- A fault **replaces** the request: the handler doesn't run, so nothing it would read or do happens. The response still gets GitHub's constant headers and the next `X-GitHub-Request-Id`.
- The fault is matched **before authentication**. A rate limit names the caller; a token the twin refuses is treated as no token, since the fault answers instead of the 401 (a choice, not observed).
- Two of [GraphQL's effects](#graphql-errors) differ: a `graphql_error` runs the query, and a size rule is matched once the query has run.
- The GraphQL body is read before the lock is taken, to find the operation name, and handed on to the handler unchanged.

## Effects and their evidence

Each shape names its source: **captured** is in `captures/`, **believed** is from GitHub's docs or its well-known messages and stays believed until recorded. The [test org](test-org.md) must not be used to provoke secondary limits, 5xx or timeouts; those shapes will only become known if GitHub happens to send one during a capture.

| Effect | REST | GraphQL | Evidence |
| --- | --- | --- | --- |
| Primary, no token | 403 (or 429), `API rate limit exceeded for <ip>. (But here's the good news: ...)`, the `#rate-limiting` docs URL, no `status` key; `X-RateLimit-Limit: 60`, `Remaining: 0`, `Used: 60`, `Resource: core` | 403, the same message; `Limit`, `Remaining` and `Used` all 0, `Resource: graphql` | GraphQL **captured** (`reads` 006 and 065; the twin's own answer to an anonymous GraphQL call is the same function). REST believed: the docs' 60 an hour, the captured message |
| Primary, token | 403 (or 429), `API rate limit exceeded for user ID <id>. If you reach out to GitHub Support for help, please include the request ID <id>.`, `rate-limits-for-the-rest-api` docs URL, `status`; `Limit: 5000`, `Remaining: 0`, `Used: 5000`, `Resource: core` | **200**, `{"errors": [{"type": "RATE_LIMITED", "message": "API rate limit exceeded for user ID <id>."}]}`, no `data`; the same headers with `Resource: graphql` | Believed: the docs say REST is 403 or 429 with `Remaining: 0`, and GraphQL a 200 with an error. `Limit: 5000` is captured on every authenticated read. An App's bot is named by `installation ID`, its first installation's (the twin can't tell which a token is for) |
| Secondary | 403 (or 429), `You have exceeded a secondary rate limit. Please wait a few minutes before you try again. If you reach out to GitHub Support for help, please include the request ID <id>.`, the `#about-secondary-rate-limits` docs URL, `status`; `Retry-After` | The same (the docs allow 200 or 403) | Believed: the docs give 403 or 429, a message naming the secondary limit, and `Retry-After`. No `X-RateLimit-*`: on GitHub they report the primary budget, which isn't modelled |
| Content creation (`content_creation_limit`) | 403 only, from inside the API: after routing, credentials, version and media type, with that operation's scope, version, deprecation and media type headers, the primary budget's `X-RateLimit-*` (one spent), and no `Retry-After`. `You have exceeded a secondary rate limit and have been temporarily blocked from content creation. Please retry your request again later. For more on scraping GitHub ... please include the request ID <id> and timestamp <YYYY-MM-DD hh:mm:ss> UTC.`, `documentation_url` the path `/rest/overview/rate-limits-for-the-rest-api#about-secondary-rate-limits` without a host, `status` `"403"`. It comes before the write's own checks: a second creation of a name already taken got it, not the 422 | Answered up front, as the other effects (believed) | REST **captured**: `org-writes` 074 (admin's `POST /user/repos`, 2026-12-10), which the lab scripts as a one-call rule and replays |
| Repository creation (`repository_creation_limit`) | — (a rule must name a GraphQL operation or `/graphql`) | A 200 from inside the API: `createRepository` answers `null` with a `RATE_LIMITED` error at its path, `You have created too many repositories, too quickly. Please try again later.`, and creates nothing; the query's budget is spent as usual. Other fields of the call run as usual. Where it falls among the mutation's own refusals is believed: after the input's checks | **captured**: `org-writes-graphql` 044 (admin's `createRepository`, 2026-12-13, 3.5 hours after the last of many creates), which the lab scripts as a one-call rule and replays |
| Timeout | 502 (or 504), `{"message": "Server Error"}` | 502 (or 504), `We couldn't respond to your request in time. Sorry about that. ...` | Believed: the docs say a request over 10 s ends with "Server Error" (REST), and a 502 or 504 saying "We couldn't respond to your request in time" (GraphQL). Answered at once: the twin never waits |
| `bad_gateway` | 502, `{"message": "Server Error"}` | the same | Believed |
| `service_unavailable` | 503, `No server is currently available to service your request. ...` | the same | Believed: the edge's wording |

`X-RateLimit-Reset` is the clock's now plus `reset_after`, so it is simulated time like everything else.

## GraphQL errors

These effects are GraphQL's alone: the rule names an `operation`, or the path `/graphql` for any. On another path, or with a `method` other than `POST`, it is refused (422).

| Effect | Answer | Evidence |
| --- | --- | --- |
| `graphql_error` | A 200 with an entry in `errors` at a field, and the rest of `data` | The shape, `type`, `path`, `locations` and `message` beside a null field, is **captured** (`org-writes-graphql` 044, a `RATE_LIMITED`). At any other field it is believed, as are the messages the twin supplies |
| `query_timeout` | A 200, or 502 by `status`, answered at once: ``{"data":null,"errors":[{"message":"Something went wrong while executing your query. This may be the result of a timeout, or it could be a GitHub bug. Please include `<request ID>` when reporting this issue."}]}`` | Believed, from public client issues. GitHub's docs give only the 502 or 504 that `timeout` answers ([capture](../tasks/backlog/capture-graphql-timeouts.md)) |

### An error beside partial data

```sh
curl localhost:8080/_twin/faults -d '{
  "operation": "Pulls", "after": 1, "times": 1, "effect": "graphql_error",
  "error": {"path": "repository.pullRequests.nodes[3].title", "type": "RATE_LIMITED"}
}'
```

| Field of `error` | Meaning |
| --- | --- |
| `path` | The field in the answer, by the names it has there (aliases), with list items by index. It ends in a field, not an item |
| `type` | `RATE_LIMITED`, `NOT_FOUND`, `FORBIDDEN`, `UNPROCESSABLE` or `RESOURCE_LIMITS_EXCEEDED` (believed, from GitHub's docs on resource limits; the others are captured). Left out, the error has none |
| `message` | Its words. `RATE_LIMITED` has the primary limit's by default, and no type the timeout's; the other types need one |

- **Null goes up as GraphQL's spec says.** The field is `null` if the schema lets it be. If not, the nearest parent that may be is: an error at `nodes[3].title` makes the fourth item `null`, and one at `repository.pullRequests` makes `repository` `null`. `path` still names the field.
- The query spends its budget as usual, and the headers show what is left, as in the capture: a `RATE_LIMITED` here doesn't mean `X-RateLimit-Remaining: 0`.
- **The field's resolver doesn't run.** So an error at a mutation's own field, such as `createRepository`, writes nothing. One under it, such as `createRepository.repository`, comes after the write.
- **A query may not reach the field**: it doesn't select it, the list is shorter, a parent is `null`, or the twin doesn't implement it. The answer is then the usual one. The call is in the rule's `matched` and its window, but not in `fired`.

### The size rule

```sh
curl localhost:8080/_twin/faults -d '{"path": "/graphql", "effect": "query_timeout", "over_nodes": 1000}'
```

Any query whose answer has more than 1,000 nodes gets the timeout instead. A client that asks for smaller pages gets through.

- **Nodes are the items of connections**, summed over the whole answer, as `rateLimit`'s [`nodeCount`](rate-limits.md#graphql-cost-observed) counts them, but those that came back and not those asked for. A connection's `nodes` and `edges` are the same items, counted once. A `null` item, a connection with neither selected, and lists that aren't connections count nothing.
- **It matches only the queries over the size**, so `matched`, `after` and `times` count those: `"times": 1` times out the first one, and its retry is answered. It never keeps another rule from firing, and a call that another rule answered in place of the query isn't counted.
- **The query has run**, and spent its budget. A mutation that is timed out so has written. Without `over_nodes`, the timeout replaces the query, as other effects do, and nothing runs.
- GitHub's own limit is on time, not nodes: the rule is the harness's.

## Registries

A rule with `registry` matches the requests to that [registry's origin](packages.md#origins), by `path` and `method`, and none of the API's. A rule without it matches only the API's. Neither counts the other's requests, though the path is the same or `/**`. Windows, clearing and scheduling are the same.

```sh
curl localhost:8080/_twin/faults -d '{
  "registry": "container", "method": "GET", "path": "/_blobs/*",
  "after": 2, "times": 1, "effect": "cut_off", "bytes": 1000
}'
```

The third blob downloaded stops after 1,000 bytes, and the next try is whole.

| Effect | What the client gets | Evidence |
| --- | --- | --- |
| `too_many_requests` | 429 with `Retry-After`. A container registry's body is `{"errors":[{"code":"TOOMANYREQUESTS","message":"too many requests"}]}`, npm's `{"error":"too many requests"}` as `text/plain; charset=utf-8` | Believed ([K18](packages.md#open-questions)): the code is the OCI spec's and the words distribution's. That GitHub sends `Retry-After` isn't known |
| `bad_gateway`, `service_unavailable` | 502 or 503, with no body | Believed (K18) |
| `cut_off` (`bytes`, required) | Of an answer: its headers, with the full `Content-Length` if it has one, and that many bytes of its body. Of a request that has a body, an upload: the twin reads that many bytes, and there is no answer. Then the connection closes; over HTTP/2, the stream | The harness's own |

- All of them have the registry's constant headers.
- **A body no longer than `bytes` isn't cut**, though the rule has fired. So a rule that is to cut a layer names `/_blobs/<digest>` or `/_blobs/*`, where the [redirect](packages.md#where-blobs-come-from) leads: the `GET` of `/v2/<name>/blobs/<digest>` answers with that redirect, which has no body.
- **An upload cut off is kept.** A client can ask its offset and go on, or begin another. A request the twin refuses before reading its body gets that refusal.
- **`path` is matched decoded**, so npm's `/@acme%2fweb` is two segments, `/@acme/web`. A name with slashes is written out, as `**` is only ever last.
- The rule is matched holding the twin and before the caller is known, as for the API. What it does then, it does without holding the twin.

## Git

A rule with `git` matches the requests of clones, fetches and pushes, and none of the API's.

```sh
curl localhost:8080/_twin/faults -d '{
  "git": {"repo": "acme/api", "request": "git-upload-pack"},
  "after": 1, "times": 1, "effect": "cut_off", "bytes": 2000
}'
```

The next clone of `acme/api` stops after 2,000 bytes of the answer that has its pack, and the one after is whole.

| Field of `git` | Meaning |
| --- | --- |
| `repo` | `owner/name` as the client's URL spells it, ignoring case and without `.git`. Either half may be `*` or `{name}`. Left out, any repository. One that doesn't exist isn't refused: the rule's `matched` stays 0 |
| `request` | `info/refs`, `git-upload-pack` or `git-receive-pack`. Left out, any |

**Decision: a rule has to ask for git.** An API rule never counts git's requests, not even `/**`, so a rule written for the API means the same whether or not the consumer clones. An API rule whose `path` is one of git's endpoints would never fire, so it is refused (422) and told to use `git`. `method` is refused beside `git`, as `request` says it.

**What a command sends**, so which call to fault. Git's protocol v2 is its default since 2.26:

| Command | Requests |
| --- | --- |
| `git clone`, `git fetch` | `info/refs`, `git-upload-pack` (lists the refs), `git-upload-pack` (sends the pack; more than one if a fetch has much to negotiate). So `after: 1` on `git-upload-pack` is a clone's pack. In v0 the refs are in `info/refs`, and the first `git-upload-pack` is the pack |
| `git push` | `info/refs`, `git-receive-pack` |
| Either, to a repository that asks for credentials | `info/refs` once more, first: git sends no token until a 401 |

| Effect | What the client gets | What git 2.56 prints | Evidence |
| --- | --- | --- | --- |
| `bad_gateway`, `service_unavailable`, `timeout` (502, or 504 by `status`) | The status, at once, with no body | On `info/refs`: `fatal: unable to access '<url>/': The requested URL returned error: 502`. On the pack: `error: RPC failed; HTTP 502 curl 22 The requested URL returned error: 502`, then `fatal: expected 'packfile'` | Believed: no failure of GitHub's git endpoints is recorded ([capture](../tasks/backlog/capture-git-server-errors.md)) |
| `cut_off` (`bytes`, required) | The answer's status and headers and that many bytes of its body, then the connection closes | In the pack: `error: RPC failed; curl 18 transfer closed with outstanding read data remaining`, `fatal: early EOF`, `fatal: fetch-pack: invalid index-pack output`. In `info/refs`: `fatal: unable to access '<url>/': transfer closed with outstanding read data remaining` | The harness's own |

- **A body no longer than `bytes` isn't cut**, though the rule has fired, as for a registry.
- **A push cut off was taken.** What is cut is always the answer, so git says that the push failed and the refs have moved. The other effects answer before git runs, so nothing moves.
- The rule is matched holding the twin and before the caller is known, as for the API: a fault comes before a 401 or a 404.
- Dumb HTTP (`info/refs` with no `service`) isn't counted, nor is any git request to a twin with no git directory.

## Rules are events

**Decision:** a rule is an event (`fault_scripted`, `faults_cleared`) in its own domain, `internal/eventlog/faultdomain`, through the one append function, and projected into a `fault_rules` table (`internal/projection/faultproj`).

- A seed can carry faults, and `GET /_twin/events` saves them, so a run's fault script is part of its fixture rather than state beside it.
- "From a point onward" in time comes free: a rule dated in the future is scheduled and comes into force when the clock reaches it. "From a point onward" in calls is `after`.
- Its ID is its sequence number, and a clear is ordered against rules by sequence, like every other cause.
- A rule doesn't move a step clock: `fault_scripted` and `faults_cleared` are `eventlog.Unstepped`, because they aren't GitHub writes, so the world's timestamps are the same with or without faults. They do take a sequence number, as every event in the one log does (`token_issued` too), so the IDs of everything created after a rule are one higher per rule than in a run without it. Script rules in the seed before the world, or compare runs by relation rather than by ID, where that matters.

The alternative, rules as control-plane state outside the log, would make `GET /_twin/events` an incomplete fixture and need a second save format. Rules are causes the harness makes, like `token_issued`, so they belong in the log; GitHub's own state never sees them.

**What is not in the log:** firings, but for a [webhook rule's](webhooks.md#faults-and-disorder), which follow from it. How many calls a rule matched and faulted depends on the requests the twin receives, which aren't events (there is no request log yet). The twin counts them in the table `fault_hits`, which requests use up and no write reads (`internal/twin/faults.go`), so an image has them.

**What replay means, then:** the same seed (rules included), the same clock moves and the same requests in the same order give the same answers, faults included, because calls are counted in the order the twin serialises them. A twin rebuilt from `GET /_twin/events` starts every such rule's count at zero: it replays the run from its start, not from the middle. `TestSeedCarryingFaultsReplays` runs one request script against a twin scripted live and against twins built from its saved events, and gets the same answers in the same order.

## Fidelity

`fidelity.World.Faults` scripts rules before a replay's first step. `TestReplayScriptedFault` scripts a primary rate limit on the anonymous `Private` and `Anonymous` GraphQL calls of `reads` and checks they replay exactly as the twin's own answer does, divergence for divergence, against the captured 403; the same rule moved to the next `Private` call (the invalid token's, step 11) diverges there and nowhere else.

## Not yet

- A GraphQL error at every item of a list, or more than one in an answer: a path names one field, and one rule fires for a call ([card 244](../tasks/done/244-graphql-error-faults.md)).
- A REST `search` resource for rate limits: every REST limit reports `Resource: core`.
- The API's connections cut off mid-body, and real waits.
- Matching on the viewer or query parameters.
