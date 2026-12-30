# Buildkite twin

> Accepted by the owner on 2026-12-26 with [the CI plan](ci-plan.md), of which [who there is, their tokens and the REST API's frame](#what-is-built), [the reader of steps](#reading-steps), [clusters, queues and pipelines](#clusters-queues-and-pipelines), [builds and jobs](#builds-and-jobs), [their unblocking, retries and time](#unblocking-retries-and-time), [agents as told, with what they upload, their logs and artifacts](#agents-logs-and-artifacts), [rules that run jobs](#rules-that-run-jobs), [webhooks](#webhooks), and a consumer end to end with [Buildkite's own clients](#buildkites-own-clients) are built, which is its [first slice](#a-first-slice): what a twin of Buildkite Pipelines on this engine is to be. The decisions for the owner, then what is built, the surfaces, builds and jobs as causes and derived state, what the twin does by itself, a first slice, refusals, where the API's shape comes from, what evidence needs, and what the GitHub twin must have first.

It is the design [card 249](../tasks/ready/249-design-buildkite-twin.md) asked for, after the exploration in [more twins](../tasks/ideas/more-twins.md). Doing it together with [GitHub Actions](actions.md) is [the CI plan](ci-plan.md), which has both designs' decisions in one list. The cards are [Buildkite cards](../tasks/backlog/buildkite-cards.md).

[How sure each rule is](labels.md) is a label beside it. What was observed is of [public repositories](public-ci.md#buildkite-on-github) on 2026-12-26; the pages are in [Sources](#sources), which says when each was last read.

**Nothing about Buildkite is captured.** No account was made and no API of Buildkite's was called: only public documentation was read, and what Buildkite [left on GitHub](public-ci.md#buildkite-on-github). A page that was looked for and not read is listed [as such](#not-read).

## Decisions to make

Each was accepted as recommended on 2026-12-26.

**1. The same repository and module, a binary for each twin, and one process when the two are linked.** `buildkite-twin` beside `github-twin`, Buildkite's packages under `internal/buildkite`. A third command serves both twins in one process for a story that crosses them.

- _Options_: a repository of its own; one binary that is always both.
- _Why_: the engine is still moving, and a change to it and to both twins is then one commit. AGENTS.md, the cards, the determinism lint and the "not implemented" rule apply unchanged. A consumer of Buildkite alone shouldn't have to start a GitHub.
- _To change later_: splitting a repository out is a mechanical move once the engine stops changing. Cheap.

**2. Two event logs on one clock.** Each twin has its own log, seed file and sequence. Linked, they share the simulated clock, and the process releases what is due in both in time order, GitHub's first at one second.

- _Options_: one log with namespaced types, which gives a total order for nothing.
- _Why_: GitHub's IDs are sequence numbers, so Buildkite's events in the same log would move every GitHub ID, and a GitHub story would read differently with a Buildkite beside it. Every GitHub domain would be asked about every Buildkite event, and the reverse. With two logs each twin replays alone, from its own file.
- _Cost_: no recorded order between two events of the same second in different twins. What crosses is HTTP, which each log records on its own side (a delivery attempted, a build created from a webhook), so each still replays exactly.
- _To change later_: one log later is new type names and regenerated fixtures. Two logs after one would be harder, which is why this is the starting point.

**3. Twins talk only over real HTTP.** GitHub's twin posts its webhook to the Buildkite twin's address, and the Buildkite twin posts commit statuses to the GitHub twin's REST API with an installation token. No call in process.

- _Why_: each twin then also works against the real other service, and neither can lean on something the real one doesn't offer. The link is tested as a consumer of both.
- _Cost_: calls owed to GitHub, beside the twin's own webhooks. Both are in the one [outbox](server.md#the-outbox) that the Buildkite twin needs anyway.
- _To change later_: nothing to undo; a shortcut could be added, and shouldn't be.

**4. The engine is opened by parameter, now, and GitHub's packages don't move.** Two cards before any Buildkite code: the twin's shell (the lock, the append function, the clock, `/__control`) takes its domains and projections as arguments, and the webhook outbox and sender come apart from GitHub's payload rules. A lint rule: the engine imports no twin, and no twin the other.

- _Options_: move GitHub's domains under `internal/github` first; or copy the shell for Buildkite.
- _Built_: both, as [the engine](server.md#the-engine) and [its outbox](server.md#the-outbox). `internal/webhook` is GitHub's rules for it, and still imports GitHub's domains.
- _Why_: a move conflicts with every card in flight; a copy is two shells to keep in step.
- _To change later_: the big move can still be done in a quiet moment. Nothing here makes it harder.

**5. The twin plays Buildkite's half, never the agent's.** Buildkite decides which jobs exist, which wait, which are scheduled, and what the build's state is. An agent takes a job and reports its start, its log and its exit status. The twin does the first; the second is told, in one of three ways, in this order of building:

| Way | Who reports | Slice |
| --- | --- | --- |
| The story | Events with the agent as actor, from the seed or `/__control/events` | 1 |
| A runner rule | [`/__control/runners`](#rules-that-run-jobs): "jobs matching this start after 5 s and exit 0 after 30 s". The twin makes the same events on the clock | 1 |
| A real `buildkite-agent` | The agent itself, over the Agent API | [later](#later), a milestone of its own |

- _Why_: as [Actions' first decision](actions.md#decisions-to-make). A rule is asked for, like a fault, so it is no default; without one a job nobody reports on stays scheduled, as on Buildkite with no agent.
- _To change later_: each way makes the same events, so adding one changes nothing recorded.

**6. The REST shape comes from a description we write, from the documentation.** Buildkite publishes no OpenAPI description of its REST API but for `/v2/analytics` [B1]. So `specs/buildkite/rest.yaml` is ours: one operation for each documented endpoint, every field with the page it came from, generated from as GitHub's is. Captures correct it.

- _Options_: Go types by hand; a third-party reconstruction.
- _Why_: the route table of everything documented, answering "not implemented", and the check of each body against a description are what keep a twin honest, and both want a description. A third party's is a second guess at the same pages.
- _Cost_: a weaker footing than GitHub's. A field the documentation's examples leave out isn't in the description, so the twin can't serve it and can't know it is missing ([K1](#open-questions)).
- _To change later_: if Buildkite publishes one, ours is diffed against it and dropped.

**7. REST first; GraphQL once its schema is pinned.** Buildkite's documentation repository has a `schema.graphql` [B53]. Pinned in `specs/buildkite/`, it is generated from with gqlgen and a field gate, as GitHub's is. Slice 1 is REST and webhooks.

- _Why_: the consumers at hand (`bk`, `go-buildkite`, a backend that starts a build and waits) use REST, and REST has the granular scopes [B9]. Both APIs are still served from one projection.
- _To change later_: none. It is an order.

**8. Jobs are derived; what comes from outside or from time is an event.** A build's jobs follow from its steps and what has been reported, by one pure function. Events are what somebody did (a build created, steps uploaded, a job finished, a job unblocked) and what time alone brings (a timeout).

- _Why_: this differs from [Actions' third decision](actions.md#decisions-to-make), where the twin makes an event for each queued job, and for a reason: a GitHub job is a check run whose ID is a sequence number, and a Buildkite job's ID is a UUID, which begins with a time but counts nothing (K2). Without that need, an event for "scheduled" would state an effect.
- _To change later_: making a transition an event later moves sequence numbers, so fixtures are regenerated.

**9. The Agent API is built from the agent's own source, pinned to one version, and after everything documented.** Only `/v3/metrics` and `/v3/stacks` are public; for the rest "stability and backwards compatibility are not guaranteed, and changes won't be announced" [B11]. The agent is open source and its client is one package [B54] (its contents not read).

- _Options_: never; or first, as the most interesting consumer.
- _Why_: it is the highest fidelity for anything a job does (uploads, artifacts, meta-data, plugins), and the least certain surface. The documented Stacks API [B12] comes before it and exercises the same job states.
- _To change later_: none; it is a milestone that can be dropped.

**10. A Buildkite account, on the Free plan, when captures are wanted.** Until then every rule is believed. What it has to be is [listed](#evidence).

### What most needs an answer

1. Decisions 2 and 4: two logs, and opening the engine by parameter. The first cards depend on them.
2. Decision 6: is a description we write ourselves an acceptable footing?
3. Decision 10: is an account wanted now, later, or not until a consumer is tested?

## What is built

`buildkite-twin` serves the operations of [`served.txt`](../internal/buildkite/rest/served.txt): the user, the token and its revocation, organisations, clusters, queues with their creation, pause and resumption, all of pipelines but `add-webhook` and the state of GitHub's webhooks, builds with their creation, cancellation, rebuild and the retry of what failed, jobs with their unblocking, retry, cancellation, logs and environment, agents with their pause, resumption and stop, artifacts with their download and deletion, and notification services that are webhooks. Every other documented endpoint answers a 501 that names it.

### Running it

    go run ./cmd/buildkite-twin --seed-file internal/buildkite/world/base.jsonl

That is [the example world](#the-example-world). [Binaries and images](releasing.md) are released beside the GitHub twin's, and the [README](../README.md#running-the-buildkite-twin) has commands to try. A seed of your own is a line for each event, and `POST /__control/events` takes the same lines, with `at` left out for now, and in order of time:

```jsonl
{"at":"2026-01-01T00:00:00Z","actor":"alice@acme.test","type":"user_created","payload":{"email":"alice@acme.test","name":"Alice"}}
{"at":"2026-01-01T00:00:01Z","actor":"alice@acme.test","type":"organization_created","payload":{"slug":"acme","name":"Acme"}}
{"at":"2026-01-01T00:00:02Z","actor":"alice@acme.test","type":"api_token_issued","payload":{"token":"alice-token","user":"alice@acme.test","organization":"acme","description":"Alice's","scopes":["read_user","read_organizations"]}}
```

    curl -H "Authorization: Bearer alice-token" http://127.0.0.1:8081/v2/user

A build's jobs are run by [a rule](#rules-that-run-jobs), here all of them, each for 30 seconds:

    curl -X POST http://127.0.0.1:8081/__control/runners -d '{"run_for":30,"outcome":{"exit_status":0,"log":"--- Tests\nok\n"}}'

The flags are the [GitHub twin's](server.md#running-it) of the same names, with `BUILDKITE_TWIN_` for the environment: `--addr` (default `127.0.0.1:8081`, so that both can run), `--seed-file`, `--clock-start`, `--clock-step`, `--clock-run` (here `true` by default: [the real time](#rate-limits)), `--from-snapshot`, `--db-in-memory`, `--db-dir`, `--api-url`, `--webhook-allow` and `--version`. `/__control` is [the engine's](server.md#the-engine): status, the clock and [the switch of the rate limits](#rate-limits), and [people, organisations and agents](#setting-a-world-up). The bytes of logs and artifacts are in the engine's [blob store](packages.md#the-blob-store). [Webhooks](#webhooks) are sent, listed and waited for at `/__control/webhooks`. There are no fault rules or consistency settings yet, and their endpoints are a 404.

| Package | Has |
| --- | --- |
| `internal/buildkite/orgdomain`, `orgproj` | Who there is: the first has each write with its rules and what it does to the tables, and the second reads those. A later domain is a pair like it, listed in `twin.Modules` |
| `internal/buildkite/pipedomain`, `pipeproj` | [Clusters, queues and pipelines](#clusters-queues-and-pipelines), a pair like it |
| `internal/buildkite/builddomain`, `buildproj` | [Builds and jobs](#builds-and-jobs), [what is done to them and what time does](#unblocking-retries-and-time), and their [agents, logs and artifacts](#agents-logs-and-artifacts), another |
| `internal/buildkite/hookdomain`, `hookproj` | [Notification services](#webhooks), and what came of each webhook, another |
| `internal/buildkite/webhook` | Which webhooks an event owes, to whom, and the request: Buildkite's rules for the outbox. The bodies are `rest`'s (`webhook_bodies.go`) |
| `internal/buildkite/joblog` | A job's log, read from its blobs and written in each form as it is read |
| `internal/buildkite/links` | The signed addresses of artifacts |
| `internal/buildkite/jobs` | The one function that says what a build and its jobs are doing |
| `internal/buildkite/twin` | The engine with the domains, the readers and the counts of requests |
| `internal/buildkite/rest` | The API ([serving an operation](#serving-an-operation)) |
| `internal/buildkite/steps` | [Reading steps](#reading-steps), of a pipeline's configuration and of an upload |
| `internal/buildkite/ids`, `ratelimit` | [IDs](#derived-state), [rate limits](#rate-limits) |
| `internal/buildkite/server`, `cmd/buildkite-twin` | HTTP, flags |
| `internal/buildkite/story` | The story builder, for tests and seeds |
| `internal/buildkite/world` | [The example world](#the-example-world) |

### Setting a world up

A script tells a world with REST, and with `/__control` for what Buildkite has a website or an agent's API for. This is an organisation with a pipeline, and a month of builds of it, one a day, a tenth of whose tests fail (`jq` is for the cluster's ID):

```sh
twin=http://localhost:8081  # buildkite-twin --clock-run=false --clock-start 2026-01-01T09:00:00Z
put() { curl -sSf -X PUT "$twin/__control/$1" -d "$2"; }
post() { curl -sSf "$twin/__control/$1" -d "$2"; }
api() { curl -sSf -H "Authorization: Bearer ada-token" "$twin/v2/organizations/initech/$1" "${@:2}"; }

put rate-limits '{"enabled": false}'
put users/ada@initech.test '{"name": "Ada"}'
put orgs/initech '{"owner": "ada@initech.test", "name": "Initech", "clusters": {"Default cluster": {"default_queue": "default"}}}'
put users/ada@initech.test '{"tokens": {"ada-token": {"organization": "initech", "description": "Setup",
  "scopes": ["read_clusters", "read_pipelines", "write_pipelines", "read_builds", "write_builds"]}}}'
put orgs/initech/agents/ci-1 '{"cluster": "Default cluster", "tags": ["os=linux"]}'
cluster=$(api clusters | jq -r '.[0].id')
api pipelines -d '{"name": "Web", "cluster_id": "'$cluster'", "repository": "git@github.com:initech/web.git",
  "configuration": "steps: [{label: Tests, key: tests, command: make test}]"}'

post runners '{"share": 0.1, "runner": "ci-*", "run_for": 60, "outcome": {"exit_status": 1, "log": "FAIL\n"}}'
post runners '{"runner": "ci-*", "start_after": 5, "run_for": 90, "outcome": {"exit_status": 0, "log": "ok\n"}}'
for day in $(seq 30); do
  api pipelines/web/builds -d '{"commit": "HEAD", "branch": "main", "message": "Day '$day'"}'
  post clock '{"advance": "24h"}'
done
```

**What each job does is for [rules](#rules-that-run-jobs) to say, and the clock**: a rule for a pipeline, a branch or a step, with an exit status, a log, artifacts, uploads and an agent. To have jobs go otherwise from some day on, move the clock there, clear the rules, and script others. A rule with no `outcome` starts a job that nobody ends. `TestExampleWorldByRequests` tells all of [the example world](#the-example-world) so.

These work as [every twin's](server.md#setting-a-world-up) do, and each answers `{"id"}`, as REST shows it:

| `PUT users/{email}` |  |
| --- | --- |
| `name` | Said once. Needed for a new one |
| `tokens` | API access tokens by their own strings: any word, never a real one. Each has an `organization`, a `description` and `scopes`, and maybe `expires_at`, as `GET /v2/access-token` has them; `null` revokes one |

| `PUT orgs/{slug}` |  |
| --- | --- |
| `owner` | Who makes it. Needed for a new one |
| `name` | Said once. Needed for a new one |
| `members` | Who else is in it, `{"ben@initech.test": "admin"}`. There is [no other role](#later) yet, and nobody leaves |
| `clusters` | By name, each with a `default_queue`, by its key: the cluster is made if it isn't there, and so is the queue. REST makes other queues |
| `default_command_step_timeout`, `maximum_command_step_timeout`, `scheduled_job_expiry`, `maximum_build_lifetime` | [Its timeouts](#time), in minutes |
| `rate_limits` | [Requests a minute](#rate-limits): `rest` of the whole of it, and `rest_user` of each user |

| `PUT orgs/{slug}/agents/{agent}` |  |
| --- | --- |
| `cluster`, `tags`, `priority`, `hostname`, `ip_address`, `version`, `os`, `arch` | [An agent](#agents) that connects, by its name, started by the organisation's first administrator |
| `connection_state` | How one that is connected goes: `disconnected`, or `lost`, which ends its job. Its name is then free. REST tells one to stop, and it goes when this says so |

**What only an agent could say** isn't there: that a job was taken and not started, a log as it grows, and an artifact whose upload failed. Nor is a build's source: over REST each is `api`.

### The example world

`acme`, as in [the GitHub twin's base world](base-world.md), told in [`internal/buildkite/world`](../internal/buildkite/world/world.go) with the story builder and committed as a seed, which `mise run gen` writes. It is in the container image. **The builds below are as `--clock-run=false` shows them**, where the clock starts on 2025-06-27 at 09:41, the time of the seed's last event. On the command's own clock, the real time, that is long past, and those that were open have ended [as they would](#time): 4 to 6 were cancelled at their 30 days, and stay `canceling`, as nobody says that their jobs stopped.

| Who | Token | Can |
| --- | --- | --- |
| `owen@acme.test`, who made `acme` | `fake-token-owen` | Everything: it has every scope |
| `alice@acme.test` | `fake-token-alice` | What a backend does: start and cancel builds, and read all that comes of them |
| `bob@acme.test` | `fake-token-bob` | Read builds. What needs another scope is a 403 |

`Default cluster` has the queues `default`, its default one, and `deploy`.

| Pipeline | Steps | Builds |
| --- | --- | --- |
| `api` | Tests, a lint that may fail, a wait, a package | 1 passed though its lint failed; 2 failed; 3 was cancelled; 4 is failing; 5 is cancelling; 6 runs; 7 is scheduled |
| `release` | A build, a block, a publication in `deploy` | 1 waits at its block |
| `docs` | One command, skipped at first | 1 not run; 2 passed |
| `web` | Tests with ten minutes and two automatic retries, a block that asks what to deploy, a deploy | 1 passed: its tests failed once, and its deploy was retried by hand; 2 and 3 failed, as their tests ran for too long |
| `shop` | Unit tests, end to end tests with two automatic retries, a wait, an image in `deploy` | One each weekday from 5 to 27 June, 17 in all, with logs and reports: its end to end tests are flaky in 4, slower by the day, and wait for an agent on Mondays; 5 failed for good |

The agents `linux-1` and `linux-2`, in `default`, and `deploy-1` are connected and have no job.

To add to it, write a chapter and put it last in `Base`, on a later day of June 2025, as in July its open builds end: an ID is made from its event's number and its time, so what is there keeps its own. A test holds it to a build in each state there is.

### Who there is

| Event | Payload | Rules |
| --- | --- | --- |
| `user_created` | `email`, `name` | By the user or the harness. Two addresses that differ in case are one (believed) |
| `organization_created` | `slug`, `name` | By a user, who is its first administrator (believed), or the harness, and then it has no members. A slug is lowercase letters, digits and hyphens [B56] |
| `member_added` | `organization`, `user`, `role` | By an administrator or the harness. `role` is `admin`; `member` is refused by name until [who may do what](#later). Buildkite's invitation isn't modelled |
| `api_token_issued` | `token`, `user`, `organization`, `description`, `scopes`, `expires_at` | By the user, who has to be a member [B10], or the harness. One organisation, and scopes from B10's list. No `expires_at` is a token that never expires. The page gives a new one 7 days if nobody chooses: a fixture says what it wants (twin) |
| `api_token_revoked` | `token` | By the token's user alone [B10], or the harness. For good |
| `rate_limits_set` | `organization`, `rest`, `rest_user` | By the harness alone |

- **An actor is an email address** (twin). Buildkite's users have no login, and what REST shows of who did something is a name and an address. The harness is `twin`, which is no address, and an agent `agent:acme/ci-1`: its organisation and [its name](#agents). No user's address may begin so.
- **A token is kept as it is written**: any word, not only one that begins `bkua_` as Buildkite's do [B59]. They are fixtures, never real.
- **What a user loses with their membership** isn't there, as nothing removes a member yet. Nor is an organisation without an active plan, which the API leaves out [B1].

### Clusters, queues and pipelines

| Event | Payload | Rules |
| --- | --- | --- |
| `cluster_created` | `name`, `description`, `emoji`, `color` | It has no queue and no default one, as over the API [B67]. A cluster made in the interface has a queue called `default`, which is two events more. No two of an organisation's have one name, so that an event can name one (twin) |
| `cluster_updated` | `cluster`, `default_queue` | A queue of the cluster, by its key. The rest of an update isn't modelled |
| `queue_created` | `cluster`, `key`, `description`, `retry_agent_affinity` | A self-hosted queue. A key is letters, digits, `-` and `_`, 100 at most, and one of its kind in the cluster [B66] |
| `queue_dispatch_paused`, `queue_dispatch_resumed` | `cluster`, `queue`, `note` | Not twice [B44]. What it does to jobs is [K15](#open-questions)'s |
| `pipeline_created` | `name`, `slug`, `cluster`, `repository`, `configuration`, options | [Below](#a-pipelines-slug) |
| `pipeline_updated` | `pipeline`, the same, and `cluster` can be null | What is left out stays. `tags` are replaced and `provider_settings` are put over those it has (believed). An archived one is read-only [B4] |
| `pipeline_archived`, `pipeline_unarchived`, `pipeline_deleted` | `pipeline` | Archiving or unarchiving twice is refused (believed). A deleted one's builds go with it [B69], and its name and slug are free again (believed). Over the API one with a build that isn't over is a 501 (K73); a blocked one is over |

Each has the `organization` too, and names a pipeline by the slug it has by then.

- **By an administrator, and never the harness** (twin): the API always says which user made a thing. A story does it as somebody.
- **Clusters have no writes over REST yet**: [`PUT orgs/{slug}`](#setting-a-world-up) makes one, as Buildkite's interface does.
- **Nobody maintains a cluster**, so `maintainers` is two empty lists: nothing can add one until [who may do what](#later).
- **One cluster read alone has five fields more** than in the list, as in the page's examples [B44]. Of them, the default cache registry is a UUID whose address answers a 501.
- **Quotas** such as 50 queues a cluster [B6] aren't enforced (twin).

#### A pipeline's slug

- **From the name**, by the steps the page lists [B4], each of whose examples is a test. An error in a derived slug is about the `name`: an empty one, one with a `$` left in it, one over 100 characters, and the four that are reserved.
- **A slug that is in use**, by an archived pipeline too, gets the first of `-1`, `-2` and so on that is free [B4].
- **A name that is in use is refused**, which isn't the same case: "a name that matches an existing pipeline's name results in an error", and the page's example of `-1` is of a name with a `!` more. Both sentences hold so (K22). That the names have to be equal to the letter, and that a rename is refused too, is believed.
- **A slug that is given** has to be free (believed), and may have capitals [B4].
- **A new name changes the slug**, a custom one included, unless a slug comes with it [B4]. The old address is then a 404 (believed).
- **What the page doesn't settle is the twin's refusal**, which asks for a slug: a letter that isn't an ASCII one with accents (`ß`, `東`), a symbol of which the page doesn't say what it becomes, `U.S.A` without the last period, `$1,000`.

#### What a pipeline has

- **`configuration` is kept as it was given**, to the byte, and **a write reads it** with [`steps.Read`](#reading-steps), an event from a seed too. A blank one is the page's own 422 [B4]. Of the other reasons, Buildkite's are a 422 whose words are the twin's, and the twin's a 501 that names the place. The page says no more than that it has to be "a string that Buildkite parses as valid YAML", so that Buildkite refuses the others when a pipeline is saved, and not when it is built, is believed (K29). The twin has to read it then, as what it shows is partly read from it: **a build is never made of one that can't be read**.
- **`env` and `steps` are read from it** [B4], `env` with its keys in the order of the alphabet. A command step is a `script`, a wait a `waiter` and a block a `manual`, in the fields of the page's examples; an input as a block, several commands with a new line between and several artifact paths with a semicolon are believed. A step's key, its plugins and the rest aren't shown, as no page shows them ([K1](#open-questions)), and the top level's `agents` aren't put into a step's.
- **Accepted and not shown**, as no answer on the page has them: `emoji`, `color` and the two [timeouts](#time), which are up to 2,147,483,647 minutes, as a step's is (twin).
- **The repository is on github.com**, and `provider.id` is `github`. No page gives another provider's ID, so any other address is a 501.
- **`provider.settings` are the 18 of the page's example** of a new pipeline, and those that were given over them. Any of the page's settings for GitHub is kept and shown; none does anything yet. The read-only ones are ignored, whatever is in them [B4]. `repository`, which only answers have, is ignored if it is the pipeline's and refused by name if not (twin).
- **`provider.webhook_url`** is empty unless the token has `write_pipelines` [B4]. It leads to the twin, which answers a 501 for now (K16).
- **`tags`** are 10 at most, of 128 characters [B68], and null for none, as in the page's example.
- **Dates are ISO 8601** (K18), and the counts are [those of its builds](#builds-and-jobs).
- **Refused by name**: visual steps (`steps`, `env`), a pipeline template, `teams`, a `public` pipeline. A `clone_mirror_url` is a 422, since clone mirrors aren't enabled in the twin's organisations [B4]. An update ignores `env`, and `steps` beside a `configuration`; without one, `steps` are a 422, as the page says [B4]. What is in an ignored field isn't looked at (believed).

**Lists** have the orders GraphQL has by default [B53]: clusters by name, queues by key, pipelines with the newest first. For REST that is believed (K30). Archived pipelines are in the list, as in GraphQL's.

### Builds and jobs

| Event | Payload | Rules |
| --- | --- | --- |
| `build_created` | `commit`, `branch`, `message`, `source`, `author`, `env`, `meta_data`, `clean_checkout`, `ignore_pipeline_branch_filters` | By a member, never the harness, as a build's creator is a user with an ID. `source` is `api` unless it says `ui`, `webhook` or `schedule`, so a build made over REST and a told one are the same event. `author` is a member's address, shown as the creator |
| `build_canceled` | `reason` | By a member, while REST shows the build as `scheduled`, `running` or `failing` [B2]. `user_canceled_via_api`, or `user_canceled_via_ui` [B38] |
| `job_accepted`, `job_started` | `job` | By the [agent](#agents) that takes the job or by the harness, which then says of no agent that it did. In that order, of a job that is `scheduled` in a queue that isn't paused. Whether the job was the next in line isn't checked |
| `job_finished` | `job`, `exit_status`, `signal`, `signal_reason`, `log` | By the agent that has the job or by the harness. A status from -1 to 255 [B31]. `log` is what [the log](#a-jobs-log) had that wasn't told before. One that was taken and not begun can end with a `signal_reason` that says it never ran (`agent_refused`, `agent_incompatible`, `signature_rejected`, `stack_error`, `process_run_error` [B31]) |

[Below](#unblocking-retries-and-time) are the events of unblocking, retries and time, and [there](#agents-logs-and-artifacts) those of agents.

Each has the `organization`, the `pipeline`'s slug by then and, but for the first, the `build`'s number. **A `job` is its number** in the build, from 0, in the order the jobs were made (twin), and has to be said. It says nothing of where the job is listed, which an [upload](#uploads-of-steps) decides, and no other job ever has it. A build keeps the cluster that its pipeline was in when it was made, for its queues, its uploads and its agents. A build's steps are its pipeline's configuration when it is made, and a later change leaves them alone.

**One function**, `jobs.Plan.Derive` (`internal/buildkite/jobs`), takes the steps and what was reported of each job, and gives each job's state, the build's and its `blocked_state`. It remembers nothing but [whose turn has come](#what-a-retry-leaves-as-it-was), which it is handed back. A test takes random builds from beginning to end, with what people and time do to them, beside a second, slower telling of the same rules. The rows of the build and its jobs keep what it says, and each write that is about a build works it out again (`builddomain/derive.go`), so no list works anything out; another test compares the rows with the function after every event. When a state was reached is the time of the event that brought it about.

#### What a job waits for

- **A command with no `depends_on`** waits for every wait and block before it. A wait or a block waits for every step before it but an input.
- **An input with no `depends_on`** waits for nothing, a wait or a block before it included, and nothing waits for it unless it says so. That is believed, from "an input step doesn't create any dependencies to the steps before and after it" [B65]. Against it is "All steps following the wait step are dependent on this wait step" [B28].
- **`depends_on`** replaces all of that [B28], a later step's key too. Empty, the step can run at once.
- **A failure** stops a wait and a block, and so all that comes after. `continue_on_failure` lets a wait by, and the commands after it. A plain wait or a block further on still sees the failure, and nothing passes a wait that can never end [B23].
- **A named dependency that failed or can never run** stops the step, unless `allow_failure`, or else `allow_dependency_failure`, lets it by [B28]. A wait's `continue_on_failure` does as well (believed). On a step with no `depends_on`, `allow_dependency_failure` does nothing (believed): it can be added "to any step that has dependencies" [B28], which may mean those on a wait or a block too.
- **A cancelled job, or an expired one,** stops all that waits for it, whatever is allowed: "if you cancel a job, any subsequent steps with `allow_dependency_failure: true` do not execute" [B28], nor `continue_on_failure` [B23]. So does a step that can't run for that (believed), and `allow_failure` is no exception (believed). The table in [B28] has an expired one beside a cancelled one, and another sentence of that page has `allow_dependency_failure` cover both (K48). One that timed out is a failure as any.
- **What satisfies**: a job that passed, one that failed softly [B32], a skipped step [B28] and an opened block.
- **`skip`** makes a job `broken`, as the cause is inside the build, with the text as its `broken_reason` [B2]. For `skip: true` that is null (believed, K35).
- **An uploaded step** waits for the step that uploaded it too, unless it has `depends_on`: "they will not run until the uploading step is finished" [B22]. That the step failed stops none of them (believed), as the pages have a hook of a job that fails upload another try, which runs [B40].
- **What names a step that uploads** waits for all that it uploaded too, however far down [B28], under the same `allow_failure` (believed). A step that it uploaded itself, and that names it, doesn't wait for its siblings (believed): two such would wait for each other.
- **A step that isn't there** "will fail" the build without running the one that waits [B28], whatever is allowed. When is believed: once every step that doesn't wait for it is over, as until then one could upload it (K38).
- **Steps that wait for each other** are the twin's refusal: no page has them.

A job that waits is `blocked` if a block it waits for isn't opened, or an input that it names, and otherwise `waiting` [B22]. The block itself is `blocked` too once its turn has come, and `unblockable`. Of one that can never run it is `blocked_failed` or `waiting_failed` at once (believed, from [B28]). When the build fails, every job left in one of those, and in `unblocked`, becomes `_failed` [B22].

#### What a build is

| State | When |
| --- | --- |
| `scheduled`, `running` | A job is with an agent or could be, and nothing failed. `running` from the first job that started |
| `failing` | The same, after a failure that `soft_fail` doesn't allow. `failing_at` is the first time, and stays [B2] |
| `failed` | After such a failure, nothing is with an agent or could be, though a block is still closed: Buildkite's diagram has no way from `failing` to `blocked` [B22] (believed, K38). Against it, for an input: "Input steps block your build from completing" [B65] |
| `blocked` | Nothing failed or is left to run, and a block's or an input's turn has come |
| `passed`, `not_run` | All is over. `not_run` if every step but the waits was skipped |
| `canceling`, `canceled` | Cancelled: a job that runs is `canceling` until its agent reports, and any other that isn't over is `canceled` at once, as [B3] has it for one job. How it ended doesn't matter any more |

- **REST shows a blocked build as its `blocked_state`**, `passed` by default [B24], with `blocked: true`. Of several, the first in the build's order (believed, K38).
- **`finished_at`** is set while a build is blocked, as the page counts "paused" as finished [B2] (believed that it means that). [B22] leaves it out of that list. An unblocked build goes on: if it is blocked still, by the next of two blocks in a row, it has finished again, then (believed, from the diagram's way from `blocked` to `running` and back [B22]). The projection counts it (`builds.finishes`), as its state doesn't change.

#### What a build is made of

- **The top level's `priority`** is that of each command without one. Its `agents` are too; a step with `agents` of its own that lack one of the pipeline's tags can't be built, as the two readings of "overridden" differ there (K27).
- **A command's queue** is that of its `queue` tag, or the cluster's default one. A queue that isn't there, several, or no default one: a 501, as no page says what becomes of the job. In no cluster, nothing is asked.
- **An `author` that is empty** is as none, so the build is by who asked: Buildkite's own Go client sends `{}` with every build that has none (believed). One with a name alone, or who is no member, is a 501.
- **It is refused with a 422 and a `code`** [B2]: `ci_skip`, `branches_disabled` (by the pipeline's `build_branches`) and `branch_mismatch`, asked in that order (believed), unless `ignore_pipeline_branch_filters` is true. It comes after Buildkite's other refusals (believed) and before the twin's own. The words are the twin's, and the page says to match on the code. A pattern is as [B70] has it.
- **An archived pipeline** is a 422: it "won't run new builds" [B69], and the answer is believed.
- **`env` and `meta_data`** are texts. A number and a flag are kept as they are written, as the page's own example sends `true` (believed, K37). Null, a list and an object are a 501.
- **`message`** is null if none was sent (believed, as GraphQL's may be null [B53]).

**In REST**

- **A command's job** has every field of the pages' examples that isn't about parallel jobs or a matrix, and those as null. Its `scheduled_at` is that of the job that uploaded it, or that it is a retry of [B30]. `agent` is null until a job is taken. Then it is the agent, in the fields of the page's example, or left out if the harness took the job and named none.
- **A block's or an input's** has the fields of the example of an unblocked one [B3], and **a wait's**, which no page shows, its ID, key, type and state. Both have no `web_url`. `unblock_url` is the address to [unblock](#unblocking) it at, on the twin, as the page's sentence has it. The page's example has the job's own page there (believed, K71).
- **The pipeline in a build** has the fields of the list's example, without its steps.
- **The lists of builds** are the newest first. `branch` takes `*`, `branch`, `commit` and `state` take `[]`, a part of a second in a time counts, and `state` asks for the build's own state: one that is blocked is `blocked`, not what is shown of it (believed, K36). A state, a time or a flag that can't be is a 501, as no page says. How deep is too deep for the page's 400 isn't given, so it isn't answered.
- **A build's jobs** have a cursor, in the order that they were made in, and not in the build's, which `GET …/builds/{n}` has (believed, K72). So a walk meets each job once, with those that an upload puts among them meanwhile. A state, a `per_page` or a cursor that can't be is a 400, in the twin's words.
- **A build or a job that isn't there** is `No build found` (believed) or `No job found` [B3], a number that isn't one too.
- **A pipeline's counts**: builds that are `scheduled`, and `running` or `failing`; jobs that are `scheduled`, and `running`. "Jobs waiting for agents" are the scheduled ones again (K34).

### Unblocking, retries and time

| Event | Payload | Rules |
| --- | --- | --- |
| `job_unblocked` | `job`, `fields`, `unblocker` | By a member, of a block or an input whose turn has come. `unblocker` is the address of the member who is shown |
| `job_canceled` | `job` | By a member, of a command that is `scheduled`, `accepted` or `running` [B3] |
| `job_retried` | `job`, `auto` | By a member ([when](#by-hand)), or by the twin itself with `"auto": true` ([when](#by-a-rule)) |
| `jobs_retried` | `jobs` | By a member: several of a build's jobs by their numbers, each as if alone, in one change of the build |
| `build_created` | `rebuilt_from` | [A rebuild](#a-rebuild), which says nothing of what it copies |
| `timeouts_set` | `default_command_step_timeout`, `maximum_command_step_timeout`, `scheduled_job_expiry`, `maximum_build_lifetime` | An organisation's, in minutes, for what is made from then on. By an administrator or the harness; the last by the harness alone, as Buildkite's support does it [B37] |
| `job_timed_out`, `job_expired`, `build_lifetime_reached` | `job`, or none | [Time](#time), made by the twin at their second. Told before it, they are refused |

- **A retry is a new job** of the same step, listed after the one before it, with its command, queue, timeout and `scheduled_at`. The one before it stays as it was [B31], and only the latest counts in the function.
- **The twin's own events** are the harness's, as Buildkite's have no actor: a follow-up for a retry, in the transaction that ended the job, and deadlines ([the engine](one-state.md#the-engine)). A seed leaves them out, as the twin makes them itself.

#### Unblocking

The fields given are held against the step's, as the page of the step has its form do it [B24]. That the API does too is believed (K47).

- **Not given**: the field's default (believed); otherwise an empty text, as "the metadata key will still be created" [B24], or a 422 if it is `required`, which a field is unless it says not.
- **A text** has its ends of lines as `\n`, and matches the whole of its `format`. That is read as a Go regular expression, and one that Go can't read, such as `(?=a)`, is a 501 where it matters.
- **A choice** is one of the options' values. Of several, they are a list, or one text with new lines, which is what is kept [B24] (the list is believed).
- **A field that the step hasn't** is a 501 by its name. The page's example sends two and doesn't show the step.
- **A query of `Fields=…`** is ignored: `go-buildkite` sends one beside the body, by a slip (believed, K39).
- **They are the build's `meta_data`** from then on, over what was there, as "the build retains whichever value was written last", 100 KiB each at most [B76].
- **The other refusals** are the page's words and statuses [B3], and the twin's for one that isn't `unblockable` or is open already (422).
- **`BUILDKITE_UNBLOCKER`**, `_EMAIL` and `_ID` are of who last unblocked a job of the build (believed), and a job that has started keeps what it had. `_TEAMS` isn't there, as teams aren't modelled.

#### By a rule

`retry.automatic`, by its page [B31]. What isn't marked is documented there; what the page leaves open is marked believed.

- **All three conditions** have to match, and **the first rule that matches** is the one. If it has made its `limit` of retries, no other is asked (believed).
- **`exit_status: "*"`** is 1 to 255. So `automatic: true` retries neither 0 nor the **-1 of a lost agent or of a timeout** that nobody reports on. A list may have 0, and then a job that passed is retried.
- **A rule with `signal_reason: cancel` that says no `exit_status`** is for a job that timed out, whatever its status, -1 too (believed, K53). One that says `"*"` keeps to 1 to 255.
- **`signal`** is compared without its case and `SIG`, and `none` is for a job with none. `*` for a signal or a reason matches none too.
- **A `limit`** is 2 unless it says, 0 to 10, and each rule counts its own retries of the step, through a person's retries too (believed).
- **Never** for a job that was cancelled, in a cancelled build or at the end of the build's lifetime; nor for an expired one, which has no exit status (believed); nor over 4,000 jobs a build, "including job retries" [B6].
- **The build isn't `failing`** by a job that is retried: `failing_at` is for a "hard, non-retryable job failure" [B2].

#### By hand

- **A job that failed, timed out or was cancelled** [B3], or that expired, as `retry_failed_jobs` has them [B2]; and one that passed, if its step says `permit_on_passed: true`. Each once: the retry is retried next.
- **Not** in a cancelled build or one past its lifetime, in the page's words [B3]; nor if its step says `allowed: false`, for which no page has the answer: a 400 with the step's reason (believed, K47).
- **`retry_failed_jobs`** is one event, `jobs_retried`, so nobody sees or hears of the build with some of them retried. `states` picks among them: `canceled`, `expired` and `timed_out` are the job's state, `soft_failed` a status that `soft_fail` allows, and `failed` any other that isn't 0, or a cancelled or expired job with none, as the GraphQL schema has it [B53]. What a step doesn't allow is left out (believed), and nothing to retry is a 202 with a count of 0 (believed). An empty name, as in `failed,`, is a 400 in the twin's words: only a whole value that is empty means all [B2], and no page has the other.
- **A build that failed goes back** to `running`, or `failing` if something else still fails it. `started_at` is then the time of the retry, as it "can be more recent than some of its jobs'" [B22] (that it is this moment is believed), and `failing_at` stays [B2]. If no job of it ever started it is `scheduled` (believed).

**In REST, what each of two jobs says of the other.** No page has a job that was retried, so this is put together from the tables [B2], the examples of a retry [B2] [B3] and the GraphQL schema [B53] (believed, K47):

| Field | On the job that was retried | On its retry |
| --- | --- | --- |
| `retried`, `retried_in_job_id` | true, and the retry's ID | false and null, until it is retried itself |
| `retry_type` | `manual` or `automatic` | null, as the example has it beside a `retry_source` |
| `retried_by` | The user, or null for a rule's | null |
| `retries_count` | As it was: null for a step's first job | How many jobs of the step were before it |
| `retry_source` | As it was: null for a first job | `job_id`, the job before it, and `retry_type` |

A build shows the latest job of each step unless `include_retried_jobs=true`, and so do its counts; the list of jobs shows all unless it is false. `BUILDKITE_RETRY_COUNT` is `retries_count`, or 0.

#### What a retry leaves as it was

- **What has ended stays so**, with its times: "the history of retried jobs is preserved and immutable" [B31]. A test holds every job of its random builds to that.
- **A step whose turn has come isn't held again** by a retry of what it waited for (believed): no diagram has a way back from `scheduled` [B22]. So a wait that ended stays over, a command after it can still be taken, and a block can be opened. A later wait or block whose turn hadn't come waits for the retry.
- **An upload does hold it again**, if nobody has taken it: the upload can put a wait before it.
- **`replace`** takes a retry that is pending away, and its step with it: the key is free, and the attempts before it stay as what was, in no step (believed, K49). They still name a retry that is a 404.

#### Cancelling a job

A job that nobody has started is `canceled` at once, a running one `canceling` until its agent reports, however long that takes. Either fails its build, unless `soft_fail` allows it [B38]: a job with no exit status only if it allows any (believed). The refusals are the page's [B3].

#### A rebuild

It copies the commit, branch, message, `env` and the meta-data the build was made with, and the configuration that its steps came from, not the pipeline's of now. The pages say that of the configuration and the meta-data for a triggered build after its parent's deadline [B37]; for any other, believed (K51). Its source is `api`, its creator who asked (believed), and its lifetime its own, whenever the first one's ended [B37]. The pipeline's filters of branches and `[skip ci]` aren't asked (believed); `allow_rebuilds: false` is a 422 in the twin's words.

#### Time

| Deadline | When | What comes of it |
| --- | --- | --- |
| A timeout | After the job started: the step's own `timeout_in_minutes`, or the pipeline's default, or the organisation's, and no more than either's maximum [B36] | `timing_out`, for its agent to report how it ended, and then `timed_out`. If nobody does in 10 seconds, the twin ends it with -1, `SIGTERM` and `cancel` |
| Expiry | 30 days after the job was made, or the organisation's shorter setting [B36], if it is `scheduled` | `expired`, which fails the build |
| The lifetime | 30 days after the build was made, or less, `max_lifetime_at` [B37] | A build that is `scheduled`, `running` or `failing`, or blocked as `running`, is cancelled with `maximum_lifetime_reached`. A blocked one is over as its `blocked_state` says, and its blocks stay `blocked` |

- **The 10 seconds** are what an agent allows a process to stop in [B36] [B15], and the status, the signal and its reason are the pages' [B36] [B31]. That Buildkite itself ends the job after them is believed. A job that a person cancels has no such end, as no page gives its status.
- **A timeout is a job's from when it is made** (believed), and its retry's. There is none unless something says: the Free plan's 4 hours [B6] are for a `timeouts_set` to say.
- **Of several at one second**: a stopped job's end, a timeout, an expiry, then the lifetime, and jobs in the build's order (twin). So by default a job nobody takes expires, and has failed its build as the lifetime ends (K50).
- **From the lifetime's second** a retry, an unblocking and an upload are refused, of a build that is over too, in the page's words and statuses [B2] [B3]: 400 for a job, 422 for `retry_failed_jobs`. What an agent has in hand it can still report.
- **On the second** (twin): Buildkite sweeps for expired jobs each hour, and for overdue builds at no stated interval. The page has the lifetime enforced from 2027-01-11, and the twin at any date (K5).
- **A timeout can be longer than time**: one that would end after the year 9999 never does.
- One move of the clock over all of it, and small ones with reads between, give the same: a test holds random builds to that.

### Agents, logs and artifacts

An agent is told, never run: [`PUT orgs/{slug}/agents/{agent}`](#setting-a-world-up) connects one, and [rules](#rules-that-run-jobs) or a story in Go say what it did.

```mermaid
flowchart LR
    c["agent_connected"] --> a["job_accepted, job_started"]
    a --> w["job_log_written"]
    a --> u["steps_uploaded"]
    a --> f["artifact_uploaded"]
    w & u & f --> e["job_finished, with a log"]
    w & e -.->|"text, or a digest"| b[(blob store)]
    f -.-> b
```

| Event | Payload | Rules |
| --- | --- | --- |
| `agent_connected` | `name`, `cluster`, `tags`, `priority`, `hostname`, `ip_address`, `version`, `os`, `arch` | By a member, who is shown as its `creator`, or by the harness, and then there is none. [Below](#agents) |
| `agent_disconnected` | `agent` | By the agent or the harness. Not with a job, which it finishes first [B15] |
| `agent_lost` | `agent` | By the harness, as a told agent has no heartbeat. A job it has ends with the exit status -1 [B15], which [a rule](#by-a-rule) may retry |
| `agent_stopping` | `agent`, `force` | By an administrator. With `force`, which over REST is the default, "the job and the build will be canceled" [B45] if it has one: the job is `canceling` until the agent reports. `cancel_reason` is null, as none of the page's is for it (believed, K52) |
| `agent_paused`, `agent_resumed` | `agent`, `note`, `timeout_in_minutes` | By an administrator. 5 minutes at first, then what the last pause had, 10,080 at most [B45] [B72]. It ends by itself, off the clock |
| `job_log_written` | `job`, `log` | What a job that runs wrote since the last time |
| `steps_uploaded` | `job`, `definition`, `replace` | By a job that runs, in a build that isn't cancelled. [Below](#uploads-of-steps) |
| `artifact_uploaded` | `job`, `path`, `mime_type`, `content`, or `state`, `file_size` and `sha1sum` | By a job that runs. [Below](#artifacts) |
| `artifact_deleted` | `job`, `artifact` | By an administrator. The artifact is its number among the job's, from 0 (twin) |

**A `log` and a `content`** are the text itself, or `{"digest", "size", "data"}` as [any blob](packages.md#the-blob-store) is told. It is written as a text if it is UTF-8, so a seed can be written and read by hand. One with a digest alone names a blob that is there: an event whose bytes aren't is refused, naming them.

#### Agents

- **A name is one agent's at a time** in an organisation (twin; Buildkite's needn't differ). One that has gone leaves its name to the next, which is another agent with its own ID.
- **Tags are `key=value`** [B45], one of each key (twin). The `queue` one is the queue it is in, by its key, and without one the cluster's default queue. With neither it "will fail to connect" [B43].
- **What an agent can take**: a job of its own organisation, cluster and queue, all of whose other rules its tags match, `*` and no value being any [B71], while it has no other, isn't paused and isn't stopping. Whether the job was the next in line isn't checked.
- **`connection_state`**: `connected`; `stopping` once it is told to; then `disconnected`, or `stopped` if it was told to; or `lost`. `stopped_at` is when it was told to, as GraphQL's says [B53].
- **In REST**, what wasn't said of an agent is left out: its host, address, version, system. `user_agent` is written as the page's example is, once the version, the system and the architecture are known (believed). `registration` is null, as agent tokens aren't modelled: "null if it can't be determined" [B45]. A pause isn't shown, as no field of the page has it. `job` is the job it has, whose own `agent` is null, as in the example.
- **The list** has the connected and the stopping ones [B45], the newest first (believed, K40), with the page's four filters, each exact.
- **Refusals** are the page's words [B45], and `No agent found`. Stopping one that is stopping is the 400 for one that isn't connected (believed).

#### Uploads of steps

- **`definition` is a text**, YAML or the JSON an agent sends (K3), read by [the reader](#reading-steps). One that can't be read or added is refused, and no event: Buildkite would answer `rejected`, and the step uploads' endpoints, which list those too, aren't served.
- **The steps go in right after the step that uploads**, so those of a second upload come before the first's [B41].
- **Its top level's `agents` and `priority`** are of the uploaded steps alone, and the configuration's `agents` aren't put into them (believed, K41).
- **Its top level's `env`** is set "on each of the command steps in the pipeline that have not already started running", and on those of later uploads [B74]. So it reaches the configuration's steps, earlier uploads' and those that an agent has taken and not begun. Of two uploads that set one variable the later counts (believed, from the same page's warning). A job keeps what it had as it started.
- **`replace`** "removes all pending steps from the build" [B40], wherever they stand: jobs that wait, are blocked, are scheduled or can never run, [a retry](#what-a-retry-leaves-as-it-was) among them. Those that an agent has taken, that are over, opened or skipped stay (believed but for the running and the completed ones). What is removed is gone from REST too (believed), and its key is free.
- **Refused as Buildkite does**: a key that a step of the build has, and a build that isn't running, both with the page's words [B41]; over 500 jobs an upload, 500 uploads or 4,000 jobs a build, those removed included (believed) [B6].
- **Refused by the twin**: steps that then wait for each other.

#### A job's log

Kept as the bytes it was told, in the pieces it was told in, and nothing is added or taken out: colours, the agent's timestamps (`ESC _bk;t=<ms> BEL`), a pseudo-terminal's `\r\r\n` and the marks of groups [B73].

| Form | Asked for by | What it is |
| --- | --- | --- |
| JSON | default | `url` (the build's address of it), `content`, `size` in bytes and `header_times` [B3] |
| Text | `.txt`, `Accept: text/plain` | The bytes as they are, with their length [B3]. Whether Buildkite makes them valid UTF-8 first, as a sentence about ranges suggests, is K42 |
| HTML | `.html`, `Accept: text/html` | "As rendered by Terminal" [B3], whose output no page describes. So a log with no code for a terminal is its text, escaped, with line ends as `\n` (believed), and any other is a 501 that names what it has. The agent's timestamps are such codes, so most real logs are |

- **`header_times`** has a time for each line that begins, after any timestamps, with `---`, `+++` or `~~~` and a space. `^^^ +++` opens the group before it and has none (believed). The time is the last timestamp before the mark, in nanoseconds as in the example; without one, when the twin was told that piece (twin).
- **In JSON, a byte that isn't UTF-8** is `U+FFFD` (believed).
- **A job that hasn't started, or wrote nothing**, has an empty log: `""`, 0 and no times (believed, K43). One that runs has what was told so far.
- **`HEAD`** has the size of the stored bytes and `Accept-Ranges`, whatever the form [B3].
- **A tail** is `Accept: text/plain` with `Range: bytes=-N`: a 206, all of it if `N` is more, however large (believed). Another form of range, or no such `Accept`, is a 400, on `log.txt` too, and an empty log a 416 [B3]. Their words are the twin's.
- **Sent without holding the twin**, and never whole in memory: the request finds the pieces under the lock, and they are read a chunk at a time after it. A piece never changes, so a log that grows meanwhile is sent as it was. One that can't be read to its end cuts the connection off, so nobody takes it for whole.
- **The build in a log's address** can be its ID as well as its number, as [`bk build download`](#buildkites-own-clients) asks so (believed, K70). In any other address it is the number alone: the pages of builds and of artifacts say that theirs require it [B2] [B46].
- **Over 1,024 MiB** Buildkite cancels the job [B6], which the twin refuses by name.
- **A wait's and a block's job** has no log, artifacts or environment: a 501, as no page says. Deleting a log isn't served: no page says what is there then.

**Its environment** is "the one returned by the REST and GraphQL APIs" [B74]: the configuration's `env`, the build's, the step's and Buildkite's own, each over those before. That of the [uploads'](#uploads-of-steps) top levels "is equivalent to setting the `env` attribute on every step", so it is over the build's, and the step's own is over it (believed, K41). Buildkite's are those of the page's example, and those that B74 has as set by Buildkite and the twin knows (believed, K44); `BUILDKITE_PLUGINS` isn't there yet. `BUILDKITE_TIMEOUT` is the job's in minutes, or `false` [B74]. An agent's name, ID and tags are there once one that is named has the job. A null in an `env` is a 501. As text it is sorted `KEY=value`, in double quotes where a tool such as dotenv needs them (believed).

#### Artifacts

- **States** [B46] [B53]: `finished` with its bytes; `new`, begun and not yet stored, and `error`, which have none and say their size and sum; `deleted`; and `expired`, 30 days after the upload [B6] [B75], off the clock. Told again of a path that is `new`, the event says how that one ended.
- **A `path`** is from the job's directory, and has no empty segment, `.` or `..`, which a client folds away in the address of a download (twin).
- **`sha1sum`** is worked out from bytes that are in the event, and has to be told with a digest. `mime_type` is as told. `dirname` of a file in no directory is `.` (believed).
- **Lists** are in the order of the uploads (believed, K40), a page at a time. `state` is one of the five or a 422; `path` is exact, or has `*` for any text, a slash too (believed).
- **Deleted**: "it will not be returned by the artifact APIs" [B46], so it is a 404 and in no list; but the same page has a filter for `state=deleted`, which finds it, and a 410 for its download (K45).
- **A download** is a 302 whose `Location` and `url` lead to the twin itself, at `/_artifacts/…?Expires=…&Signature=…`, which needs no token and counts against no limit. It is good for 60 seconds of the clock [B46], and for that artifact alone. After that, or changed, it is a 403 in Amazon S3's XML, and of an artifact that has gone since a 404 (believed: the page's example is an address of S3's). It gives the bytes as `mime_type`, `Range` included, and to a range that isn't there S3's 416.
- **A download of one that is `new` or `error`** is a 501. An expired one is the page's 410, with `expired_at` [B46].
- **Over 5,000 a job, or 10 GiB**, is refused [B6].

### Rules that run jobs

A harness says at [`/__control/runners`](runners.md) how jobs go, and the twin tells of them as an agent would, on the clock: `job_accepted` and `job_started` in one second, then what the job leaves and `job_finished` in another. Without a rule a job stays `scheduled`, as on Buildkite with no agent. The rules are the twin's own; what of Buildkite's they meet is marked below.

A pipeline whose first job uploads the rest, with tests that fail once and pass when their step retries them:

```sh
curl localhost:8081/__control/runners -d '{"name": ":pipeline:", "run_for": 5, "outcome": {"exit_status": 0,
  "uploads": [{"definition": "steps: [{command: make test, key: test, retry: {automatic: true}}]"}]}}'
curl localhost:8081/__control/runners -d '{"name": "test", "labels": ["retry=0"], "run_for": 60, "outcome": {"exit_status": 1, "log": "FAIL\n"}}'
curl localhost:8081/__control/runners -d '{"run_for": 60, "outcome": {"exit_status": 0, "log": "ok\n"}}'
```

**A rule matches a job by**

|  |  |
| --- | --- |
| `name` | Its step's key, or its label |
| `labels` | Its `agents` rules as written (`os=linux`), and `queue=` with the queue it was given if it names none. The twin's own: `organization=`, `pipeline=` (its slug as the job came to be scheduled), `branch=`, and `retry=`, how many tries of the step were before it, as `BUILDKITE_RETRY_COUNT` |
| `runner` | [An agent](#which-agent), if the job is to have one |

**`outcome` is**

| Field |  |
| --- | --- |
| `exit_status`, `signal`, `signal_reason` | As [`job_finished`](#builds-and-jobs) has them. The first has to be said |
| `log` | The whole log, told as the job ends: a text, or `{"digest", "size"}` of [one that is there](#agents-logs-and-artifacts). A job that runs has an empty one |
| `uploads` | Steps that it adds, in this order, each a `definition` and maybe `replace`, as [`steps_uploaded`](#uploads-of-steps) has them |
| `artifacts` | Files that it leaves, each a `path`, a `mime_type`, a `content` and, for one named by digest, a `sha1sum`. Then comes its end |

- **An outcome that no job can have is refused with the rule** (422), as is a document of steps that can't be read or a blob that isn't there.
- **An upload that the build then can't take**, such as of a key that it has, fails the job: with 1, or the outcome's own status if that isn't 0, and why in its log. "Together they ensure a failed `pipeline upload` also fails the build step" [B40].
- **Name the job that uploads.** A rule for every job that uploads steps runs those too, which upload more, until the build's quotas end it.
- **One of [the reasons that a job never ran](#builds-and-jobs)** ends it as taken, with no start, `run_for` after that, and allows no uploads or artifacts.
- **A retry is another job**, matched and counted again: `"times": 1` fails one job, and `retry=0` the first try of each.
- **A job that is `canceling` or `timing_out`** ends at that second, with -1, `SIGTERM` and `cancel` ([K52](#open-questions)) and none of its outcome. If its rule gave it no `outcome` its runner is lost: a timeout ends it after [10 seconds](#time), and nothing ends one that is cancelled.
- **At one second** what a rule has due comes before what [time](#time) brings on: a job that runs for as long as its timeout has made it (twin).
- **The answer to a request that writes** is of what the write came to. A rule with no `start_after` starts a new build's jobs at once, and the build is `scheduled` all the same in the answer to its creation, on any clock.
- **Who takes a job before its rule does** has it, and starts and ends it.
- **A paused queue** gives out nothing [B44]. Its jobs are taken as it is resumed, and those that run go on.

#### Which agent

**With no `runner`**, the harness reports, as in a story that names no agent: there are as many runners as jobs, whatever their queue and tags, and a job's `agent` is left out. Agents that are connected are passed over, paused or not.

**With one**, a name in which `*` is any text, a job goes to a connected agent of that name that [can take it](#agents). They are the harness's [to connect](#setting-a-world-up). An agent has one job at a time, so a job waits until one is free: resumed, or past the end of its pause, or connected. One that is told to stop finishes what it has and takes no more; that it then disconnects is still the harness's to say.

- **Of the jobs that wait**: the highest `priority`, then the oldest `scheduled_at`, then the build's order [B34]. The page breaks what ties are left by ID; the twin takes the older build's (twin). The order holds without a `runner` too, for which job a rule's `times` counts first.
- **Of the agents that could take it**: the highest priority, with those that have none last [B35], then the one that "most recently completed jobs successfully" [B35], then the first that connected (twin).
- **A retry** goes to the agent that last finished any job, or, in a queue with `prefer-different`, to another than had the last try if one is free [B35]. That the first comes after priority and the second before it is believed (K69).

Concurrency groups, which would hold a job back, are [refused with their steps](#what-becomes-of-each-attribute).

### Webhooks

An organisation's webhook notification services are told of its builds, jobs and agents, by [the engine's outbox](server.md#the-outbox): what is sent is worked out in the transaction of its cause and frozen, each once, sent one at a time and in the order of the writes, with the twin free meanwhile, and what came of it is an event.

| Event | Payload | Rules |
| --- | --- | --- |
| `notification_service_created` | `provider`, `description`, `url`, `token`, `token_mode`, `tls_verify`, `events`, `queues`, `branch_configuration`, `scope`, `pipelines`, `clusters`, `build_states` | By an administrator, never the harness, as a webhook says who made it. `provider` is `webhook`: the others are refused by name. 15 for an organisation at most [B6] |
| `notification_service_updated` | `service`, the same but `provider` | What is left out stays. Another `scope` begins with nothing in it (twin) |
| `notification_service_enabled`, `_disabled`, `_deleted` | `service` | By an administrator. One that is disabled is sent nothing |
| `webhook_delivery_attempted` | `delivery`, `ended`, `status`, `headers`, `body`, `duration` | Recorded by the twin alone. `ended` is `answered`, `refused`, `unresolved`, `untrusted`, `timed_out` or `broken` (twin) |

Each has the `organization` too. **A `service` is its number**: how many the organisation made before it, and one more (twin). `pipelines` are slugs, `clusters` names, and `queues` each a `cluster` and a `queue`'s key.

**Over REST**, all seven operations of the page [B80]: the list, with a cursor, one, create, update, delete, enable and disable. The token is in the answers in full, as the page says. What the page's example answers for what it wasn't sent are the defaults: `version` 3, `token_mode` `token`, `tls_verify` true, no queues. An unknown field is the page's 422 here, unlike [elsewhere](#a-requests-body), in words of the twin's. Without a token or without events there is a 501, as no page says what one then has (K64). A pipeline that is deleted goes from the services that name it, and one that is left with none hears of no build and can still be changed.

#### What is sent, and when

| Webhook event | Sent when | How sure |
| --- | --- | --- |
| `ping` | The service is made or changed: "settings have changed" | [B81]. That it is asked for as the others are, and what enabling sends: K65 |
| `build.scheduled` | A build is made, whatever becomes of it at once | [B19] |
| `build.running` | It comes to run: from its first job, and again from a block that is opened, or after a retry | [B19]; from a block [B18]; after a retry, believed |
| `build.failing` | It comes to be `failing`. One whose last job fails is `failed`, and never was (believed) | [B19] |
| `build.finished` | It comes to a state that is over, or to a block, with `blocked: true` | [B19]. Again as one block is opened and another holds the build (believed, K60) |
| `job.scheduled`, `job.started` | A command's job comes to be `scheduled`, the first time, or `running` | [B20]; the first time alone, K68 |
| `job.finished` | A command's job is over: finished, cancelled, timed out, expired, or skipped by its step | [B20]; those that never ran, believed, as [B82] has a `broken_reason` in it (K63) |
| `job.activated` | A block or an input is opened | [B20]; an input's, believed |
| `agent.connected`, `agent.lost`, `agent.stopping` | The [events](#agents) of the names | [B21] |
| `agent.disconnected`, `agent.stopped` | An agent goes: the second, and not the first, if it was told to stop (believed) | [B21] |
| `build.skipped`, `job.promised_exit_status`, `agent.blocked`, `cluster_token.registration_blocked` | They can be asked for, and nothing the twin models causes them | [B18] |

- **They come from what an event changed**, which is noted as a build is derived (`state_changes`, `buildproj.Changes`), and not from its type or from the build's state alone: whatever changes a job tells of it, and two blocks in a row are two events though the build is `blocked` before and after.
- **Several of one event**: an agent's; then that a new build is scheduled; the jobs that were opened, began or ended, in the build's order; what the build has come to; and the jobs that can now run (twin). In the page's words a webhook "may represent a later version of the object than the one that triggered the event" [B18], and here every body is as the event left things.
- **Withheld**, which [`/__control/webhooks`](webhooks.md#driving-it) lists with the question: a wait that is over (K62), a build that goes on without having ended (K61), enabling (K65), agents for a webhook of some pipelines (K66), and a job that can be run once more (K68).
- **At most 999 of one event are sent (twin)**, such as `job.scheduled` of a build's 100 jobs to 10 services. The last then stands for the rest, `withheld`, and says how many.
- **A blocked build that its lifetime ends** sends nothing [B19] [B37], and one that it cancels what any cancelled one does.

**Who hears**: a service that is enabled, asks for the event, and is about it.

| Filter | Of builds and jobs | Of agents |
| --- | --- | --- |
| `scope` `some_projects` | Those pipelines [B80] | Withheld (K66) |
| `exclude_projects`, a private preview | All but those | But for those in an excluded pipeline's cluster [B18] |
| `some_clusters` | The pipelines in them now | The agents in them (believed) |
| `some_teams` | Refused by name |  |
| `branch_configuration` | As [a pipeline's](#what-a-build-is-made-of) [B70] | Not asked (believed) |
| `cluster_queue_ids` | Jobs in those queues, and so no block; builds aren't asked [B80] | Not asked [B80] |

A ping goes to its own service whatever that is narrowed to. `build_states` are kept and shown, and narrow nothing: the setting's page has none for webhooks (K64).

#### The request

A POST of JSON, with `X-Buildkite-Event`, and one of:

- **`X-Buildkite-Token`**, the token as it is.
- **`X-Buildkite-Signature`**, `timestamp=…,signature=…`: the hex HMAC-SHA256, with the token as its key, of the timestamp, a dot and the body, which is how the page's example checks it. The timestamp is "when the webhook HTTP request was dispatched" [B18], so it is made as the webhook is sent, off the twin's clock: **on a step or manual clock a consumer that compares it with its own will find it old**.

`Content-Type: application/json` is what the pages of two other products say (believed of this one), and there is no `User-Agent`, as no page has it.

**Bodies** are REST's objects, made by the same code and held against [the description](#the-description), beside `event` and `sender`, the `id` and `name` of who made the webhook:

| Event | Has |
| --- | --- |
| `ping` | `service` (`id`, `provider`, `settings.url`), `organization` [B81] |
| A build's | `build`, without `jobs` as the page says, and without `pipeline` (believed, K67); `pipeline` whole [B19] |
| A job's | `job`, `build`, `pipeline` [B20] |
| An agent's | `agent`, with the job it has [B21] |

- **A pipeline's `provider.webhook_url` is empty**, as REST has it for whoever may not change the pipeline [B4]: its receiver holds no token, and the address is a secret (believed).
- **Of what a seed tells of** the body is made as somebody lists it or has it sent, from what was read when it happened, and is the same to the byte.
- **Addresses of the API** are at `--api-url`, or at the address the twin listens on.

#### What comes of it

- **Any answer is the end of it**: a 500, a refused connection or no answer is recorded, and nothing is sent again (K7). The page speaks of "the last 20 webhook requests and responses" and of no retry [B18].
- **10 seconds to answer in (twin)**, while the clock runs. No page of Buildkite's has a time; it is what [GitHub gives](webhooks.md#time-and-failure). On a simulated one a second isn't real, and only the harness ends a wait.
- **A service is never turned off by failures**, though the page has "any previous disabled or broken state" to clear [B80], and no word of how one breaks (K7).
- **Redirects aren't followed**, and a target that isn't loopback has to be [allowed](webhooks.md#outbound-access) with `--webhook-allow` (twin).

**Driving it** is as [on GitHub's twin](webhooks.md#driving-it): while the clock runs the twin sends what is due by itself, and else `POST /__control/webhooks/deliver` does, `POST /__control/webhooks/wait` waits for quiet, and `GET /__control/webhooks` lists each webhook with its request and what came of it. A token is shown as `********` there. What a seed tells of is `past`, and announced to nobody unless [asked for](webhooks.md#replay). There are no fault rules for them yet.

```sh
curl -H 'Authorization: Bearer fake-token-owen' http://127.0.0.1:8081/v2/organizations/acme/services \
  -d '{"provider":"webhook","settings":{"url":"http://127.0.0.1:9000/","token":"a-secret","events":["ping","build.finished","job.finished"]}}'
curl -X POST http://127.0.0.1:8081/__control/webhooks/deliver
```

### Buildkite's own clients

They are consumers that nobody here wrote, and Buildkite's: what they ask for is [a cross-check](#the-shape-without-a-description), and no evidence of what Buildkite answers. Two are run against the command, each at [a pinned version](tools-and-shipping.md#buildkites-clients):

| Client | Point it at the twin | What each call came to |
| --- | --- | --- |
| `go-buildkite`, Buildkite's Go client | `buildkite.WithBaseURL("http://127.0.0.1:8081")` | [every method](../cmd/buildkite-twin/testdata/go-buildkite.txt) |
| `bk`, its command line | `BUILDKITE_REST_API_ENDPOINT=http://127.0.0.1:8081/`, `BUILDKITE_GRAPHQL_ENDPOINT=http://127.0.0.1:8081/v1`, `BUILDKITE_API_TOKEN`, `BUILDKITE_ORGANIZATION_SLUG` | [its commands](../cmd/buildkite-twin/testdata/bk.txt) |

- **A call is served or refused by name**, and what the client reads of an answer is what was sent. The two files are the lists, and a test fails when one changes.
- **`bk` asks GraphQL** for the user with an address, for the jobs of a queue, to invite somebody and to add GitHub's webhook to a pipeline. The twin has no GraphQL, so those are a 404. Without `BUILDKITE_GRAPHQL_ENDPOINT` they go to Buildkite.
- **`bk build view` needs annotations**, which aren't served; with `--summary` it doesn't. [What else they lack](../tasks/backlog/buildkite-client-gaps.md).
- **Not run**: what of `bk` opens a browser, logs in, installs an agent, pushes with git or fetches from GitHub.
- **Both wait when they are refused by a limit**, in real time, by the seconds that the 429 has, and give up when they have asked four times. Unless the clock runs that minute doesn't end by itself: [turn the limits off](#rate-limits), or move it.

[`examples/buildkite`](../examples/buildkite/main.go) is a consumer to copy, on the first of them: a backend that starts builds and waits by webhook, and a report on a month of builds. The [README](../README.md#with-a-backend-a-report-and-bk) runs both, and `cmd/buildkite-twin/example_test.go` in more ways.

### Serving an operation

```mermaid
flowchart LR
    R["the route table"] -->|"no such path"| N["404 Not Found"]
    R --> A["the token"] -->|"none, or no good"| U["401"]
    A --> L["both rate limits"] -->|"over one"| M["429"]
    L --> S["the scopes"] -->|"one is missing"| F["403 Forbidden"]
    S --> O["the path's organisation"] -->|"not the token's"| G["404 No organization found"]
    O --> V["served.txt"] -->|"not listed"| I["501, by name"]
    V --> H["ogen's server, then service.go"]
```

To serve one more: add its name to [`served.txt`](../internal/buildkite/rest/served.txt), run `mise run gen`, and write its method in `internal/buildkite/rest`, which doesn't compile until it is there. By then the token, its scopes and the organisation of the path are checked, and the limits, the 404s and `HEAD` are as every operation has them.

- **A body is built as an `object` and decoded into the generated type** (`represent`, `rep.go`). A field the description lacks, or a required one left out, is the twin's own 500 and never sent, so a mistake can't reach a consumer as a plausible value. It is done once for a whole body: what builds a part, such as `x.organization`, gives an `object` to put in another.
- **A read's refusal is `x.fail`**, for every status, and what the twin doesn't model `x.notImplemented`.
- **An answer that isn't one JSON body** is served by hand: ` by hand` after its name in `served.txt`, and its function in `rest.go`'s `hands`. It decides holding the twin, and leaves in `x.after` what writes the answer once the twin is let go, for as long as the client takes ([`origin.Later`](server.md#answering)).
- **A query is read as sent** (`x.query`), once it is known to be one: what can't be read, such as `branch=100%`, and a name that no page has for the operation are a 501 before a method runs (twin, K39). The names are the description's, and `x.page` and `x.link` do the lists that have pages.
- **A path is taken as asked**: an empty segment is a 404, not a redirect to the path without it (believed).
- **A write reads its body with `x.body`** ([below](#a-requests-body)) and does one write as the token's user, with `s.append`. The domain alone judges it, by the rules a seed is held to, and `write.go` answers [its refusal](server.md#refusals): a kind of the domain's by its row in `answers`, or in `answersOf` where one operation's differs, and what is wrong with fields as the body's faults are. `s.appendUnless` tells what only the request says together with it, and `s.stands` asks before the body is read, as unblocking does.
- **Addresses** of the API are at the origin the request reached, or `--api-url`, so that a client that follows one comes back. Those of Buildkite's own pages stay `https://buildkite.com`: `TestAddressesStayOnTheTwin`, which `github-twin` and `npm-twin` have too, says which may lead out.
- **Dates** have milliseconds, always `.000`, but in the access token's body, whose example has none (P).
- **CORS**: the two headers the overview gives are on every answer. It writes the first as `Access-Controller-Allow-Origin`, taken as a slip for `Access-Control-` (believed).

**What generates it.** `gen` trims the description to the operations of `served.txt` (`openapi.json`) and ogen makes a server of that. The trim takes out what is done by hand: the refusals, the query parameters (ogen takes `branch` and `branch[]` for one), a path's numbers (a build number that isn't one is a 404, not ogen's error), request bodies, the headers, and every default, which the decoder would fill in. What a served operation takes in its body goes in a table of its own (`bodies_gen.go`). An agent's `job` gets a schema of its own, whose `agent` is always null: a job has an agent and an agent a job, and ogen's code of that loop doesn't compile. The rest of slice 1 generates and compiles this way too, though no test compiles it. ogen writes the keys of an object that takes any key, such as `env`, in a random order, so [the step that sorts them](rest-codegen.md#regenerating) runs here as it does for GitHub's server.

### A request's body

`x.body` (`body.go`) decides what a bad one is answered with, for every operation. No page says it of pipelines or queues, but several say it of newer endpoints:

| Body | Answer | How sure |
| --- | --- | --- |
| Not JSON, or JSON that isn't an object | 400 | "The request body isn't a valid JSON object", of pipeline triggers and cache registries (P). For these operations, believed, and its words are that sentence |
| None, or blank | As `{}` | Believed: a pause's body is optional |
| A value of another type, or outside a list | 422 | Of the organisation's banner, workload identities and Test Engine's workflows (P); for these, believed |
| A required field that is missing or null | 422 | The status and the shape: [B4] [B44]. The words, `can't be blank`, are Rails' own (believed), but for a configuration's |
| A field that no page has | 501, by its name | (twin) Newer endpoints refuse one with a 422 (P). An older one may as well ignore it (K31) |
| A null that no page allows | 501, by its name | (twin, K31) |
| A field that the twin doesn't model | 501, by its name | (twin) |

- **A 422 has the shape of the operation's page**: for a pipeline, `Validation Failed` with `errors`, each a `field` and a `code` [B4]; for a queue, one message, `Validation failed: Key can't be blank` [B44]. The table takes which from the description's quoted bodies, so a new operation needs nothing. One whose page has no body, such as a rebuild, takes none but `{}` (K74), and a `DELETE`'s isn't looked at.
- **Every fault is told at once, Buildkite's before the twin's**, and the body's form before what it says.
- **`Content-Type` isn't looked at**: "The data encoding is assumed to be `application/json`" [B1]. Newer endpoints answer 415 to another (P).

### Refusals of the API

| Answer | Body | How sure |
| --- | --- | --- |
| 401: no token, another scheme (Basic isn't supported [B1]), or a token unknown, revoked or expired | `Authentication required. Please supply a valid API Access Token: https://buildkite.com/docs/apis/rest-api#authentication` | The status after a revocation: [B58]. The rest and the words: believed, from memory |
| 403: the token lacks the operation's scope | `Forbidden` | The status: [B57] and many REST pages. The words are what three operations on pipelines quote for a refusal [B4]; for a scope, believed |
| 404 for an organisation that isn't the token's, or isn't | `No organization found` | The page quotes it for one with no active plan [B1]; for these, believed |
| 404 for a cluster, a queue, a pipeline or an artifact that isn't there | `No cluster found`, `No queue found`, `No pipeline found`, `No artifact found` | Believed, after `No job found` [B3] and `No agent found` [B45] |
| 400, 422 for a body | [above](#a-requests-body) |  |
| 404 for a path nobody documents | `Not Found` | Believed |
| 429 | [below](#rate-limits) | [B5] |
| 501: an endpoint that no page has and [a client of Buildkite's own](#buildkites-own-clients) asks for | `not implemented`, the method and the path | (twin): a 404 would say that Buildkite has no such thing |
| 501: an operation whose page asks for `view_teams`, six of teams | `not implemented`, and the scope | (twin): the list of scopes [B10] hasn't got it, so nobody's token could have it |
| 501: an endpoint not served, or a JWT for a token (a public-key credential) | `not implemented`, the operation and its page | (twin) |

**The order.** The scope comes before what a token reaches: "Missing a required scope returns `403 Forbidden`", and "Having the scope without Resource access" the 404 [B57], said of workload identities. The rest of the order is believed.

### Rate limits

Two counts a minute: 200 requests for an organisation, and 50 for each of its users in it [B5] [B6]. A third, of 2,000 for the organisation, is of the pages of its own list of builds that end past the 1,000th [B5] [B6]; only those have its headers. A request counts against both, and against the token's organisation whatever it asks for (K25).

- **`GET /v2/organizations/{org.slug}/rate_limit` doesn't count**, and so is never a 429 [B5]. The twin doesn't serve it yet: it answers its 501, with how the limits stand in the headers (believed). `x-uncounted` in the description marks it.
- **Every answer to a good token has both sets of headers**, a 403, a 404 and a 501 included, and each of those counts. A 401 has none (believed).
- **What is refused counts too**: the page's 429 has `current` 55 for a `limit` of 50.
- **`RateLimit-Warning` and `RateLimit-User-Warning`** are there while nothing remains, so on the last request that is served as well [B5].
- **Over both**, the 429 names the organisation's (believed).
- **A window is a minute of the clock**, for everybody at once (believed, K23).

**So the command's clock runs, at the machine's time, unless it is told otherwise** (twin), where the other twins' doesn't. A read doesn't move a simulated clock: a consumer that polls uses up its 50, is told to wait for the rest of a minute, and would wait for ever. On the real time it waits as it would for Buildkite, webhooks and rules go by themselves, and what a consumer dates by its own clock (a report of the last week, the age of a webhook's signature) comes out right. A test that has to replay says `--clock-run=false`, moves the clock itself, and turns the limits off if it asks for more:

    curl -X PUT http://127.0.0.1:8081/__control/rate-limits -d '{"enabled":false}'

An organisation can have limits of its own, as Buildkite gives on request [B6]: `rate_limits` of [`PUT orgs/{slug}`](#setting-a-world-up).

## Surfaces

| Surface | Address | Documented | In the twin |
| --- | --- | --- | --- |
| REST v2 | `api.buildkite.com/v2` [B1] | Endpoint by endpoint, with examples; no description file | Slice 1; [described](#the-description), and every endpoint routed |
| GraphQL | `graphql.buildkite.com/v1`, POST [B7] | By introspection, and `schema.graphql` [B53], [copied](#the-shape-without-a-description) | Later: a slice of its own |
| Webhooks out | A notification service's URL [B18] | Events and headers; payloads in part | [Built](#webhooks) |
| Stacks API, metrics | `agent.buildkite.com/v3/stacks`, `/v3/metrics` [B12] [B13] | Fully | Later |
| Agent API | `agent.buildkite.com/v3`, `agent-edge.buildkite.com/v3` [B11] [B14] | Not public | Later, from source |
| Webhooks in, from GitHub | A URL for each pipeline, with its secret in it [B52] | In outline | The [link](#the-link-to-github) |
| Statuses and checks, to GitHub | GitHub's REST API [B49] [B50] | In outline | The link |

Out of scope: Test Engine, Package Registries, the web UI, the MCP server, portals, SSO.

**REST's conventions** [B1] [B5]: a bearer token, no basic authentication; `Link` headers with `next`, `prev`, `first`, `last`; `per_page` 30 by default and 100 at most; errors as `{"message"}`. The newer lists (a build's jobs [B3], step uploads, pipeline triggers) have a cursor instead: `{"items", "links"}`, with `after` and `before`. Limits of 200 requests a minute for an organisation and 50 for a user, with `RateLimit-*` and `RateLimit-User-*` headers, and a 429 whose body has `message`, `scope`, `limit`, `current` and `reset`. A third limit is on the organisation's builds list past its first 1,000 (`RateLimit-DeepBuildsList-*`) [B5]. A token has scopes (`read_builds`, `write_builds`, `read_build_logs`, `read_job_env`, `read_pipelines` and so on) and one organisation [B10].

**GraphQL's** [B7] [B8]: Relay nodes and connections; a token with GraphQL enabled, which has no narrower scope; 50,000 points a query, 20,000 an organisation and 5,000 a user in five minutes, with headers of its own.

**The two differ** in what they can do [B9], and in a job's state: REST shows a finished job as `passed` or `failed`, GraphQL as `finished` [B22]. Whether REST shows a `limited` job as `scheduled` is [K17](#open-questions). An `exit_status` is in REST's jobs [B2] [B3], though [B22] says it is GraphQL's alone.

## The model

```mermaid
flowchart LR
    T["an API call, a webhook from GitHub,<br/>a trigger step, a schedule"] --> B["build_created<br/>by who asked"]
    B --> S["steps: the pipeline's own,<br/>then each steps_uploaded"]
    S --> F["one function: the jobs,<br/>each one's state, the build's"]
    F --> Q["scheduled jobs"]
    Q --> X["an agent, outside:<br/>the story, a rule, or a real one"]
    X -->|"job_accepted, job_started,<br/>steps_uploaded, job_finished"| F
    U["a person: job_unblocked,<br/>job_retried, build_canceled"] --> F
    C["the clock: job_timed_out,<br/>job_expired"] --> F
```

### Causes

| Event | Actor | What it says |
| --- | --- | --- |
| `user_created`, `organization_created`, `member_added`, `api_token_issued`, `api_token_revoked`, `rate_limits_set` | [Built](#who-there-is) | Who there is, their tokens, and an organisation's limits. Teams and their permissions are later |
| `cluster_created`, `cluster_updated`, `queue_created`, `queue_dispatch_paused`, `queue_dispatch_resumed` | [Built](#clusters-queues-and-pipelines). An admin; a maintainer later | Where jobs run [B42] [B44] |
| `agent_token_issued` | An admin or a maintainer | What an agent connects with [B16] |
| `pipeline_created`, `pipeline_updated`, `pipeline_archived`, `pipeline_unarchived`, `pipeline_deleted` | [Built](#clusters-queues-and-pipelines). An admin | A pipeline: its repository, cluster, `configuration` as text, and settings [B4] |
| `build_created` | [Built](#builds-and-jobs). Who asked: a user, or the creator of a triggering build. Who it is for a webhook's author who is no user is the link's to settle | A build of a commit on a branch, with its message, `env`, `meta_data`, pull request and source [B2] |
| `agent_connected`, `agent_disconnected`, `agent_lost`, `agent_stopping`, `agent_paused`, `agent_resumed` | [Built](#agents). Who starts it, the agent, the harness; a user for the last three | An agent, its queue, tags and priority [B45] [B21] |
| `job_accepted`, `job_started`, `job_finished` (`exit_status`, `signal`, `signal_reason`) | [Built](#builds-and-jobs). The agent, or the harness | Its job's progress |
| `job_log_written` | [Built](#a-jobs-log). As above | More of its log |
| `steps_uploaded` (`definition`, `replace`) | [Built](#uploads-of-steps). The agent, for its job | A dynamic upload [B40] |
| `artifact_uploaded`, `artifact_deleted`, `meta_data_set`, `annotation_created`, `annotation_removed` | The first two are [built](#artifacts). The agent, or a user | What a job leaves behind [B46] [B47] |
| `job_unblocked`, `job_retried`, `job_canceled`, `job_reprioritized`, `build_canceled` | All but the fourth are [built](#unblocking-retries-and-time). A user with `write_builds` [B3] | As named |
| `timeouts_set` | [Built](#unblocking-retries-and-time). An admin, or the harness | An organisation's timeouts [B36] |
| `job_timed_out`, `job_expired`, `build_lifetime_reached`, `job_retried` with `"auto": true` | [Built](#unblocking-retries-and-time). The harness, made by the twin | [Time](#time), and rules |
| `build_created` from a trigger step | The parent's creator, made by the twin | [Follow-ups](#what-the-twin-does-by-itself) |

- **A pipeline's steps are text, read when it is made or changed and again when a build is.** The control plane parses and validates steps [B40]. A `build_created` carries no steps: they are the pipeline's `configuration` at that point of the log, which [a strict reader](#reading-steps) turns into steps or a refusal by name. Usually that is one step that runs `buildkite-agent pipeline upload` (believed), so most of a build's steps arrive in `steps_uploaded`.
- **An upload carries steps as data**, after the agent has interpolated environment variables [B40] [B41]. The agent sends JSON (K3), and the event holds the document, which is read again at each load. They go in after the step that uploaded them, and `replace` removes the steps not yet started [B40].
- **A rebuild** is a `build_created` naming the build it copies, and a retry of all failed jobs is one `job_retried` for each [B2].
- **Logs and artifacts are [blobs](packages.md#the-blob-store)**, named by digest in the event that reports them, as a package's layers are.

### Derived state

What is built of this, more exactly, is in [builds and jobs](#builds-and-jobs) and [agents, logs and artifacts](#agents-logs-and-artifacts).

**Jobs.** A step makes jobs: a command step one, or one for each of `parallelism` or a matrix's combinations; a wait, a block, an input and a trigger step one each, of types `waiter`, `manual` and `trigger` [B2] [B4]. A job's state, from [B22] unless said:

| State | When |
| --- | --- |
| `waiting` | A wait step before it hasn't passed, or a dependency isn't done |
| `waiting_failed` | What it waits for failed, and it can never run [B28], or it was `waiting` when the build failed |
| `blocked`, `unblocked` | A block step before it isn't unblocked; a block job that is |
| `blocked_failed`, `unblocked_failed` | It was `blocked` or `unblocked` when the build failed |
| `broken` | It has a `skip` [B2], its `if` was false, or its branches don't match: the cause is inside the build [B29] |
| `skipped` | Skipped from outside the build, such as by a newer one |
| `limiting`, `limited` | Its concurrency group is full [B30] |
| `scheduled` | It can run, and no agent has it |
| `assigned`, `accepted`, `running` | An agent has been given it, has taken it, has started it |
| `canceling`, `canceled`, `timing_out`, `timed_out`, `expired` | As named |
| `finished` | It has an exit status. REST says `passed` or `failed`; a wait that is over, which has none, is `passed` [B2] |
| `pending`, `reserved`, `platform_limiting`, `platform_limited` | Just made; held for a [stack](#later); held by the plan's limits. Not in the first slices |

**The rules that order them**

- **A wait** holds everything after it until everything before it has passed, steps uploaded by those included. `continue_on_failure` lets what follows run after a failure, not after a cancellation [B23].
- **A block** holds what follows until someone unblocks it, and doesn't run if a step before it failed. `blocked_state` (`passed` by default, `failed`, `running`) is the build's state meanwhile. An input step is a block without the ordering [B24].
- **`depends_on`** takes a step out of that ordering: it runs when what it names is done. A failed, cancelled or expired dependency makes it `waiting_failed`, unless `allow_dependency_failure` or a dependency's `allow_failure`, which don't cover a cancelled one; a skipped one counts as satisfied; a soft failure satisfies; a key that doesn't exist fails the build [B28] [B32]. Depending on a step that uploads others is depending on those too, and an empty `depends_on` waits for nothing [B28].
- **`if`** is evaluated at the upload, never later, over `build.*`, `pipeline.*`, `organization.*` and `build.env()`, in a small language of comparisons, `&&`, `||`, `!`, `includes` and regular expressions. It can't read meta-data or another step's result [B29].
- **A group** holds steps, isn't nested, and gives its `if`, `skip` and dependencies to each [B26].
- **A matrix**: up to 6 dimensions of 25 values and 12 adjustments, 50 jobs a step [B33].
- **A concurrency group** lets `limit` jobs run at once, in the order they were scheduled, or any order with `method: eager`. Gates are two steps of one group around others [B30]. Whether a group spans an organisation or a cluster is [K4](#open-questions).
- **A retry is a new job** ([built](#unblocking-retries-and-time)).
- **Which job an agent gets**: of those in its queue that match its tags, the highest `priority`, then the oldest `scheduled_at`, then upload order, then ID [B34]. Which agent: the highest agent priority, then the one that last finished a job successfully [B35].

**The build**, from [B22]:

| State | When |
| --- | --- |
| `scheduled`, `running` | No job has started; one has |
| `failing` | A job has failed and others are still going |
| `blocked` | It waits at a block step. REST keeps the last state and sets `blocked: true` [B19] |
| `passed`, `failed`, `canceled` | Over. A soft failure doesn't fail it [B32] |
| `canceling` | Asked to stop, with jobs still stopping |
| `skipped` | A newer build of the branch took its place [B39]. A message with `[skip ci]` is no such case: the build isn't made, and REST answers 422 with the code `ci_skip` [B2] |
| `not_run` | Every step was skipped by `skip` or `if` |

A finished build goes back to a state that isn't final when one of its jobs is retried [B22]. The build's number is one more than the pipeline's last, derived; Buildkite's may have gaps [B2]. `cancel_reason` says why a build was cancelled, from a documented list: `user_canceled_via_api`, `maximum_lifetime_reached` and others [B38].

**IDs** (twin): a UUID made from the event's sequence and the thing's place in it, in the shape public jobs have (K2): 48 bits of milliseconds first, which are the event's, and version nibble 4. The rest is a hash of the two numbers, so nothing is left to chance, and IDs of one second say nothing of their order. They depend on the log alone: the same for any clock, and whether an event is live or loaded. `graphql_id` is base64 of the kind, `---` and the UUID, as every example on the REST pages is: `Build---<uuid>`, `Job---<uuid>`, `User---<uuid>` [B2]. Buildkite gives no kind for a queue: its page's example has a cluster's [B44].

## What the twin does by itself

As [follow-ups](event-log.md#an-event-the-twin-makes) and [deadlines](event-log.md#a-deadline), which need no change in the engine.

**In the same tick**, derived and not recorded: the jobs of new steps, their states, the build's state, which webhooks are owed.

**As a follow-up**, an event of its own, because it is a new thing with its own life:

- A trigger step whose turn has come makes a `build_created` on the pipeline it names, by whoever last unblocked the parent build, or else its creator [B25]. A synchronous trigger's job then follows that build's state.
- A job that finished and matches an automatic retry rule gets a `job_retried` marked `auto`: [built](#by-a-rule).
- A new build cancels or skips the earlier ones of its branch, where the pipeline says so [B38] [B39].

### Deadlines

[Built](#time): a step's timeout, a scheduled job's expiry and the build's lifetime. Of a synchronous child the last is its parent's [B37], with trigger steps. A blocked build that its lifetime ends sends no webhook and no status [B37]. Later:

| Deadline                 | When                                  | What it makes |
| ------------------------ | ------------------------------------- | ------------- |
| A reservation by a stack | 900 s by default, 3,600 at most [B12] | Later         |
| A schedule               | Its cron line                         | Later         |

- **Buildkite's sweeps**, on the second in the twin, would be a [consistency setting](consistency.md).
- **An agent is lost** after three minutes without a heartbeat, within the next minute, and its job ends with exit status -1 [B15]. A told agent has no heartbeat, so the story says `agent_lost`; only a real agent can be lost by silence.
- **Not events**: a token that has expired, an artifact past its retention [B6] and a download link past its minute [B46] are read off the clock, as [`mergeable`'s delay](consistency.md) is.

## A first slice

**A backend that starts a build over REST, waits for it by polling or by webhook, reads its jobs, log and artifacts, and unblocks, retries or cancels it.** The jobs are run by the story or by a runner rule.

- **Served**: `GET /v2/user`, `/v2/access-token`, organisations, clusters and queues, pipelines with their writes, builds (the three lists, one, create, cancel, rebuild), jobs (retry, unblock, the log, the environment), artifacts, agents. Webhooks `ping`, `build.scheduled`, `build.running`, `build.failing`, `build.finished`, `job.scheduled`, `job.started`, `job.finished`, `job.activated`, with either header [B18].
- **Steps read**: `command`, `wait`, `block` and `input`, with [these attributes](#what-becomes-of-each-attribute). What only an agent reads is kept, from a list.
- **Checked with**: [a consumer to copy](#buildkites-own-clients) and Buildkite's own two clients, `bk` as far as its commands stay within REST (K6).

It is built, all of it, and nothing of it is captured: that is [the next step](../tasks/backlog/capture-buildkite.md), once there is an account.

The cards are [in the backlog](../tasks/backlog/buildkite-cards.md), after two for the engine.

## Reading steps

`steps.Read` (`internal/buildkite/steps`) takes a pipeline as text, YAML or JSON, and gives its steps, or every reason it can't. It is a pure function: no state, no clock, nothing looked up. It reads a pipeline's `configuration` when one is [made or changed](#what-a-pipeline-has) and when a build is, and an upload, which an agent sends as JSON (K3).

- **A document** is a map with `steps`, or a list of steps, as many of the pages' examples are [B41]. An empty list is no steps: an upload can make no job [B60].
- **A step** is told by the one of `command`, `plugins`, `plugin`, `wait`, `block`, `input`, `trigger` and `group` that it has. One with `plugins` and no command is a command step [B61]. `wait` can be a word alone [B22]; `block` and `input` too (believed).
- **Null is as if the attribute weren't there**, as the page says of `concurrency` [B27]; for the others, believed. But `depends_on: ~` and `[]` say that a step depends on nothing [B28].
- **Defaults are the pages'**: two retries [B31], `Continue` on a button [B24], a field that is required [B24]. Where a page gives none (`permit_on_passed`) or its absence means something (`blocked_state`, `depends_on`, `allow_failure`), the reader says that it wasn't said.
- **The top level's `agents` and `priority`** are given beside the steps, not put into them. The priority is that of every step with none of its own [B34]; whether a step's `agents` replace the pipeline's or join them isn't documented (K27), and [a build](#what-a-build-is-made-of) is refused where it matters.
- **A number, or `true`, where a text belongs** is the text it is written as, and `"15"` or `"true"` in quotes is the number or the flag: a variable that an agent puts in is always a text (believed).
- **`$` is left alone.** Variables are the upload's to replace, not the control plane's [B41].
- **What isn't checked here**: that a dependency exists, which fails the build and not the upload [B28]; that a key is free in the rest of the build; and the quotas of 500 jobs an upload, 500 uploads and 4,000 jobs a build [B6]. An attribute that waits isn't looked into either, so a mistake inside it is refused as the attribute.

### What becomes of each attribute

Every attribute in the pages' tables of these steps, its aliases in brackets. **Read**: it is in the result, by its first name. **Kept**: only an agent reads it, so it is in the result as it was written, as JSON with its keys in order, and nothing acts on it. **Refused**: it waits for a later slice, or isn't the control plane's to read. Any other key is refused as unknown, but for one kind: a key of the top level that holds a YAML anchor, as `common` and `retry_policy` do in the pages [B61] [B31]. The result names those. A test holds this table against the code.

| Where | Read | Kept | Refused |
| --- | --- | --- | --- |
| The top level | `steps`, `agents`, `priority` | `env`, `image`, `secrets`, `checkout`, `cache` | `notify` |
| A command step | `key` (`identifier`, `id`), `depends_on`, `allow_dependency_failure`, `command` (`commands`), `label` (`name`), `agents` (`agent_query_rules`), `artifact_paths` (`artifacts`), `timeout_in_minutes` (`timeout`), `soft_fail`, `retry`, `priority`, `skip` | `plugins`, `plugin`, `env`, `image`, `secrets`, `checkout`, `cache` | `if`, `branches`, `matrix`, `parallelism`, `concurrency`, `concurrency_group`, `concurrency_method`, `cancel_on_build_failing`, `notify`, `signature`, `if_changed` |
| A wait step | `key` (`identifier`, `id`), `depends_on`, `allow_dependency_failure`, `wait`, `continue_on_failure` |  | `if`, `branches` |
| A block step | `key` (`identifier`, `id`), `depends_on`, `allow_dependency_failure`, `prompt`, `submit`, `fields`, `blocked_state`, `block` |  | `if`, `branches`, `allowed_teams` |
| An input step | `key` (`identifier`, `id`), `depends_on`, `allow_dependency_failure`, `prompt`, `submit`, `fields`, `blocked_state`, `input` |  | `if`, `branches`, `allowed_teams` |
| `depends_on` | `step`, `allow_failure` |  |  |
| `soft_fail` | `exit_status` |  |  |
| `retry` | `automatic`, `manual` |  |  |
| `retry.automatic` | `exit_status`, `signal`, `signal_reason`, `limit` |  |  |
| `retry.manual` | `allowed`, `permit_on_passed`, `reason` |  |  |
| A `text` field | `text`, `key`, `hint`, `required`, `default`, `format` |  |  |
| A `select` field | `select`, `key`, `hint`, `required`, `default`, `multiple`, `options` |  |  |
| An option | `label`, `value` |  |  |

From [B22] to [B24], [B27], [B28], [B31], [B32], [B34], [B61] to [B64] and the input step's page [B65].

### Why a pipeline isn't read

Each reason has a name, a place such as `steps[2].retry.automatic[0].limit`, the line of YAML, and words. Whose it is decides the answer:

- **Buildkite's**: a page says that it refuses this, or that it can't be. The twin answers as Buildkite would: a 422, or an upload that is `rejected` with the type `validation_error` [B60].
- **The twin's**: it isn't built, or no page says what Buildkite does. The answer is "not implemented", and never looks like Buildkite's.

All the reasons are given at once, Buildkite's first: a pipeline that Buildkite would refuse is refused as it does, whatever else the twin can't read in it. Buildkite's words are known for three, and the others' are the twin's own (K13).

| Reason | Whose | When |
| --- | --- | --- |
| `blank` | Buildkite | There is nothing, or only comments. For a pipeline that is made or updated the page quotes the error: ``Step configuration is missing, expected `steps: { yaml: "..." }` `` [B4]; for an upload, believed |
| `malformed` | Buildkite | It isn't YAML, an alias has no anchor, or it is inside its own [B40] |
| `excessive-aliasing` | Buildkite | "document contains excessive aliasing" [B41], which is the agent's refusal; the control plane's, for a `configuration`, is believed. The limit isn't given: the twin's is 100,000 values made by aliases |
| `step-key-taken` | Buildkite | "The key "…" has already been used by another step in this build" [B41], here of two steps in one document |
| `step-key-uuid` | Buildkite | A key with the pattern of a UUID [B27] |
| `field-key-invalid` | Buildkite | A field's key with other than letters, digits, slashes, dashes and underscores [B24] |
| `nested-group` | Buildkite | A group in a group [B26] |
| `plugin-and-plugins` | Buildkite | A step with both, or a `plugin` that is several [B61] |
| `agent-applied` | Buildkite | `if_changed`: "not accepted in pipelines set using the Buildkite interface" [B27]. In an upload, where an agent has applied it and taken it out, believed |
| `step-waits` | twin | A `trigger` or a `group` |
| `attribute-waits` | twin | An attribute of the table that waits for a slice |
| `attribute-unknown` | twin | A key that isn't in the table. Whether Buildkite refuses or ignores one isn't documented (K27) |
| `attribute-twice` | twin | An attribute beside its alias |
| `attribute-missing` | twin | One that the pages call required isn't there: a field's `key`, a choice's `options` |
| `step-type-unclear` | twin | A step of no type or of two, or a word that isn't a step |
| `steps-missing` | twin | A map with no `steps` |
| `value-shape` | twin | A list where the pages have a text, and so on |
| `value-not-documented` | twin | A value outside what the pages list: a `limit` over 10, a `skip` over 70 characters, a `blocked_state` of `blocked` |
| `value-ambiguous` | twin | [Below](#yamls-traps) |
| `key-twice` | twin | A key twice in one map, `<<` among them. YAML forbids it, and its readers differ |
| `key-not-text` | twin | A map's key that is null, true or a list |
| `merge-not-map` | twin | `<<` with something other than maps |
| `tagged` | twin | A YAML tag but `!!str`. An `if` that begins with `!` is one unless it is quoted [B29] |
| `several-documents` | twin | Two YAML documents. An agent takes a stream of them [B41]; a `configuration` isn't documented to |
| `step-key-not-documented` | twin | A step's key with other than letters, digits, dashes and underscores. One page calls `unit.v2` invalid [B40], and another has an example with braces (K28) |

### YAML's traps

A `configuration` is read by Buildkite's control plane and a repository's file by its agent, and no page says by which rules (K26). So a plain value that YAML 1.1 and 1.2 read differently, or that would lose how it is written, is refused with the advice to quote it, in `env` and `plugins` too, as those are shown to a consumer:

| Written                       | Could be                                                 |
| ----------------------------- | -------------------------------------------------------- |
| `yes`, `no`, `on`, `off`      | True or false, or the text                               |
| `1.10`, `1.0`, `1e3`          | 1.1, 1 and 1000: the version loses its zero. In JSON too |
| `0755`, `0x1F`, `1_000`, `+1` | A number in one base, in another, or a text              |
| `22:22`                       | 1342, in base 60                                         |
| `2026-01-02`                  | A date, or the text                                      |

`1.9.4`, `8080:80`, `y` and `1.5` are read, as one thing: `y` is true in YAML 1.1 itself, but not to its readers that we know of (believed). Anchors, aliases and `<<` are read as YAML has them: a map's own keys win wherever they stand, and of several merged maps the first.

The package is `go-faster/yaml`, which is in `go.mod` for the [description](#the-description). It is used for its nodes alone, before it makes values of them, so that the text as written, repeated keys and tags can be seen. Its words for too many aliases are the agent's, which suggests they have a parent in common (believed).

## Refusals

By name, before anything is recorded.

| Case | Until |
| --- | --- |
| Every documented REST endpoint outside the slice | Its card: the route table answers "not implemented" |
| GraphQL, whole | [Its slice](#later) |
| Steps `trigger` and `group`, the attributes that [wait](#what-becomes-of-each-attribute), and any key the reader doesn't know | Slice 2 |
| What YAML's readers [disagree on](#yamls-traps) | A capture (K26) |
| `assigned` and `reserved` as states; a job accepted by an agent that doesn't match it, or out of [order](#derived-state) | The Agent and Stacks APIs |
| A build created on a pipeline whose configuration can't be read whole | [Whose refusal it is](#why-a-pipeline-isnt-read): a 422 for Buildkite's, a 501 for the twin's |
| Teams, a user who isn't an administrator, a cluster's maintainers, a public pipeline, a token's allowed addresses | Slice 2: who may do what |
| Visual steps, a pipeline template, a repository that isn't on github.com, clone mirrors | Not planned |
| A queue's `use_github_app_token` set to true | The link to GitHub |
| A build that would cancel or skip an earlier one of its branch, by the pipeline's settings. Any other build of such a pipeline is made | Slice 2 |
| A pipeline whose builds have a condition (`filter_enabled`), a build of a pull request (K20), an `author` who is no member | Slice 2, and a capture |
| A public-key credential, OAuth, workload identities [B1] [B10] | Not planned |
| Hosted queues (`hostedAgents`) [B44] [B48] | Later |
| Streaming dispatch on `agent-edge` [B14] | With the Agent API: poll only |
| A webhook's redelivery, and any retry of a failed one | A capture: the documentation doesn't say [B18] (K7). There is nothing to ask for either with |
| A notification service that isn't a webhook, one for some teams, `notify` in a pipeline | Not planned; teams with slice 2 |

## The shape, without a description

- **REST**: a description of our own, [below](#the-description).
- **GraphQL**: `specs/buildkite/schema.graphql`, copied from the documentation repository [B53] at the commit in `specs/buildkite/pins.env`. The repository is under the MIT licence, so the copy keeps its `LICENSE` beside it. Nothing is generated from it yet. An introspection query against the API gives the same and needs a token [B7].
- **Webhooks**: the pages give the events, the headers and the outer keys, and say the `build` and `job` inside are as REST's, without jobs in a build [B19] [B20]. So [the bodies](#the-request) are REST's objects until a capture.
- **The agent's API and the steps' own schema**: the agent's source [B54], pinned to a release. Not a published contract [B11].
- **Cross-checks only**: `go-buildkite`, `bk` and the Terraform provider, which are clients and say what is asked, and not what is answered. The first two are [run](#buildkites-own-clients).

### The description

`specs/buildkite/rest.yaml` is OpenAPI 3.0, ours, and edited by hand. The pages it is written from are copied beside it (`specs/buildkite/pages/`, at the same commit as the schema), so tests hold one against the other with no network.

- **An operation for every endpoint of the REST pages**, in Buildkite's three products, whether or not a slice serves it: its scopes (`x-scopes`), its statuses, and where it is documented (`x-page`). The operation IDs are ours, as Buildkite has none (twin).
- **Schemas for what slice 1 serves**: users, the token, organisations, clusters, queues, pipelines, builds, jobs, artifacts and agents, with the bodies they take and the error bodies the pages quote (`x-messages`). Any other operation's answers have no schema until its card writes one.
- **Every property names its page** (`x-page`), and what the pages don't settle is marked `x-believed`: a type no example shows, or a null that must be there and no page says.
- **A schema is closed.** A property that isn't listed isn't documented, and the check of a body refuses it.
- **Null only where a page has it**, in an example or in words, or where marked believed. A field seen in an example alone isn't made nullable to be safe: that would let the twin send a null nobody has seen (twin).
- **`required` is what every example of an object has** (twin). Two examples of one object often differ, so most fields are optional; a card that builds an object serves all it knows, not only these.
- **What is true of every operation is said once.** `x-every-response` lists the rate-limit headers the pages put on every answer; only a 429, and the organisation's builds list for its deep pages, refer to theirs. Every operation under an organisation has the 404 the overview quotes, `{"message":"No organization found"}`.
- **A request's default is described where it makes something**, not on an update, where a field left out changes nothing.
- **Dates and IDs are plain strings.** A pipeline's `created_at` is `2013-09-03 13:24:38 UTC` in some examples and `2015-05-09T21:05:59.874Z` in others (K18), and the example IDs aren't all UUIDs.

**The route table**, `internal/buildkite/rest/routes_gen.go`, is made from it by `mise run gen`, with each operation's scopes and whether it is [served](#serving-an-operation). A trailing slash is ignored, since the pages' own examples have one, and a `HEAD` is its path's `GET` where no page has a `HEAD` (believed). Three things in the table aren't an endpoint of the pages:

| Route | Why |
| --- | --- |
| `log.txt`, `log.html`, `env.txt` | The pages give the extensions, not the addresses [B3] |
| `DELETE clusters/{}/maintainers/{}` | Believed. The page's example deletes the cluster itself, taken as a slip |
| `POST test-scheduler/pools/plan` | Named in passing, and nothing more |

Out of the table: the Agent API, `analytics-api.buildkite.com` and GraphQL, which have other hosts and pages. The Test Scheduler has a host of its own too, but its page says `api.buildkite.com` still serves it, so it is in.

**When the pages change**: `specs/buildkite/refresh.sh update`, then the tests of `internal/buildkite/rest/...` name what the description lacks: an endpoint with no operation, an example that doesn't fit, a scope, a status or a quoted error that differs. Then read the diff of `pages/`, for what they can't see.

**What the tests see.** `compare` holds the description against the pages both ways, and `mistakes_test.go` breaks it one way at a time to show that each kind is seen:

- of every operation: its route, scopes, success statuses, whether it needs a token, and the 404 for an organisation that isn't there;
- of a slice 1 operation: every status, quoted error body, query parameter, request field, required field, default and maximum in the page's tables, each list of values, the answer's schema against the examples, the formats and the headers;
- of a schema: the fields its table has, their types and nulls against the examples, their `x-page` and `x-believed`, and which are required.

**What they don't**: free text (summaries, descriptions, sentences in `x-believed`), our operation IDs and the server's address; the parameters, bodies and refusals of an operation outside slice 1, which aren't written down yet; the defaults of a provider's settings, which differ by provider; a rule only prose has. And a type no example shows is compared with a list in the test, so that is our reading twice.

## Evidence

Nothing is evidence until it is recorded from Buildkite. What recording would take, by role, with accounts from a configuration file as [capture plans](capture-plans.md#configuration) are:

| Role | Who or what | For |
| --- | --- | --- |
| `owner` | A Buildkite user who administers a new organisation, on the Free plan | Everything in slice 1 |
| `owner-token` | An API token of the owner's with every REST scope | The REST shapes |
| `narrow-token` | A second token with `read_user` alone | The 403s and what a missing scope says |
| `graphql-token` | A token with GraphQL enabled | GraphQL; introspection, if the published schema can't be used |
| `agent-token` | The cluster's agent token, and a `buildkite-agent` on any machine | Jobs that really start and finish: states, logs, artifacts, uploads |
| `member` | A second user who isn't an administrator | Who may do what. Needs a second email address |
| `hook` | A webhook service pointed at an address that answers | Webhook payloads. Buildkite shows only the last 20 requests in its settings page, and documents no API for them [B18], so this needs a receiver on the internet, or copying by hand |
| `github-link` | A GitHub repository with Buildkite's GitHub App installed, or a webhook pasted in | The [link](#the-link-to-github). The App needs an owner of the GitHub organisation, which the lab's doesn't have [for now](test-org.md#things-we-learned) |

- **The plan.** Free has one cluster, 50 queues, 15 webhook services, a 4-hour job timeout and hosted Linux agents [B6]. Whether it allows a second user and every scope wasn't read (K9). A trial has more and ends.
- **The budget** is small beside the limits: 50 requests a minute for a user [B5]. Plans would be written by role with a stated budget, as GitHub's are, and rehearsed on the twin.
- **Without an account**: the documentation, the schema file and the agent's source. And what Buildkite [left on public GitHub repositories](public-ci.md#buildkite-on-github), which settles most of K10.

## The link to GitHub

```mermaid
sequenceDiagram
    participant G as GitHub twin
    participant B as Buildkite twin
    Note over G,B: one process, one clock, two logs
    G->>B: POST the pipeline's webhook URL: push, pull_request, merge_group
    B->>B: build_created, from the payload
    B->>G: POST /repos/{o}/{r}/statuses/{sha}: pending
    Note over B: jobs run: a story, a rule, an agent
    B->>G: POST the status again: success or failure
    G->>G: required checks, the merge queue, auto-merge
```

- **In.** A pipeline's webhook is subscribed to pushes, pull requests, deployments and merge groups [B49]. Its URL holds a secret, which is all Buildkite checks [B52]. A push builds a branch; a pull request from the same repository is built from its `push`, a fork's from `synchronize` [B49]. A `merge_group` builds the group's branch, and the push to `gh-readonly-queue/*` is then ignored [B51].
- **Out.** A commit status with context `buildkite/<pipeline-slug>`, in `pending`, `success` or `failure`; one for each step if the pipeline asks [B49] [B50]. A blocked build reads `success`, or `pending` by a setting [B50]. With the GitHub App, `notify: github_check` makes a check run instead, `action_required` while blocked [B24] [B50]. The description, the target URL and the author of a status aren't documented, but were [seen](public-ci.md#buildkite-on-github) (K10).
- **Statuses first, checks second** (twin): the default is a status, and GitHub's twin gates merges on either.

### What the GitHub twin must have first

| Need | State |
| --- | --- |
| A repository's own webhook, sending `push`, `pull_request` and `merge_group` | Built ([webhooks](webhooks.md#a-repositorys-own-webhooks)) |
| A subscription to `deployment`, which Buildkite's setup asks for | Refused: only [events the twin sends](webhooks.md#who-gets-a-delivery) can be subscribed to. The link's seed leaves it out |
| An App's bot posting a commit status and a check run | Built (`repos/create-commit-status`, `checks/create`) |
| An App registered with Buildkite's permissions, installed, and a token for it | Built, as events. The Deployments permission is to be checked |
| Required checks, the merge queue and auto-merge acting on what was posted | Built |
| A webhook sent to another loopback port | Built ([outbound access](webhooks.md#outbound-access)) |
| Clones, for a real agent's checkout | Built ([git](git.md)) |
| Two logs released in time order on one clock, and one call that settles both outboxes | Not built: an engine card of the link's slice |

Nothing of [Actions](actions.md) is needed: Buildkite reaches GitHub as any CI does.

## Later

In this order, each a slice with a design section of its own first:

1. **Flow control**: `if` and its language, `trigger`, `group`, matrix, parallelism, concurrency groups and gates, intermediate builds, schedules.
2. **Who may do what**: teams, pipeline permissions, `allowed_teams`, cluster maintainers.
3. **GraphQL**, over the same projection, with the agreement suite.
4. **The link to GitHub**.
5. **The Stacks API and metrics** [B12] [B13]: a custom scheduler reserves jobs and finishes them.
6. **The Agent API**, for one pinned agent, polling. Then a real agent in a workflow test, as `git` and `docker` are found on the machine.
7. Annotations and meta-data over REST, cluster rules, OIDC, hosted queues' own fields, faults in Buildkite's shapes.

## Open questions

**O** is what was [seen on GitHub](public-ci.md#buildkite-on-github), and **P** a page read again. Until a question is settled, the last column holds.

|  | Question | Answer so far | What settles it, and until then |
| --- | --- | --- | --- |
| K1 | Which fields do REST's objects have that no page shows? | Open: it needs a token. `go-buildkite` 5.43.0 reads some: `logs_url` of a job; `author` and `test_engine` of a build; a pipeline's two command timeouts; `paused`, `paused_at`, `paused_by`, `paused_note` and `paused_timeout_in_minutes` of an agent | Capture, `owner-token`. Only what a page shows |
| K2 | The shape of a UUID and of a `graphql_id` | **O: a job's UUID** begins with a time in milliseconds, in 48 bits, but has version 4, not 7. **P: a `graphql_id`** is in [IDs](#derived-state) | Capture, for the other kinds' UUIDs (the pages' examples have both versions) and a queue's kind. Every UUID as a job's; `ClusterQueue` for a queue, believed |
| K3 | Does an upload send YAML or JSON, and what does the control plane refuse? | **O, the agent's source: JSON**, `uuid`, `pipeline` and `replace`, then a poll for a `state` and `message`. The refusals are open | A capture through a proxy. Parsed steps in the event |
| K4 | Is a concurrency group one for the organisation [B30] or for a cluster? | P: "available to all Pipelines in that organization", but a group has a `cluster_id`, null for an "unclustered group" [B3], which suggests one for each cluster | Capture. Refused with slice 2 |
| K5 | Before 2027-01-11, does a build live forever? | P: not said; the page speaks only of enforcement from that date | The page, again, after it. 30 days always |
| K6 | Which of `bk`'s commands use GraphQL? | **Settled, of 3.78.0**, by its source and by [running it](#buildkites-own-clients): `build list --creator` with an address, `job list --queue` with no build, `user invite`, `api graphql`, and `pipeline create --create-webhook`, the last two by its source alone | Settled |
| K7 | A webhook that fails: retried? How long is there to answer? In what order do two arrive? When is a service "broken" [B80]? And is the signature over the body, or over the timestamp, a dot and the body? The page says both [B18] | P: still both, but the dotted form has the page's code and "the timestamp is included in the HMAC". The rest isn't mentioned: only that the last 20 requests and responses are kept | Capture, `hook`. No retry; 10 seconds; the log's order; never; the dotted form |
| K8 | May `schema.graphql` be copied into this repository? | **Yes, with its notice**: `buildkite/docs` is under the MIT licence (`LICENSE.md` [B53], at the pinned commit) | Settled: copied, with `specs/buildkite/LICENSE` |
| K9 | What the Free plan lacks that slice 1 serves | P: it has one cluster, 4 hours a job, 30 days of builds, Linux AMD64 hosted agents only [B6]. Second users and scopes aren't mentioned | The account. Nothing |
| K10 | A status's description, target URL and author; when `pending` is first posted; what a skipped build posts | **O**: `pending` when the build is scheduled and again when it starts, then `success` or `failure`; the words, links and author are [there](public-ci.md#buildkite-on-github). A blocked build: `success`, "passed and blocked". **P: a skipped build is a failed status**, and a `neutral` check. **Open**: a cancelled build, the words for a skipped one, `error`, and a check run's whole shape, as none was seen | [Two requests](public-ci.md#what-is-left) for a cancelled one; capture, `github-link`. Refused by name where nothing says |
| K11 | The state names in a webhook's `job`: REST's or the internal ones? | P: the `job` is "the Job" of REST's page, whose states are REST's. The example leaves the state out | Capture, `hook`. REST's |
| K12 | Does a step that is `waiting_failed` or `broken` have a job, with which ID? | **P: it does**: "each of the steps in the pipeline ends up as a job", and REST has both states, with a `broken_reason` | Capture, for the ID. One like any job's |
| K13 | The words of each 422, 403 and 404 beyond those the pages quote | Open | Capture. The quoted ones; else the code with words labelled believed |
| K14 | The lists of a build's states differ between pages, and within one: `creating` and `failing` in [B22] and in the builds lists' filter, `waiting` and `waiting_failed` in the build's own table [B2] | P: they still do | Capture. The description allows them all; the twin makes [B22]'s |
| K15 | What a queue with dispatch paused does to a job already assigned [B44] | **P: nothing**: jobs already dispatched "will continue to run", and new ones wait | Settled |
| K16 | The address of a pipeline's webhook, and what a wrong secret answers | Open: the examples have `https://webhook.buildkite.com/deliver/xxx` [B4] | Capture, `github-link`. `/deliver/` and a secret, on the twin's own host |
| K17 | Does REST show a `limited` job as `scheduled`, "for legacy compatibility" [B22]? Its jobs page filters by `limited`, and shows a job in it [B3] | Open | Capture. Refused with slice 2 |
| K18 | Which form is a pipeline's `created_at`: `2013-09-03 13:24:38 UTC` or ISO 8601 with milliseconds? The examples have both [B4] [B2] | Open | Capture. ISO 8601, as every other date |
| K19 | What does a cursor list's `links` have on its last page: no `next`, or a null one? | Open | Capture. No `next`, as the `Link` header leaves out what there isn't [B1] |
| K20 | What is in a build's `pull_request` and a job's `matrix`? Every example has them empty or null [B2] | Open | Capture; K10's probe can't show it. Objects of any shape, marked believed: `{}` for a build of no pull request, and one of a pull request is refused |
| K21 | Pausing a queue: is the note sent as `note` (the table) or `dispatch_paused_note` (the example)? [B44] | Open | Capture. Either is taken, and both at once refused by name |
| K22 | Is a pipeline whose name is taken refused ("results in an error") or given the slug with `-1` (the slug rules)? The page has both [B4] | **P: both, of two cases**: the error is of an equal name, and the page's example of `-1` is of another name with the same slug | Capture, for the words, and whether a rename is refused. [Both](#a-pipelines-slug) |
| K23 | When does a rate limit's minute begin: with the clock's, or with an organisation's or a user's first request? | P: "the current time window", of 60 seconds. In both examples that show the two limits, one shared by many users and one a user's own, they have the same seconds left, and `reset_at` is on the minute [B5] | Capture, `owner-token`. The clock's minute |
| K24 | What `page` and `per_page` do with a value that isn't a number from 1, or is over 100; the order of a `Link` header's parts, and the parts past the last page | P: only the default, the maximum and "zero or more of `next`, `prev`, `first` and `last`" [B1] | Capture. The default; 100; that order, each where it leads somewhere |
| K25 | Which organisation's limit does `GET /v2/user` count against? One page says every answer has both sets of headers [B5], and another that the limit is on "Organization endpoints" [B6] | Open | Capture. The token's organisation |
| K26 | By which YAML rules does the control plane read a `configuration`: is `yes` true, is `1.10` a text, does the last of two equal keys win? And the agent, before it sends JSON? | Open | Capture, `owner-token`, for the first: a job's environment shows `env`. The agent's source for the second. Refused by name |
| K27 | Is an attribute nobody knows refused or ignored? The pages have such keys at the top level, to hold anchors. Do a step's `agents` replace the pipeline's, or join them? | P: a default applies "unless they are overridden by the step itself" [B22] | Capture. Refused, but for a key that holds an anchor. A build is refused where the two differ |
| K28 | What may be in a step's key, beside letters, digits, dashes and underscores? And is a `block`'s `label`, which no table has, an attribute? | P: only that a UUID's pattern may not [B27], and that `unit.v2` is invalid [B40] | Capture. Refused by name |
| K29 | What does Buildkite refuse of a `configuration` when a pipeline is saved, but a blank one? An unknown step, a key twice? And a `$` or an anchor: is it given back as it came? | P: only that it has to parse as YAML [B4]. The page's example comes back with `"steps"` in quotes that it wasn't sent with, taken as a slip | Capture, `owner-token`. What `steps.Read` calls Buildkite's; to the byte |
| K30 | The orders of REST's lists of clusters, queues and pipelines; are archived pipelines in the last? | P: GraphQL's defaults, `NAME`, `KEY` and `RECENTLY_CREATED`, and "all pipelines are returned regardless of archived state" [B53] | Capture. GraphQL's |
| K31 | What do the older endpoints do with a field nobody knows, with a null, with a `"true"` for a flag? | P: only of newer ones, [which refuse them](#a-requests-body) | Capture. A 501 for the first two, a 422 for the last |
| K32 | Does the first queue of a cluster made over the API become its default one? And is a cluster's `queues_url` the API's, as its table has it, or the web's, as its examples do? | P: "To create a new/default queue … you need to manually create a new queue" [B67] | Capture. Only `cluster_updated` sets it; the API's |
| K33 | What do an update of an archived pipeline, and archiving one twice, answer? | P: "read-only", and a 422, `Pipeline could not be archived.`, with no case for it [B4] | Capture. A 422 with words of the twin's, and that 422 |
| K34 | What are a pipeline's `waiting_jobs_count` and `scheduled_jobs_count`, if they differ? | P: "jobs waiting for agents" and "currently scheduled jobs" [B4]; GraphQL has "waiting (scheduled) jobs" of its metrics [B53] | Capture. Both the scheduled ones |
| K35 | What is the `broken_reason` of a step with `skip: true`? | P: a reason code, or the text of the skip [B2] | Capture. Null |
| K36 | Does `state=passed` find a build that is blocked and shown as `passed`? And what do the lists answer to a state or a time that can't be? | P: `blocked` is one of the states to ask for, and `finished` has it beside `passed` [B2] | Capture. No; a 501 |
| K37 | What becomes of a number, a flag, a null or an object in a new build's `env` and `meta_data`? | P: the example sends `true` as meta-data, and its answer shows none [B2] | Capture. The first two as texts, the others refused |
| K38 | What is a build with a failure beside an open block? Which `blocked_state` counts of several? When does a dependency that isn't there fail the build? | P: the diagram goes from `failing` to `failed`, `running` or `canceling` alone [B22]; but "Input steps block your build from completing" [B65] | Capture, `agent-token`. `failed`; the first; once nothing could still upload it |
| K39 | What does the API do with a query parameter that nobody knows, and with a query that can't be read? | P: no page says. `go-buildkite` sends an unknown one with each unblocking that has fields, so there one is probably ignored | Capture. A 501, by name |
| K40 | The orders of REST's lists of agents and artifacts | P: no page says, and GraphQL gives neither a default | Capture. Agents by the newest, artifacts by the oldest |
| K41 | Do the `agents` of a pipeline's configuration apply to steps that are uploaded? And does an upload's top-level `env` go over a step's own? | P: defaults are "applied to every command step in a pipeline", of a document's own [B22]; such an `env` is "equivalent to setting the `env` attribute on every step" that hasn't started, and which of the two counts isn't said [B74] | Capture, `agent-token`. No; the step's own counts |
| K42 | Is a log as text sent as it is stored, or made valid UTF-8? | P: "the job's raw log content", but a range has "the raw stored bytes without UTF-8 normalization" [B3] | Capture. As it is stored |
| K43 | What does the log of a job that hasn't started answer: an empty one or a 404? And one that was deleted? | P: only that a log can be empty, by the 416 [B3] | Capture, `agent-token`. An empty one; not served |
| K44 | Which variables does `env` have beyond the page's example, and does it have an agent's before a job is taken? | P: it is the job's environment before an agent adds to it [B74], but the example has the agent's name and tags [B3] | Capture, `agent-token`. Those B74 has as Buildkite's; only once taken |
| K45 | Does the API give an artifact that was deleted? And what does the download of one that is `new` answer? | P: both that it doesn't, and a filter and a 410 for it [B46]. GraphQL's link lasts 10 minutes and not one [B53] | Capture. Only by the filter and the 410; a 501 |
| K46 | How does `buildkite/terminal-to-html` write colours, timestamps, redraws and program status? | Not looked at: it is open source, and no page of Buildkite's describes its output | Its source, or its package as a dependency. A 501 |
| K47 | What does the API refuse of a block's fields, and of a job whose step says `allowed: false`? And what do `retries_count`, `retry_type` and `retried_by` say of a job that was retried? | P: the block's page has what its form does [B24], and the button's reason [B31]; the examples have a retry with a count of 1, a null `retry_type` and a `retry_source`, and no job that was retried. "The number of times the job has been retried", "The type of retry that was performed on this job" [B53] | Capture, `agent-token`. As the form does; a 400; [the table](#by-hand) |
| K48 | Does `allow_dependency_failure` let a step by a cancelled or an expired job? And `allow_failure`? | P: "if you cancel a job, any subsequent steps with `allow_dependency_failure: true` do not execute", and, further on, "canceled steps that block dependent steps, unless `allow_dependency_failure` is used" [B28] | Capture, `agent-token`. No |
| K49 | What does an upload with `replace` do to a retry that is pending? | P: "removes all pending steps from the build" [B40], and nothing of a step with earlier jobs | Capture, `agent-token`. The step goes, and they stay as history |
| K50 | A job nobody takes for 30 days, in a build that lives for 30: is the build `failed`, or `canceled` with `maximum_lifetime_reached`? | P: both sweeps come late, one of them at five past the hour [B36] [B37] | The page, again, after 2027-01-11. `failed` |
| K51 | Of a rebuild: the steps of the build or of the pipeline by now, and does it ask the pipeline's filters? | P: "retains the original build's configuration", of a triggered build that becomes a root one [B37] | Capture, `owner-token`. The build's; no |
| K52 | The `cancel_reason` of a build that a forced stop of an agent cancels, and the exit status of a job that somebody cancelled | P: a list of reasons with none for it, and null for "no reason was recorded" [B38]. Of a job that "was terminated by a signal", 128 and the signal's number; but -1 in the log of one that timed out [B15] [B36] | Capture, `agent-token`. Null; what the agent says, and -1 from [a rule](#rules-that-run-jobs) |
| K53 | Which rule retries a job that timed out with -1? | P: the page has both "A `"*"` matches any value between 1 and 255 (excluding `0`)", the default, and "A retry rule with the `cancel` signal reason matches jobs that were stopped through cancellation but still finished in a retryable state. In practice, these are jobs that timed out" [B31]; and a timeout's log says "Exit status -1" [B36] | Capture, `agent-token`. One that names -1, or `cancel` and no status |
| K60 | A block is opened and the build is still blocked, by the next one or by another that was reached before: is `build.finished` sent again? | P: only that a blocked build is told of by `build.finished` with `blocked: true` [B19] | Capture, `hook`. Yes, after `job.activated`: the build went on, and what REST shows of it may be another `blocked_state` |
| K61 | A build that goes on: is `build.running` sent as a retry takes it from `failing` back to `running`, and `build.scheduled` as a block is opened before any job ran? | P: "from blocked (`finished`) to unblocked (`running`)" [B18] | Capture, `hook`. Withheld, both; from a state that is over, `build.running` is sent |
| K62 | Is a wait that is over a `job.finished`? "A job has finished", where the other two are of "a command step job" | P: that, and a trigger step's is one [B20] | Capture, `hook`. Withheld |
| K63 | Is a job that never ran a `job.finished`: skipped by its step, cancelled before it began, or left `waiting_failed`? And what is sent of a block that is cancelled? | P: EventBridge's Job Finished has a `broken_reason` that says "why the job did not run" [B82] | Capture, `hook`. The first two are; nothing for the others |
| K64 | What do `build_states` do to a webhook, which has `events` too? What do its token and its events come to if none are given? | P: "whether that state triggers a notification" [B80], and the steps for adding a webhook have no such setting [B18]. The page's example, given one state, answers `false` for the others | Capture, `owner-token`. Kept, and nothing; a 501 |
| K65 | Is `ping` sent to a webhook that didn't ask for it, and as one is enabled? | P: it is in the list of events to subscribe to, for "settings have changed" [B18] | Capture, `hook`. Only if it is asked for; withheld |
| K66 | Which agents is a webhook of some pipelines told of, or of some clusters? | P: only of the pipelines excluded [B18] | Capture, `hook`. Withheld; those in the clusters |
| K67 | Does a webhook's `build` have its `pipeline`, as REST's has, beside the one next to it? What else differs from REST's, such as the times? | P: the build is REST's, and "does not contain job data" [B19]; the examples leave out all that is inside | Capture, `hook`. It hasn't; nothing else |
| K68 | A job that could be run and has to wait again, as an upload puts a wait before it or what it waits for is retried: is `job.scheduled` sent again once it can? And what is sent of one that an upload with `replace` takes away after it was announced? | P: "in a scheduled state and is waiting to run on an agent" [B20], and nothing of either | Capture, `hook`. Withheld; nothing, so it was announced, never ends, and is a 404 over REST |
| K69 | Which agent gets a job that is retried, if its queue's affinity and the agents' priorities differ? | P: priority is "the primary factor in job assignment", and a retry goes to "the agent that has most recently finished a job" or, if the queue says so, to "any agent which is different" [B35] | Capture, `agent-token`. A different one first, then priority, then who finished last |
| K70 | Which addresses take a build's ID where the pages have its number? | P: those of builds and artifacts require the number [B2] [B46], and the jobs' page says neither [B3]. `bk build download` asks for each job's log by the build's ID | Capture, `owner-token`. A job's log alone |
| K71 | What is a block's `unblock_url`? | P: "the `unblock_url` property points to this endpoint", which is `PUT …/jobs/{job.id}/unblock`; but the example under it is `https://buildkite.com/my-great-org/my-pipeline/builds/1#{job.id}` [B3] | Capture, `owner-token`. The endpoint, by the build's address, as `log_url` |
| K72 | In which order is `GET …/builds/{number}/jobs`, and does a walk by its cursor meet the jobs of an upload made meanwhile? | P: the page has the cursor and no order [B3] | Capture, `agent-token`. As they were made; it does |
| K73 | What becomes of a pipeline's builds that aren't over as it is deleted: are they cancelled first, and told of? | P: "Deleting a pipeline deletes all associated builds, job logs, artifacts, and history" [B69], and nothing of one under way | Capture, `owner-token`. A 501 that names the build |
| K74 | What do rebuild, cancel and the other writes whose page has no body do with one? | P: a rebuild "copies the commit, branch, message, environment variables, and pull request data from the original build" [B2] | Capture, `owner-token`. [As any body](#a-requests-body): a 400, or a 501 by the field's name |
| K75 | Can the name of a variable or of meta-data be empty, or a variable's have a `=`? | Open: no page says | Capture, `owner-token`. A 501, by name |

## Sources

All under `https://buildkite.com/docs/` unless a full address is given.

- **B6, B10 and B56 to B59** were read whole, or for the rules cited here, on 2026-12-27, from `buildkite.com/docs`. The four REST pages the [built operations](#what-is-built) come from say there what the copies in `specs/buildkite/pages/` say.
- **B1 to B6, B9, B18 to B20, B22 to B26, B28 to B40, B44 to B47 and B53** were read again on 2026-12-26, whole or for the rules cited here, in the source of the pages: the documentation repository [B53] at the commit in `specs/buildkite/pins.env`. The REST pages at that commit are in `specs/buildkite/pages/`.
- **B4, B42, B43 and B66 to B69** were read whole on 2026-12-27, from `buildkite.com/docs`. B4 there has the rules of a slug, which the copy only includes by name.
- **B22 to B24, B28, B31, B32, B34, B36 to B39, B65, B69 and B70** were read whole there on 2026-12-27, and B2, B3 and B5 in the copies, for the builds.
- **B27, B41 and B60 to B65** were read there too, whole or for the attributes they have, on 2026-12-27.
- **B3, B6, B15, B22, B28, B40, B41, B43, B45, B46, B60 and B71 to B75** were read there on 2026-12-27, for agents, uploads, logs and artifacts. B3's parts on logs and the environment say what the copy does.
- **B2, B3, B6, B15, B18 to B20, B22 to B24, B28, B30 to B32, B36 to B38, B45, B65, B74 and B76**, two of B22's diagrams among them, were read there on 2026-12-27, whole or for the rules cited, for unblocking, retries and time, and B53's schema in the copy for what it says of retries.
- **B15, B31, B34 to B36, B38, B40, B41, B43, B66 and B72** were read there again later that day, whole or for the rules cited, for the rules that run jobs, and B14 for whether it says more of which agent: it doesn't.
- **B18 to B21, B80 and B81** were read there whole on 2026-12-27, and B6, B37, B70 and B82 for the rules cited, for the webhooks. B80 says what the copy does.
- **B2, B3, B10 and B46**, and the pages of teams' members, of queues, of a cluster's tokens and of schedules, were read there again on 2026-12-27 for what [Buildkite's own clients](#buildkites-own-clients) do otherwise. No page there has the endpoints that are refused as [a client's](#refusals-of-the-api).
- **The others** were read on 2026-12-25, as the page's Markdown (the same path with `.md`) through a summarising fetch, so a detail may have been lost: a card reads its pages again.

|  | Page |
| --- | --- |
| B1 | `apis/rest-api` |
| B2 | `apis/rest-api/builds` |
| B3 | `apis/rest-api/jobs` |
| B4 | `apis/rest-api/pipelines` |
| B5 | `apis/rest-api/limits` |
| B6 | `platform/limits` |
| B7 | `apis/graphql-api` |
| B8 | `apis/graphql/graphql-resource-limits` |
| B9 | `apis/api-differences` |
| B10 | `apis/managing-api-tokens` |
| B11 | `apis/agent-api` |
| B12 | `apis/agent-api/stacks` |
| B13 | `apis/agent-api/metrics` |
| B14 | `agent/self-hosted/configure/job-dispatch` |
| B15 | `agent/lifecycle` |
| B16 | `agent/self-hosted/tokens` |
| B17 | `agent/self-hosted/scoped-agent-tokens` |
| B18 | `apis/webhooks/pipelines` |
| B19 | `apis/webhooks/pipelines/build-events` |
| B20 | `apis/webhooks/pipelines/job-events` |
| B21 | `apis/webhooks/pipelines/agent-events` |
| B22 | `pipelines/configure/defining-steps` |
| B23 | `pipelines/configure/step-types/wait-step` |
| B24 | `pipelines/configure/step-types/block-step` |
| B25 | `pipelines/configure/step-types/trigger-step` |
| B26 | `pipelines/configure/step-types/group-step` |
| B27 | `pipelines/configure/step-types/command-step` |
| B28 | `pipelines/configure/depends-on` |
| B29 | `pipelines/configure/conditionals` |
| B30 | `pipelines/configure/workflows/controlling-concurrency` |
| B31 | `pipelines/configure/retry` |
| B32 | `pipelines/configure/soft-fail` |
| B33 | `pipelines/configure/workflows/build-matrix` |
| B34 | `pipelines/configure/workflows/job-priority` |
| B35 | `agent/self-hosted/prioritization` |
| B36 | `pipelines/configure/build-timeouts` |
| B37 | `pipelines/configure/maximum-build-lifetime` |
| B38 | `pipelines/configure/canceling-builds` |
| B39 | `pipelines/configure/skipping` |
| B40 | `pipelines/configure/dynamic-pipelines` |
| B41 | `agent/cli/reference/pipeline` |
| B42 | `pipelines/security/clusters` |
| B43 | `agent/queues` |
| B44 | `apis/rest-api/clusters`, `apis/rest-api/clusters/queues` |
| B45 | `apis/rest-api/agents` |
| B46 | `apis/rest-api/artifacts` |
| B47 | `apis/rest-api/annotations` |
| B48 | `agent/buildkite-hosted` |
| B49 | `pipelines/source-control/github` |
| B50 | `pipelines/configure/notifications` |
| B51 | `pipelines/tutorials/github-merge-queue` |
| B52 | `pipelines/security/incoming-webhooks` |
| B53 | `https://github.com/buildkite/docs`: the source of these pages, its `LICENSE.md`, and `data/graphql/schema.graphql`, copied but not studied |
| B54 | `https://github.com/buildkite/agent/tree/main/api`: the listing (`agents.go`, `jobs.go`, `pings.go`, `chunks.go`, `artifacts.go`, `pipelines.go`, `meta_data.go`, `annotations.go`, `oidc.go` and others). No file read |
| B55 | `apis/agent-api/internal-job`: an API the agent serves to its own job on a socket, so nothing of the twin's |
| B56 | `agent/self-hosted/gcp/elastic-ci-stack/configuration-parameters`: what an organisation's slug may contain |
| B57 | `apis/workload-identity-federation/supported-endpoints` |
| B58 | `platform/security/checklist`: a revocation rehearsed, "Expect `200`, then `204`, then `401`" |
| B59 | `platform/security/tokens` |
| B60 | `apis/rest-api/step-uploads` |
| B61 | `pipelines/integrations/plugins/using` |
| B62 | `pipelines/configure/git-checkout` |
| B63 | `pipelines/security/secrets/buildkite-secrets` |
| B64 | `agent/buildkite-hosted/cache-volumes` |
| B65 | `pipelines/configure/step-types/input-step` |
| B66 | `agent/queues/managing` |
| B67 | `pipelines/security/clusters/manage` |
| B68 | `pipelines/configure/tags`: 10 tags of 128 characters |
| B69 | `pipelines/configure/workflows/archiving-and-deleting-pipelines` |
| B70 | `pipelines/configure/workflows/branch-configuration` |
| B71 | `agent/cli/reference/start` |
| B72 | `agent/self-hosted/pausing-and-resuming` |
| B73 | `pipelines/configure/managing-log-output` |
| B74 | `pipelines/configure/environment-variables` |
| B75 | `pipelines/configure/artifact-retention` |
| B76 | `pipelines/configure/build-meta-data` |
| B80 | `apis/rest-api/organizations/notification-services` |
| B81 | `apis/webhooks/pipelines/ping-events` |
| B82 | `pipelines/integrations/observability/amazon-eventbridge`: another service's events, in shapes of their own |

Also read, with nothing used: `apis/webhooks/pipelines/integrations`, `apis/webhooks/pipelines/agent-token-events`, and `llms.txt` for the list of pages.

### Not read

So what this page says of them is believed:

- The prose of REST's pages outside slice 1: members, teams, rules, templates and so on. Their endpoints are in the route table.
- The GraphQL cookbooks, and the schema's contents.
- Scheduled builds, cluster rules, OIDC, signed pipelines, the hosted agents' pages for each platform.
- The pricing page, and the catalogue at `api.buildkite.com/.well-known/api-catalog` that B1 names, which is on the API's host.
- Any source file of the agent or the Terraform provider. Of `bk` and `go-buildkite`, at the [pinned versions](#buildkites-own-clients), what they ask for was read, and not their history.
