# 412: Buildkite's and npm's worlds by `/__control`

Depends on: 409

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

The same for the other two twins.

## Context

The rule is the same: only what the service's API can't do. Buildkite's twin has no agent API, so an agent's reports are told here; npm's download counts have no API to set them.

## In scope

- Buildkite: users, organisations, members, tokens; what an agent reports of a job (taken, started, log, artifact, finished) if runner rules can't say it.
- npm: users, organisations, tokens, counts of downloads.
- The same shapes as GitHub's where the thing is the same.

## Out of scope

- An agent API as Buildkite has it.

## Done when

- [x] Each twin's example world can be told by a script over HTTP alone, a month of builds included.

## Outcome

**A script with an HTTP client tells each example world**: `TestExampleWorldByRequests`, in `internal/buildkite/world` and `internal/npm/world`. npm's twin then answers as the one told in Go, to the byte. Buildkite's differs in IDs, in seconds, and in one build's source. The members and a script to copy are in [buildkite.md](../../docs/buildkite.md#setting-a-world-up) and [npm.md](../../docs/npm.md#setting-a-world-up); both scripts were run as they stand.

### Every write that no API operation causes

| Buildkite | Where |
| --- | --- |
| `user_created`, `api_token_issued`, and `api_token_revoked` by the harness | `PUT users/{email}` |
| `organization_created`, `member_added`, `timeouts_set`, `rate_limits_set` | `PUT orgs/{slug}` |
| `cluster_created`, `cluster_updated`: REST has them, and the twin answers a 501 | `clusters` of the same. Its description, emoji and colour: not wanted, they wait for REST |
| `agent_connected`, `agent_disconnected`, `agent_lost` | `PUT orgs/{slug}/agents/{agent}` |
| `job_accepted`, `job_started`, `steps_uploaded`, `artifact_uploaded`, `job_finished` with the log, and `job_log_written` | Runner rules and the clock, but for the last. By hand: not wanted. What that leaves out is a job taken and not started, a log that grows, and an artifact that is `new` or failed |
| `build_created` with the source `ui`, `webhook` or `schedule` | Not wanted: over REST it is `api` |
| `job_timed_out`, `job_expired`, `build_lifetime_reached`, a rule's retry, `webhook_delivery_attempted` | Not wanted: the twin makes them |

| npm | Where |
| --- | --- |
| `user_created`, `token_issued`, `token_revoked` | `PUT users/{name}` |
| `org_created`, `org_member_…`, `team_…` (all eight): npm's API has most, for a one-time code that no script has | `PUT orgs/{name}` |
| `downloads_counted` | `POST downloads`, as it adds up |
| `consistency_set` | `GET`, `PUT consistency` |
| `tarball_downloaded` | Not wanted: a download makes it |

### The shape

- **As 411's**: a `PUT` by name, `null` takes away, twice is no mistake, all or none. `control.Tokens` is one function for the three twins' `tokens`, and GitHub's own went.
- **What is said once** (a name, an email, whether somebody pays) is refused if it differs (`control.Same`), as no write changes it.
- **Users come before their organisation, and tokens after it**, as a token names one: so a script puts a user twice.

### A month of builds over HTTP

On a clock that steps, on a busy machine (load 9 to 24), with two rules, a request for each build and one for the clock after it:

|  | Writes | Time |
| --- | --- | --- |
| 1,000 builds of 10 jobs | 31,000 | 17 s, and the same with 20 named agents |
| 4,000 builds of 10 jobs | 124,000 | 52 s |
| All of Buildkite's example world, 17 builds of June in it, with what the test then reads |  | 0.4 s |

### For later cards

- **413**: with `events` go `job_log_written` by itself and an artifact's `state`, which nothing else tells. The docs' tables of events are still there. `TestBaseHasNoBuildForEver` still waits for it.
- **After 415**: serving `clusters/create-cluster` and `clusters/update-cluster` takes 45 lines, as I tried: the writes are there. I took it out, as it changes what `testdata/go-buildkite.txt` and `bk.txt` expect (a 501). `clusters` can then go from `PUT orgs`.

### Least sure of

- **Whether nobody needs a job by hand.** On a clock that runs, a test that ends a job when it likes has to move the clock past the rule's `run_for`.
- **The timeouts and rate limits** are in no example world. They are there as nothing else could set them once events go.
