# Webhooks

> How the twin calls a consumer back, a GitHub App's webhook, or a repository's or an organisation's own: which causes make which deliveries, how they are sent with a single writer, how a test waits for quiet, what a replay does, and what stays refused. Built so far: the App's [configuration](#configuration) and [a repository's](#a-repositorys-own-webhooks) and [an organisation's own webhooks](#an-organisations-own-webhooks), the outbox with the payloads of the App's own events, `pull_request`, reviews, review comments, threads, `issue_comment`, `check_run`, `check_suite`, `push`, `status`, `branch_protection_rule`, `registry_package`, `package`, `repository_ruleset`, `issues`, `sub_issues`, `issue_dependencies`, `label`, `milestone`, `repository`, `public`, `fork`, `create`, `delete`, `release`, `star`, `watch`, `organization`, `team`, `membership`, `team_add`, `member`, `org_block`, `merge_group`, `workflow_job` and `workflow_run`, [sending](#sending-and-settling) on every clock, the [deliveries API](#the-deliveries-api) with redelivery, and scripted [faults and disorder](#faults-and-disorder). The rest is a design, and what is left of it is in [the backlog](../tasks/backlog/webhooks.md).

Nothing here is captured. Every rule is **believed**: from GitHub's docs and published schemas ([sources](#sources), all read 2026-12-23, cited as [S1] and so on), or the twin's own choice, marked **(twin)**. What no document settles is refused by name and numbered under [open questions](#open-questions), W1 onwards. Nothing falls back to a plausible value.

## The decision

**A derived outbox, sent one delivery at a time with the twin unlocked. Each attempt's outcome is an event.**

- **That a delivery is owed is an effect, so it isn't in the log.** It follows from the event that caused it, the App's webhook and its installations. An **outbox** derives it in that event's tick, payload included, and keeps it outside GitHub's own state.
- **What the consumer answered is a cause**: it comes from outside and nothing can derive it. It is recorded as `webhook_delivery_attempted`, by the harness's actor (`twin`), and doesn't move a step clock.
- **A redelivery** is a cause too: `webhook_redelivery_requested`, by the App ([the deliveries API](#the-deliveries-api)).

```mermaid
sequenceDiagram
    participant H as harness
    participant T as twin (one mutex)
    participant O as outbox
    participant C as consumer (the App)
    H->>T: write, git push or /_twin/events
    activate T
    T->>O: event appended: derive deliveries, render and freeze each payload
    deactivate T
    H->>T: POST /_twin/webhooks/deliver
    loop until nothing is due
        T->>O: lock, take the oldest due, unlock
        T->>C: POST the frozen bytes (no lock held)
        C->>T: ordinary API calls, each taking the lock
        T->>O: their events owe more deliveries, at the tail
        C-->>T: 2xx, an error, or no answer
        T->>T: lock, append webhook_delivery_attempted, unlock
    end
    T-->>H: what was sent, and whether it is settled
```

**In code** it is two halves.

- **What any twin's calls need is `internal/engine/outbox`** ([the engine's](server.md#the-outbox)): the calls and their states, `Sender`, which touches nothing of the twin's, `Deliver`, `KeepDelivering` and `Wait`, which take the mutex to take a delivery and to record its attempt and never between, what a fault does, and `/_twin/webhooks`. It knows nothing of GitHub.
- **What is GitHub's is `internal/webhook`**: the [catalogue](#events) of what each event owes, to whom, [the request](#the-request) and its signatures, which deliveries a fault rule matches, GitHub's words for an outcome, and redelivery. `webhook.Outbox` is the engine's with these as its rules. It watches the log on both sides of the projection, so that a rule can read the world its event is about to change ([pinned reads](projection.md#pinned-reads)). The attempt's and the redelivery's events are `internal/eventlog/hookdomain`'s.

`twin.New` feeds a loaded log through the same observers, one event at a time. Until the log has a webhook, an event costs a few type assertions. A twin made without a payload renderer (`twin.Config.Webhooks`), as most tests' are, derives nothing and answers `/_twin/webhooks` with 501; the command always gives one.

### Rejected

| Alternative | Why not |
| --- | --- |
| Deliver inside the request that caused it | GitHub's answer doesn't wait for a consumer, so a client would see an order that can't happen. A handler that writes would nest deliveries, and a consumer that handles one at a time would deadlock |
| Hold the lock while posting | The consumer's first API call waits for a lock its own delivery holds: a certain deadlock |
| A goroutine per delivery | Order would depend on the scheduler, against [AGENTS.md](../AGENTS.md)'s determinism, and "everything is settled" would be unknowable |
| Deliveries or payloads as events | They are effects. A seed's author would be writing GitHub's rules, and a payload would go stale when the renderer is fixed |
| Everything in memory, nothing recorded | `GET /app/hook/deliveries` would not be a function of the log, and a replay couldn't tell a sent delivery from an owed one |
| Only let the harness fetch deliveries and post them itself | Every consumer would need a forwarder, and the signature and failures would be its own. `GET /_twin/webhooks` still shows each delivery's bytes |

## Replay

**Loading a log never calls anyone (twin).** A delivery caused by an event loaded at startup is `past`: rendered, listed on the control plane, not owed. One that would have been `withheld` is `past` too, and keeps its reason; one that a [fault rule](#faults-and-disorder) dropped is `dropped` again. So a seed's history isn't announced to an App that starts now, and a saved run replays silently, with its recorded attempts answering the deliveries API. A seeded event dated in the future is recorded after the load, so it is owed when the clock reaches it.

Asking is explicit: `{"from_sequence": N}` on [`deliver`](#driving-it) makes every `past` delivery with no attempt, from an event at or after N, owed again. That is how a run saved halfway carries on, on a manual or step clock; a wall clock has no `deliver`, and nothing else owes a `past` delivery again there. A [redelivery](#the-deliveries-api) of it, by its ID on the control plane, is the other way, on any clock.

An attempt is **checked against the outbox as it loads**: one at a delivery that no event caused, or that couldn't be made, fails the load by name, as does a second at the same delivery. Only the sender records one: `POST /_twin/events` refuses it (422), and so does a load that would schedule it, as with a `-clock-start` before the end of a saved run. A twin with no renderer checks only what the log alone shows. A **redelivery** is checked as it loads too: its delivery is there, is that App's and could be made. That it was young enough and its hook unchanged was checked when it was asked for, and isn't again, so that a log that was recorded always loads. It is `past` until its own attempt.

The same seed, clock moves and requests, with a consumer that answers the same, give the same log. With one that works in the background, the order of its calls is its own, and the **saved log** is what replays exactly. An attempt takes a sequence number, as every event does, so a world with a webhook gives later entities other IDs than one without ([faults](faults.md#rules-are-events) has the same cost). A payload's URLs use the origin the twin was started with, so replaying on another origin renders other URLs. The origin is `-api-url`, or the address the twin listens on (loopback, when that is every address).

## Sending and settling

### The consumer calls back

No lock is held over the network, so a handler can read and write freely. Each call is an ordinary request that takes the mutex, and it sees the state **now**, which may be ahead of the payload, as on GitHub. Its writes add deliveries at the tail of the outbox, its own actions included (believed: nothing in [S1] exempts them; [W12](#open-questions)).

**One delivery is in flight at a time (twin)**, across all Apps (built). A handler that works before it answers therefore runs in an order that replays exactly. Two Apps that wait for each other inside a handler would stall: answer first, as GitHub asks [S2].

### Driving it

The clock's mode decides who drives. There is no flag.

| Clock | Who sends | Timeout |
| --- | --- | --- |
| manual, step | **The harness**, with `POST /_twin/webhooks/deliver`. Nothing is sent otherwise (built) | None of its own: their seconds aren't real. The harness giving up its request ends a hung delivery, which is owed again with no attempt recorded, though the App may have acted on it. A GitHub timeout is [scripted](#faults-and-disorder) |
| wall | **The twin** (built): one background sender, its only goroutine, started and stopped with the server ([how](server.md#concurrency)). It wakes at an event and when something falls due, scheduled events included | 10 real seconds [S2] for the whole answer, timed inside `internal/clock`. The twin then hangs up, records the attempt and sends the next |

| Endpoint |  |
| --- | --- |
| `GET /_twin/webhooks` (built) | Every delivery, oldest first: ID, GUID, cause (`seq`), App, installation and repository IDs, event, action, state, reason, [`class`](#why-one-is-withheld), due time, the hook as it was (without its secret), headers, and the body as a string, exactly as it is signed; `redelivery_of`, the ID of the delivery that a redelivery sends again; `duplicate_of` and `fault`, what a [fault rule](#faults-and-disorder) did; its `attempt`, with the response, once it has one. And `settled`, `next_due`, of all there are. For a page of a long list: `after=ID` leaves out that delivery and those before it, `limit=n` stops after n, and the answer then has `next_after`, the next page's `after`, unless it is the last; `state=owed,blocked` gives those states alone; `bodies=false` leaves out each request's headers and body and the response, as `deliver` does. Anything else in the query is a 400 |
| `POST /_twin/webhooks/deliver` (built) | Sends what is due, oldest first, what its own handlers cause included, until nothing is. `{"max": n}` stops after n (default 1000, so two Apps answering each other end). `{"from_sequence": N}` as [above](#replay). 409 on a wall clock, naming `wait`, and while another is running: a handler can't call it. The body may be empty |
| `POST /_twin/webhooks/wait` (built) | Blocks until a condition holds: `{"settled": true}`, or `{"until": {"type": "check_run_updated", "after": N}}`, an event of that type after sequence N, which may have come already. Both members are required, and an event type the log doesn't have is a 422. `timeout`, in real seconds on any clock, 1 to 3600, is required; 408 when it passes. It sends nothing and moves no clock |

`deliver` answers `{"delivered": [...], "settled": bool, "next_due": time or null, "withheld": [...], "blocked": [...], "seq": n}`, `seq` being the last event's. The first is what this call sent; `withheld` and `blocked` are every one there is. Each is as `GET /_twin/webhooks` has it, without its request or the response's. `deliver` never moves the clock: a delivery due later leaves `settled` false and gives `next_due`.

`wait` answers the same but for `delivered`, with `event`: the first event it waited for, as a saved line, whose `seq` is the next `after`; null for `settled`. Its 408 has all that too, as things stood then, and a `message`. It ends early with a 500 if the twin breaks, a 503 if the twin stops, and for `settled`, with a **409 as soon as a delivery is `blocked`**: that never settles, so waiting longer can't help. The message names the target and the flag that allows it. `until` isn't held up by one. A handler can't wait for `settled` before it answers: its own delivery is in flight.

A delivery is in one state:

| State | Meaning | Settled? |
| --- | --- | --- |
| `owed` | To be sent, now or at its due time | no |
| `in_flight` | Being posted | no |
| `attempted` | Has its one attempt | yes |
| `past` | From before the load | yes |
| `dropped` | A fault rule lost it | yes |
| `withheld` | GitHub sends or may send it and the twin can't say what: the reason names the action or the open question, and its [`class`](#why-one-is-withheld) is that in a word | yes, and listed in every answer so a test can assert there are none |
| `blocked` | Its target isn't [allowed](#outbound-access). It isn't tried again: start the twin from its saved events with the target allowed, and `from_sequence` | no |

<a id="why-one-is-withheld"></a>**Why one is withheld**, for a test that expects some and no others: `class` is one of these, and stays the same once a log is loaded, though the delivery is `past` then.

| `class` | Meaning |
| --- | --- |
| `W35`, `A35`, `K17`, … | The open question it waits for: here, or in [Actions](actions.md#open-questions), [packages](packages.md#open-questions), [rulesets](rulesets.md#open-questions) and [the merge queue](merge-queue.md#open-questions) |
| `start-not-told` | The `in_progress` of a job that one report started and ended, and of its run. Report the start first |
| `too-large` | GitHub doesn't send it either |
| `past-limit` | An event has 999 numbers for its deliveries (twin). This one stands for all past them, which aren't sent, and its reason says how many: have fewer Apps or webhooks listen |
| `not-served` | The twin makes no such payload, or can't represent what it is about |

```sh
curl -s localhost:8080/_twin/webhooks | jq '[.deliveries[] | select(.class and .class != "A35")]'    # want []
```

An ordinary workflow has two of them: `start-not-told`, which a harness avoids, and [`A35`](actions.md#webhooks), the jobs that a re-run copies.

**Waiting without sleeping.** If the App works before it answers, one `deliver` that answers `settled: true` is the end. If it answers 202 and works later, the twin can't see that work, so the test alternates: `deliver`, then wait for the App (its own idle signal, or `wait` with `until`), and again until a `deliver` sends nothing. On a wall clock `settled` covers the sending, and the same `until` covers the App: note `seq` from `GET /_twin/status`, make the change, wait `until` the event the App's work ends with, then for `settled`, which covers what that work caused.

**Stopping** (SIGTERM or an interrupt) hangs up on the delivery in flight, on any clock. Nothing is recorded, so it is still owed, though the App may have acted on it. A log saved then loads with it as `past`, as [any delivery without an attempt](#replay).

### Running an App against it

The [reviewer story](base-world.md#app-reviewer) has an App registered and installed, whose webhook is `http://127.0.0.1:8181/webhook`:

```sh
go run ./cmd/app-key reviewer > reviewer.pem    # the App's private key; its client ID is fake-client-reviewer
go run ./cmd/github-twin -clock wall -seed-file internal/world/stories/app-reviewer.jsonl
```

Give the App that key and client ID (or its `id` from `GET /app`), the webhook secret `fake-webhook-secret`, and `http://127.0.0.1:8080` as GitHub's API URL. Then act as someone else, and the twin calls it:

```sh
curl -H 'Authorization: Bearer fake-token-alice' http://127.0.0.1:8080/repos/acme/ledger/issues/1/comments -d '{"body":"Ready for a look"}'
curl http://127.0.0.1:8080/_twin/webhooks/wait -d '{"settled":true,"timeout":60}'
curl http://127.0.0.1:8080/_twin/webhooks    # every delivery, and what the App answered
```

[`examples/reviewer`](#a-worked-example) is such an App, whole. An App listening elsewhere changes its URL as on GitHub (`PATCH /app/hook/config` with its JWT), or in the seed; one that isn't on loopback also needs [`-webhook-allow`](#outbound-access).

### A worked example

[`examples/reviewer`](../examples/reviewer/main.go) is a pull request reviewer to copy: a small Go program that knows only its webhook's URL and secret, its client ID, its key and the API's address, and imports nothing of the twin's. Its rule is that an added `TODO` blocks, where yours has a model. It holds a merge with a review thread and a failed check, lets it go when the thread is settled, and merges when someone who can write comments `/merge`. **How to run it by hand, against the twin or GitHub, is the comment at the top of `main.go`.**

What it does that such an App is easily written without ([`app`](../examples/reviewer/app/app.go)):

| It | Because |
| --- | --- |
| Answers 202 and works afterwards, one delivery at a time | GitHub hangs up after 10 seconds, and two at once would each make the comment |
| Checks the signature before it reads the body | Anyone can call the URL |
| Remembers a GUID when it has finished with it, not before | A redelivery of one that failed has the same GUID, and must work |
| Reads the head, its runs, threads, reviews and comments from the API each time | A payload is the past, and the App's memory may be gone |
| Looks at the head once more after reading the diff | The diff is of whatever the head is by then, and a verdict on a commit it didn't read could be gone back to |
| Ignores what its own bot did | It is told of that too, and would never stop |
| Acts on `pull_request` `synchronize` alone of the three deliveries a push makes | `push` names no pull request, and `check_suite` `requested` may come before there is one |
| Creates its check run in progress and completes it once; to change its mind, or when asked again, it makes another | The merge is held while it works and if it dies. A run completed twice is [W35](#open-questions) |
| Looks at every open pull request as it starts and then every 10 minutes, and asks again for what failed | GitHub never retries, and shows no sign of a delivery it lost |

`TestReviewerApp` ([example_reviewer_workflow_test.go](../internal/server/example_reviewer_workflow_test.go)) plays the people around it on a step clock: a merge refused, a fix, reruns, a late, a repeated and a reversed `synchronize`, a forgery, the App down during a push, a bypass by an admin, and the merge. `TestReviewerAppNeedsItsChecks` takes away its signature check, its GUIDs and its look at the head, and the step about each fails. `TestReviewerAppOnAWallClock` ([cmd/github-twin](../cmd/github-twin/example_reviewer_test.go)) runs it as a process of its own.

One delivery it might get on GitHub is `withheld` all along: `pull_request_review` `dismissed`, for an approval that a push dismisses ([W5](#open-questions)). It doesn't need it, as it looks for its own approval of a head before it makes one.

## Time and failure

- **Due** at the event's time, plus any scripted delay. The outbox sends by due time, then delivery ID, but for one that is [reordered](#faults-and-disorder). IDs rise with the sequence.
- **Success** is a 2xx within 10 seconds [S2]. A 4xx, a 5xx, a refused connection or no answer in time is a failure [S4].
- **GitHub never retries by itself** [S3], so each delivery has one attempt. A **redelivery** (built) is a new delivery: a new ID, the **same GUID** [S2] and request, signatures included, `redelivery: true`, due at once and sent by the usual driver. It can fail, and be redelivered. Deliveries from the past 3 days can be redelivered [S5], by the simulated clock and when each was attempted; an older one is refused ([W10](#open-questions)).
- **`duration`** is the clock's difference over the attempt, in whole seconds: 0 on a manual clock whose consumer writes nothing. For a timeout it is always 10, GitHub's limit **(twin)**, where the clock's whole seconds could differ by 11.
- **`status`** is `OK` for a success [S3]. For a failure it is the troubleshooting page's words [S4]: `invalid HTTP response` (a 4xx or 5xx), `failed to connect to network` (refused), `failed to connect to host` (no such name), `peer certificate cannot be authenticated with given CA certificates` (unless the hook's `insecure_ssl` is on), and `timed out` (no whole answer in 10 seconds: a status whose body doesn't end isn't one, believed). `status_code` is the consumer's, or 502 for a failed connection, from the schema's own example [S7]. A timeout has no documented code, so none is recorded: [W3](#open-questions).
- **What no document names has no `status`**: a 3xx or another odd code (`status_code` is there, [W4](#open-questions)), and a connection that ends with no HTTP response, or fails in another way (no code either, [W20](#open-questions)). The attempt is recorded without it, and the control plane shows `null` and a `reason` naming the question.
- **The response is kept** with the attempt: its headers, sorted by name, and the first 1 MiB of its body **(twin)**, `cut` if there was more or the connection broke in it. A body that isn't UTF-8 is `body_base64`. `Date` is left out **(twin)**: it is the consumer's real clock, and no two runs would have the same log.
- **An App that was down recovers by itself**, as GitHub's script does [S15]: it lists its deliveries, groups them by GUID, and asks again for one of each GUID that has none with the status `OK`. The twin sends them as any others: at the next `deliver`, or by itself on a wall clock.
- **Redirects aren't followed (twin)**: the target may not be allowed. What GitHub does is [W4](#open-questions).
- **Order isn't guaranteed** on GitHub [S4]. By default the twin keeps the order of causes, one GitHub could produce too. Disorder is turned on.

### Faults and disorder

A rule in [`/_twin/faults`](faults.md) names `webhook` (`{"event", "action", "app"}`, each optional, `app` being the App's slug) in place of `path` or `operation`, with `after` and `times`:

```sh
curl http://127.0.0.1:8080/_twin/faults -d '{"webhook": {"event": "pull_request", "action": "synchronize"}, "after": 1, "times": 1, "effect": "delay", "seconds": 60}'
```

| Effect | What happens | What the [deliveries API](#the-deliveries-api) shows |
| --- | --- | --- |
| `drop` | Never sent, and has no attempt: its state is `dropped` | No sign of it: a 404, for a redelivery too. The App can only find out by looking at the world |
| `delay` (`seconds`, up to a week) | Due that much later by the clock. `next_due` says when, and moving the clock there makes it due | Nothing until it is sent |
| `reorder` | Sent just after the next delivery to the same App that the rule matches, however long that takes. With none, it is sent when nothing else is due | The two, in the order they were sent |
| `duplicate` | A second delivery with the same GUID and request, right after | Both, each with its own ID, and `redelivery` false ([W41](#open-questions)) |
| `delivery_timeout` | The consumer gets it and may act on it; its answer is discarded, and the attempt reads `timed out`, at once. If it can't be connected to, that is what the attempt reads | A 501 for it and for a page that has it ([W3](#open-questions)) |
| `connection_failed` | Not sent; the attempt reads `failed to connect to network`: the App is down | The failure, so GitHub's script gets it back |

The effects are the harness's. That GitHub delivers late and out of order is documented [S4]; that it loses or repeats a delivery unasked is not.

- **Counted as they are derived**, a redelivery too, so which rule fires is settled in the tick of the cause and is a function of the log, unlike an API rule's. As for [API calls](faults.md#matching-and-counting), every rule that matches counts, and the oldest whose window holds the delivery fires: one effect each. A replay has the same faults and the same counts.
- **Not counted**: a duplicate, or a rule that repeats everything would never end, and a delivery that is `withheld`, as nothing is sent that could go wrong.
- **History counts.** A rule in a seed counts the `past` deliveries of the events after it. Put it last, or narrow it.
- **Several reordered in a row come backwards**, as each waits for the next. A rule that names one event and action swaps two of that kind, whatever comes between; one that names nothing swaps with whatever is next. `"times": 1` swaps one pair.
- **On a wall clock** a reordered delivery with no other owed yet is sent at once, so `reorder` swaps only what one event causes, or what was held up. To have one surely overtaken, use `delay`.
- **A redelivery** is a delivery of its own: what went wrong with the first doesn't with it, unless a rule fires again.
- **An action or an App there is none of** isn't refused, unlike an event: the rule's `matched` in `GET /_twin/faults` stays 0.

A **consistency setting**, `webhook_delay`, delays every delivery by the same seconds, a redelivery's too, fixed in the tick like the [others](consistency.md#how-they-behave). A rule's `delay` adds to it. Off by default.

An App that survives all of this handles each GUID once, remembering only those it finished, reads the state from the API and not from the payload, and now and then looks for what it was never told of (`TestAppSurvivesDisorder`).

### Outbound access

**Loopback only, unless told otherwise (twin, built).** The address is checked after the name is resolved, at the dial, and the connection is made to the very address checked. `-webhook-allow host[:port]` (`GITHUB_TWIN_WEBHOOK_ALLOW`, comma-separated) adds a target: a name as the hook's URL has it, wherever it resolves, or an IP address, which a name may resolve to. The sender ignores proxy variables, follows no redirect and sends no credential, not even one in the URL. Resolving a name may ask a DNS server; nothing else leaves for a target that isn't allowed. A target not allowed is `blocked`: never sent, and never recorded as if GitHub had failed to reach it. GitHub refuses `localhost` as a webhook URL [S4]; the twin accepts it, as it is the normal case here.

## The request

`POST` to the webhook's URL. The headers and body are made with the payload and frozen with it (`internal/webhook/request.go`), and the sender posts them as they are. It adds `Host`, `Content-Length` and `Connection: close`, as each delivery has its own connection.

| Header | Value |
| --- | --- |
| `X-GitHub-Hook-ID` | The hook's ID |
| `X-GitHub-Event` | The event's name |
| `X-GitHub-Delivery` | The GUID |
| `X-Hub-Signature-256`, `X-Hub-Signature` | `sha256=` and `sha1=`, the hex HMAC of **the body as sent**, only when there is a secret [S1] |
| `User-Agent` | `GitHub-Hookshot/` and a fixed suffix [S1] |
| `X-GitHub-Hook-Installation-Target-ID` | The App's ID, or the repository's or the organisation's for its own webhook: "the resource where the webhook was created" [S1] |
| `X-GitHub-Hook-Installation-Target-Type` | `repository` for a repository's own webhook and `organization` for an organisation's [S1]. For an App's it is **left out**: [W1](#open-questions) |
| `Content-Type` | `application/json`, or `application/x-www-form-urlencoded` with the JSON in `payload` [S6] |

- **GUIDs** are the event's, shared by every hook it goes to [S7]. They have the shape of GitHub's example (a version 1 UUID) and come from the sequence number and the webhook event's place in that tick, as `ids.MergeRequestUUID` does (`ids.WebhookGUID`). Delivery IDs are `ids.Child` of the sequence.
- **Payloads over 25 MB aren't delivered** [S1]: `withheld`, with the size. The cap is taken as 25,000,000 bytes of JSON.
- The signature is checked against [S8]'s published secret, body and digest.

## Configuration

The domain is `internal/eventlog/orgdomain/events_app_webhook.go` and `webhook_events.go`, the projection `orgproj/app_webhook.go`, REST `rest/service_app_webhook.go`.

Each App has **one** webhook, subscribed to nothing by default; it can be deactivated, not deleted [S9].

- **Seeded** on `app_registered`: `webhook` (`url`, `content_type`, `secret`, `insecure_ssl`, `active`) and `events`. An App without `webhook` has none, and gets nothing. `content_type` is required in the event, as GitHub's default is `form` [S7], which few expect; `active` is true and `insecure_ssl` false unless told. The URL is `http` or `https`; the twin takes a localhost one **(twin)**, which GitHub doesn't [S4].
- **Changed** by `app_webhook_configured` (`PATCH /app/hook/config`, by the App) and by `app_webhook_changed` (active and events, which GitHub's settings page has and no API does: the App's owner, through the seed or `/_twin/events`). Each changes only the fields given, and moves the App's `updated_at`, as a change of its permissions was captured to. An App without a webhook gets one only at registration **(twin)**.
- **An App that stops asking for a permission** loses the subscriptions that need it, for good: asking for it again doesn't bring them back. Inferred from "changing the permissions of an app may also change the webhooks that your app can subscribe to" [S11]. An installation that holds less than the App asks for keeps the subscription, and gets the event once it holds the permission.
- **`apps/webhooks`**, with the App's JWT: `GET` and `PATCH /app/hook/config` and the [deliveries API](#the-deliveries-api). A secret reads as `********` [S7], and is left out when there is none, as the schema allows. `insecure_ssl` is taken as a string or a number and answered as a string, as in the description's example. Only the 200s are documented, so what they don't cover is a 501 by name: [W15](#open-questions).
- **`events`** on the App (and so on its check runs and suites) and on its installations is what it gets: its subscriptions and the automatic `check_run` and `check_suite`, by name, for an installation by the permissions that installation holds. Whether the webhook is active doesn't matter. The two events every App gets aren't listed, nor is anything for an App without a webhook ([W16](#open-questions)).

### A repository's own webhooks

A repository has its own webhooks, for a consumer that isn't an App (`orgdomain/events_repo_webhook.go`, `orgproj/own_webhook.go`, `rest/service_repo_webhook.go`). All from the REST description [S7], which is alike in both versions; GraphQL has none.

- **Events.** `repository_webhook_created` and `repository_webhook_edited` have the whole webhook as it stands after (`webhook`, as an App's, and `events`, at least one, or `["*"]` alone for all), `repository_webhook_deleted` its `id`. `repository_webhook_pinged`, `repository_webhook_tested` and `repository_webhook_redelivery_requested` (`delivery`) ask for a delivery. A seed writes the same ones. The webhook's ID is `orgdomain.RepoWebhookID` of its creation's sequence, and no App's webhook has the same. A webhook goes with its repository.
- **Who may**: someone with admin on the repository ("must be a repository owner, or have admin access" [S7]), with a token's `repo` scope, or `read:repo_hook` to read and `write:repo_hook` to write; or an App whose installation covers the repository with `repository_hooks` at `read` or `write`. Anyone else who can see the repository gets a 404, and an App without the permission its usual 403 ([W97](#open-questions)).
- **Creating** (201, with `Location`) takes GitHub's defaults: `content_type` `form`, `insecure_ssl` 0, `events` `["push"]`, `active` true. Two webhooks may share a config only if their events don't overlap [S7]; what refuses one that does is [W92](#open-questions). Only [events the twin sends](#who-gets-a-delivery) can be subscribed to, for the reason given there.
- **At most 20 for an event** [S17], one for `*` counted for each: the next, made or changed, is a 422 (believed). The page has only its words, "cannot have more than 20 webhooks" [S4]; that an inactive one counts, and the rest of the body, is [W92](#open-questions). An organisation's are counted by themselves. Delete the ones a test run is done with.
- **`PATCH …/hooks/{id}`**: `events` replaces them all, `add_events` and `remove_events` change them. A `config` replaces the whole config: a secret not given again is removed (documented). Without a `config`, it stays ([W93](#open-questions)). **`PATCH …/hooks/{id}/config`** changes only the settings given.
- **`last_response`** is left out ([W91](#open-questions)), though the schema requires it.
- **`POST …/pings`** sends a `ping`, as creating does.
- **`POST …/tests`** (204) sends this webhook alone "the latest push to the current repository" [S7]: the last `push` of any branch or tag, a deletion included, as that push said it and by whoever pushed it, in a delivery with its own ID and GUID ([W94](#open-questions)). The projection keeps which push that was ([`latest_push`](pull-request-events.md#projection)), so it may come from the seed. A webhook that isn't subscribed to `push` gets the same 204 and no delivery (documented). Where nothing says which push is the latest, the test is a 501 that records nothing ([W200 to W202](#open-questions)). The [events feed](events-feed.md) has no entry for a test.
- **Its deliveries** are the [deliveries API](#the-deliveries-api) under `…/hooks/{id}/deliveries`.

### An organisation's own webhooks

An organisation has webhooks of its own too, each told of all its repositories (`orgdomain/events_org_webhook.go`, `orgproj/own_webhook.go`, `rest/service_org_webhook.go`). They are [a repository's](#a-repositorys-own-webhooks), with these differences, from the REST description [S7], alike in both versions:

- **Events.** `organization_webhook_created`, `_edited`, `_deleted`, `_pinged` and `_redelivery_requested`, with `org` where a repository's have `repo`. They are a second set of types **(twin)**: one set with either owner would let an event name both or neither, and who may cause one isn't the same. The rules of a webhook, its rows and its rendering are shared.
- **Who may**: an owner ("you must be an organization owner"), with a token's `admin:org_hook`, to read too: `admin:org` doesn't include it, so the base world's owner needs [a token](server.md#tokens) with it. Or an App installed on the organisation with `organization_hooks` at `read` or `write`, whichever repositories that covers. Anyone else gets the documented 404, and an App without the permission its usual 403 ([W130](#open-questions)). Whose webhooks an owner or an App sees is [W133](#open-questions).
- **Creating** needs `name`, which is `web`, and `config` with its `url`. A body without one gets GitHub's usual 422 for what a request must have. The defaults are a repository's. A `username` or `password` in `config` is refused ([W131](#open-questions)), and so is a webhook with another's config and an event in common, which is documented only for a repository's ([W132](#open-questions)).
- **`PATCH …/hooks/{id}`** has no `add_events` or `remove_events`. The rest of W92, W93 and W95 holds for these too.
- **It has no `last_response`, no `test_url` and no `…/tests`**: the description has none.

### The deliveries API

What a webhook was sent, and asking for it again, in both versions, which describe it alike [S7] (`rest/service_app_deliveries.go`, `webhook/redeliver.go`): an App's under `/app/hook/deliveries`, with its JWT, and [a repository's own](#a-repositorys-own-webhooks) under `/repos/{owner}/{repo}/hooks/{id}/deliveries`, and [an organisation's](#an-organisations-own-webhooks) under `/orgs/{org}/hooks/{id}/deliveries`, by whoever may read or change that webhook. What follows is said of an App's and holds for all. It reads the outbox, not the projection.

- **`GET /app/hook/deliveries`** has the App's `attempted` deliveries of the past 3 days, to the second. They come **newest first**, by when they were attempted: the script stops at the first page whose last `delivered_at` is too old for it [S15], so GitHub's do too. `delivered_at` is when the attempt ended (twin). `throttled_at` is null, as nothing here throttles.
- **Pages** are `per_page` long. `cursor` names "the starting delivery" of a page [S7]; the twin's is its ID. `Link` has `next` and `prev`, each the request's own query with that page's cursor, so what is delivered between two pages moves neither ([W38](#open-questions)).
- **`status`** goes by `status_code` [S7]: `success` is 200 to 399, `failure` 400 to 599.
- **`GET /app/hook/deliveries/{id}`** adds the URL, the request (its headers as sent, and the JSON payload, taken out of a form) and the response. A response header sent twice is one value, joined with a comma. `Date` [isn't kept](#time-and-failure), so it isn't there either (twin).
- **`POST /app/hook/deliveries/{id}/attempts`** is a 202 with an empty object. It records `webhook_redelivery_requested` (`delivery`), by the App's bot (`repository_webhook_redelivery_requested` or `organization_webhook_redelivery_requested`, by who asked, for the others), which `/_twin/events` takes too, now and not for later. A `past` delivery can be redelivered though the list doesn't have it, and a `dropped` one is a 404. What the App is subscribed to by now doesn't matter (twin).
- **What needs a value no document gives is a 501 naming it**, for that delivery and for a page that would have it: a delivery that timed out ([W3](#open-questions)), was redirected ([W4](#open-questions)) or was hung up on ([W20](#open-questions)). So an App that dies while it handles a delivery hides that page from itself until the delivery is 3 days old. The control plane shows it, and redelivering it by its ID works. A smaller `per_page`, or `status`, may avoid it.
- **Another webhook's delivery** is a 404, as is one that doesn't exist (believed, as elsewhere). An installation token and a user are a 401 on an App's.
- **Refused redeliveries** record nothing, over the API (501) and `/_twin/events` (422): one over 3 days old; one whose webhook is inactive or deleted, or has another URL, content type, secret or `insecure_ssl` than it was sent with ([W10](#open-questions)); one that hasn't been sent ([W39](#open-questions)); and one that is `withheld` or `blocked`. A batch of events can't change a webhook and then ask for a redelivery.

### Who gets a delivery

An App whose hook is active, with an installation that reaches the repository, holds the event's permission **at the moment of the cause**, and is subscribed. Subscribing without the permission is refused, as GitHub's page doesn't offer it [S10]. So is subscribing to an event outside the slice, by name: an App must not wait for something the twin will never send. This table is `orgdomain.WebhookEvents` in code, the one place it is kept.

| Webhook event | Permission [S1] | Notes |
| --- | --- | --- |
| `pull_request`, `pull_request_review`, `pull_request_review_comment`, `pull_request_review_thread` | Pull requests: read |  |
| `merge_group` | Merge queues: read (`merge_queues`) | An App's alone [S7]: no own webhook can subscribe |
| `issue_comment` | **Issues**: read, also for a comment on a pull request | [W8](#open-questions) |
| `commit_comment` | **Contents**: read |  |
| `issues` | Issues: read | A plain issue's alone |
| `sub_issues`, `issue_dependencies` | Issues: read | Each end of a link is told to its own issue's repository. An installation that can't read the other issue is [W182](#open-questions) |
| `label` | Metadata: read | The repository's labels; one put on an issue is `issues` |
| `milestone` | Issues: read **or** Pull requests: read | Likewise |
| `check_run`, `check_suite` | Checks: read | An App with Checks: **write** is subscribed automatically. `requested`, `rerequested` and `requested_action` need write, and go only to the App concerned |
| `workflow_job`, `workflow_run` | Actions: read | [Which are sent when](actions.md#webhooks) |
| `status` | Commit statuses: read |  |
| `deployment`, `deployment_status` | Deployments: read |  |
| `push`, `create`, `delete` | Contents: read |  |
| `release` | Contents: read | A draft's too |
| `fork` | Contents: read | Of the repository that was forked, not where the fork is |
| `repository`, `public`, `star`, `watch` | Metadata: read | One is `created` where the installation is on all of the organisation's repositories ([W120](#open-questions)). **No App and no repository's own webhook hears of one deleted**: GitHub's docs say so, so only an organisation's own does |
| `member`, `team_add` | Members: read (the organisation's) | About a repository: an installation that covers it, and the repository's own webhook and the organisation's |
| `organization`, `team`, `membership` | Members: read (the organisation's) | The organisation's, so every installation on it, **whatever repositories it covers**, and its own webhooks, but no repository's own webhook, which can't subscribe [S7]. One that names a repository the installation doesn't cover is [W150](#open-questions) |
| `org_block` | The organisation's Administration (`organization_administration`): read | Likewise |
| `branch_protection_rule` | Administration: read |  |
| `registry_package` | Packages: read | Of the package's [linked repository](packages.md#webhooks) |
| `package` | none | A repository's and an organisation's own webhooks alone [S1]: no App can subscribe. Of the same packages |
| `repository_ruleset` | Administration: read | It has the bypass actors, which reading a ruleset over REST needs write for ([R72](rulesets.md#open-questions)) |
| `installation`, `installation_repositories` | none | Every App, about itself; can't be subscribed to |
| `ping` | none | A new hook |

An installation event goes to its App whatever that subscribed to.

**A suspended installation gets nothing** but the `suspend` itself: "the app's access to the GitHub API or webhook events is blocked for that account" (GitHub's description of `apps/suspend-installation`). So nothing is owed, `withheld` or made up for later. What happens to the installation itself meanwhile is [W163](#open-questions). A repository's or an organisation's own webhooks don't notice. What suspension does to tokens is in [server](server.md#apps).

**A repository's own webhook** gets each event above that is about its repository (not the organisation's), if it is active and subscribed to the event or to `*`; it needs no permission, and whoever made it may be gone. Its exceptions are an App's alone: `installation`, `installation_repositories` and `merge_group`, and of the checks what only the App concerned is told ("repository and organization webhooks only receive payloads for the `created` and `completed` event types" [S1], and of a suite's only `completed`). `*` is of the events the twin sends, not GitHub's others.

**An organisation's own webhook** gets the same of every repository in the organisation, private and archived ones and those made later included, and besides them `repository` `deleted`. It gets the organisation's own events too: `organization`, `team`, `membership` and `org_block`.

**The order is fixed (twin)**: for each webhook event of a cause, first the Apps by their IDs, then the repository's own webhooks by theirs, then the organisation's by theirs. So each webhook gets a delivery of its own, with its own ID and one GUID between them. A [fault rule](#faults-and-disorder) that names an `app` matches no repository's or organisation's webhook; one that doesn't, matches all.

## Payloads

- **From the tick.** A payload is rendered in the tick of its cause, after the projection applied it, and frozen: a late delivery describes the past, as GitHub's advice to compare timestamps implies [S4]. What the event overwrote or removed (`changes.title.from`, a deleted comment, an uninstalled installation) is read **before** it is applied. A payload is rendered whole on one side or the other; one rendered after can carry values read before.
- **The same objects REST serves**, by the same code (`internal/github/rest/payloads.go`, `rest.NewPayloads`), as the installation reads them (`orgproj.Reader.InstallationCredential`: what its token would reach, no other installation of the same App), in API version `2022-11-28` ([W2](#open-questions)). So a payload's object equals a `GET` with the installation's token at that moment, apart from the fields the webhook schema adds or leaves out. That is a test, not only a description.
- **Envelope**: `action`, the event's own members, `repository`, `organization` (for a repository in one), `sender` (the event's actor, or for what a [merge queue](merge-queue.md#webhooks) makes of the event, its bot), `installation` (`id`, and `node_id` still in GitHub's legacy format [S12]). An event with nobody behind it on GitHub (the actor `twin`) is `withheld`.
- **A repository's or an organisation's own webhook** has the same payload without `installation`, read as the owner: the user, or the organisation's owner with the lowest ID ([W90](#open-questions)). So the two have the same body, but for a workflow run's pull requests into the organisation's other private repositories, and a run from another of them, which the organisation's is sent and the repository's has withheld (A24). So nothing is hidden from it, as an App's permissions hide things from an App. Where REST shows an App something else than a person (`permissions` in a pull request's repositories), it is the person's.
- **`installation` events** have the whole installation, as the App's JWT reads it, and no `repository`, `organization` or `requester`: in [S12] `requester` is there only when someone asked an owner to install the App. `installation_repositories` requires it, so there it is null.
- **`pull_request`** is `GET /pulls/{n}`'s whole object, for every action. `GET`'s `rebaseable` turns false a second after a close (recorded); the `closed` payload, of the close's own second, still has the old value. Where the webhook schemas and REST differ, W26: the six actions whose schema has eight of the repository's merge settings in the pull request itself have them there, from its base repository, and the others don't. With a [consistency setting](consistency.md) on, the pull request is what REST shows then, so a `synchronize` under `push_visibility_delay` still has the old head, beside the push's real `before` and `after` (twin).
- **Reviews, review comments and threads** have the pull request as REST's list does: no counts, no merge state. A comment is its own `GET`'s object. A **review** is too, except where the published samples and schemas have it otherwise (W29): `state` in lower case (`changes_requested`), a null `body` for none (REST's is an empty string), and `updated_at`, which only GraphQL has besides. A **thread** is its GraphQL node ID and its comments, oldest first; `updated_at` beside it is left out (W32).
- **`issue_comment`** has the issue as `GET /issues/{n}` answers it, a pull request's included, with `pull_request` in it to tell them apart. An issue that REST can't serve, as one a bot opened, is `withheld`.
- **A deleted comment's payload is of the moment before**: the comment as it was, and an issue that still counts it, as in the published samples (W30).
- **A check run** is its own `GET`'s object, but for two members: its `check_suite`, of which REST has only the ID, is the suite without `head_commit`, `latest_check_runs_count` and `check_runs_url`; and an `external_id` its App didn't give is an empty string, where REST's is null (W37). **A check suite** is its `GET`'s without `repository`, which is beside it. A fork's head has no branch and no pull request in the base repository, so a run there has a null `head_branch` and an empty `pull_requests` [S1].
- **`rerequested` is of the moment before**: the suite is still `completed`, with its conclusion, as in all four published samples (W34).
- **A push** has a shape of its own, which REST has nowhere: it is the schema's, and where the schema doesn't settle a value, the published samples' [S12] (W57).
  - `before` and `after` are the ref's commits, forty zeros for none. `forced` is that both are there and the old one isn't in the new one's history, whether or not the client forced it.
  - `commits` are those of REST's compare from `before` to `after`, oldest first; for a new ref, from the default branch's head, and with no history in common with it, every commit; for a deleted one, none. `head_commit` is the commit `after` names, null for a deletion.
  - `compare` is a github.com URL: `/compare/<12 digits>...<12 digits>`, with zeros for a deletion; `/compare/<name>` for a new ref based on the default branch; `/commit/<sha>` for one commit with no such base.
  - `added`, `removed` and `modified` are against the commit's first parent, a rename being one removed and one added. `distinct` is left out where the twin can't know it (W56).
  - `pusher` is the actor's login as `name`, an App's as `<slug>[bot]`. `base_ref` is left out (W50).
  - Its `repository` differs from every other payload's: `url` is github.com's, `created_at` and `pushed_at` are seconds since 1970, `owner` has a `name`, and there are `master_branch`, `stargazers` and, in an organisation, `organization`, its login.
- **A merge group** is its commit and its branch, what it is built on, and `head_commit`, as a check suite has its own. `base_sha` is the [group's parent](merge-queue.md#webhooks), which for one behind another isn't the base branch's tip.
- **A workflow run and a job** are their own `GET`'s objects, and a run has its `workflow` beside it. What they have of [other private repositories](actions.md#webhooks) isn't told to an own webhook.
- **A status** is REST's, with `name` (the repository's full name), the commit as REST lists it, and up to ten `branches` that have the commit in their history. Its times are written `2026-12-01T00:00:00+00:00` (W59).
- **A branch protection rule** is all 28 fields of the schema's `rule`, from the reading of [the rule](domain-branch-protection.md#the-rule) that REST and GraphQL are answered from.
  - `name` is its pattern and `id` GraphQL's `databaseId`. A **level** is `off`, `non_admins`, or `everyone` for a rule that includes admins; `allow_force_pushes` and `allow_deletions` are `everyone` when on, as what a rule allows it allows all who can push (W64).
  - The deployments' level is `off`, which is true: no rule here can have them. The merge queue's is [as strong as the others](merge-queue.md#webhooks). `ignore_approvals_from_contributors`, which neither API can set, is false, and the approving count is 1 where no pull request is required (W65). `authorized_actor_names` are the logins of the users who may push; a rule that lets a team or an App push is withheld (W65).
  - `changes` has each setting the edit changed of the eleven the schema names, with its old value. Including admins changes the level of all that is on, so they are there too. An edit that changes others only, as the number of approvals, the pattern, or whether conversations must be resolved, has **no `changes`** (W61): compare `rule` with the one before.
  - `deleted` has the rule as it was. Who may skip the pull request and which App a check is pinned to are nowhere in it.
- **A registry package** has a shape of its own: [packages](packages.md#webhooks) has its fields, and which are left out.
- **A repository's ruleset** is its own `GET`'s object, with the bypass actors whoever is told and without `current_user_can_bypass`; [rulesets](rulesets.md#webhooks) has its `changes`.
- **`issues`** has the issue as `GET /issues/{n}` answers it, `closed_by` included, which the schema lacks (W26). Beside it: the `label`, `assignee`, `milestone` or `type` put on or taken off, or an edit's `changes`, the old title and body of what really changed. One a bot opened is `withheld`, as REST can't serve it.
- **`sub_issues` and `issue_dependencies`** have both issues, each as its `GET /issues/{n}` just after, summaries included, whichever way the link changed ([W184](#open-questions)), and each one's ID beside it.
  - The action says whose repository is the envelope's `repository`: the parent's for `sub_issue_added`, the sub-issue's for `parent_issue_added`, the blocking issue's for `blocking_added`, the blocked one's for `blocked_by_added`, and so for `removed`. That follows from the schemas, each of which has besides the repository of the other issue alone: `sub_issue_repo`, `parent_issue_repo`, `blocked_issue_repo`, `blocking_issue_repo`.
  - That repository is there for a link within one repository too ([W185](#open-questions)), in the shape of the `repository` in the envelope but for `custom_properties`, which its schema lacks.
- **A label and a milestone** are their own `GET`'s objects, and `changes` has the old value of each field that differs, `due_on` as REST writes it (W85).
- **What happens to a repository** says little beside the `repository` of the envelope, which is as it is just after.
  - `repository`'s `edited` has in `changes` the old value of each of the four fields its description names: `default_branch`, `description` and `homepage` (null for none, as over REST) and `topics`, in name order.
  - `create` and `delete` have the branch's or tag's short name as `ref`, as in the published samples [S12] (from memory, as they aren't pinned: to be read again), its `ref_type`, and `pusher_type` `user` ([W121](#open-questions)). `create` has the default branch as `master_branch`, and the repository's `description`.
  - `fork` has the new repository as `forkee`, in the shape of the `repository` beside it ([W117](#open-questions)).
  - `star` has `starred_at`, null for one taken back.
- **An organisation's people.** The event names whom or what it is about, beside `organization`, with a `repository` only where one is given or taken.
  - A **user** (`member`, `blocked_user`, `user`) is as REST has one inside another object.
  - A **team** is its `GET`'s object, `parent` included, without its counts, times and `organization`. So its `permission` is its default one, whatever it may do on the repository beside it ([W149](#open-questions)). `edited` has in `changes` the old name, description, privacy or notification setting of what differs; for another permission on a repository, `changes.repository.permissions.from`, the `admin`, `push` and `pull` it had ([W152](#open-questions)).
  - `member_invited` has the `invitation` as the owner's list of them has it, and the invited `user`, left out for an address ([W151](#open-questions)). `member_added` has the `membership` as its `GET`, without the organisation that is beside it.
  - `member`'s `added` says what the invitation gave: `permission.to` in the old three words (`write` for maintain, `read` for triage, documented) and `role_name.to` in full. `edited` has the permission before and after ([W141](#open-questions)).
- **`deleted`**, for the repository, the issue, the label, the milestone and the team, has the thing as it was just before, as a comment's.
- **`ping`** of a repository's own webhook has the `hook` as its `GET` does, with `repository`, `organization` and `sender`; an organisation's likewise, without `repository`; an App's has only the `hook`. Its `zen` is GitHub's random choice, and here follows from the sequence: a payload draws nothing at random.
- **Checked against GitHub's schemas.** The pinned descriptions have every webhook, under `x-webhooks`, not 3.1's `webhooks`; the bodies are the same as the 3.1 descriptions' at that commit, so there is no new pin. `mise run gen` trims those of the events served into a committed file, and every payload any test renders is validated ([how](#adding-an-event)). A field the schema has and the twin leaves out, optional or required, is in one list, [`omitted.txt`](../internal/webhook/webhooktest/omitted.txt), with its reason. Where the schema contradicts what REST is recorded to send for the same object, a field it doesn't have or a null it doesn't allow, the payload follows REST, and [`corrected.txt`](../internal/webhook/webhooktest/corrected.txt) says so. So does a value missing from a list of values that the description's own schema of the same object doesn't have.
- **Can't be rendered** (an App with no homepage in a check run, say): `withheld`, with the reason. Any other failure to render breaks the twin, as a failed tick does.

## Events

**Every event type in the log has a row** in the catalogue: the deliveries it makes, `withheld` with a reason, or none. A test fails for a type without one, as for the [`updatedAt` rules](projection.md). So a cause GitHub announces and the twin doesn't is seen, not lost.

| Webhook event | Actions served | Cause |
| --- | --- | --- |
| `pull_request` (built) | `opened`, `closed`, `reopened`, `ready_for_review`, `converted_to_draft` | The `pr_*` event. A merge is `closed` with `merged: true`, and so is [one that another event makes](domain-pull-requests.md#merged-another-way), sent by who caused that. One reopened with another head is also [W22](#open-questions) |
|  | `edited` (`changes`) | A `pr_edited`: the old title, body, or base branch and commit, of what really changed. A first body is [W21](#open-questions), an automatic retarget [W7](#open-questions) |
|  | `synchronize` (`before`, `after`) | Each open pull request whose head commit the event moved, whatever the event and whichever repository the head is in: the projection's open pull requests are compared before and after. A renamed branch is [W23](#open-questions), a deleted head [W24](#open-questions) |
|  | `review_requested`, `review_request_removed` | One per reviewer or team, and one per [code owner](domain-branch-protection.md#codeowners) that the event asks, after its `opened`, `ready_for_review`, `synchronize`, `edited` or `reopened` ([W70](#open-questions)). A team the installation can't see is [W27](#open-questions), a request that a review ends [W28](#open-questions) |
|  | `auto_merge_enabled`, `auto_merge_disabled` (`reason`) | [Auto-merge](domain-pull-requests.md#auto-merge) enabled, or disabled by someone ([W71](#open-questions)). A disabling GitHub does itself (a push, a close, a draft) is `withheld` ([W72](#open-questions)), as is one by its adding to a [merge queue](merge-queue.md#open-questions) (Q83). The merge it makes is a `closed` like any other, sent by who enabled it |
|  | `labeled`, `unlabeled` | One per label on a pull request. A label deleted from the repository is [W25](#open-questions) |
|  | `assigned`, `unassigned` (`assignee`) | One per person, as the schema has room for one. These, the milestone's and the lock's are on a pull request alone: a plain issue's send no `pull_request` |
|  | `milestoned`, `demilestoned` (`milestone`) | A pull request put in a milestone or taken out of it, with the milestone as it is just after ([W101](#open-questions)). From one milestone straight to another is `milestoned`, and a `demilestoned` that is `withheld` ([W100](#open-questions)); a milestone deleted is [W25](#open-questions) |
|  | `locked`, `unlocked` | The conversation, with the reason in the pull request's `active_lock_reason`. Locking what is locked changes nothing, and sends nothing |
|  | `enqueued`, `dequeued` (`reason`) | `pr_enqueued`, and each pull request that an event has leave its [merge queue](merge-queue.md#webhooks), whatever the event |
| `merge_group` (built) | `checks_requested`, `destroyed` (`reason`) | Each group that an event has a [merge queue](merge-queue.md#webhooks) build or destroy, whatever the event: the queues are compared before and after |
| `pull_request_review` (built) | `submitted` | `review_submitted`: a pending review is silent until then. A reply in a thread, or a comment made alone, is a review of its own (W33) |
|  | `edited` (`changes`) | `review_edited`. A first body is [W21](#open-questions), the same text again [W31](#open-questions) |
|  | `dismissed` | `review_dismissed`. An approval a moved head dismisses is [W5](#open-questions) |
| `pull_request_review_comment` (built) | `created` | One per comment, in the order they were made, when its review is submitted, replies too |
|  | `edited` (`changes`), `deleted` | Its own event. The same text again is [W31](#open-questions). A review that a deletion empties goes without a word: GitHub has no action for it |
| `pull_request_review_thread` (built) | `resolved`, `unresolved` | Its own event |
| `issue_comment` (built) | `created`, `edited` (`changes`), `deleted` | Its own event, on issues and pull requests. The same text again is [W31](#open-questions) |
| `commit_comment` (built) | `created` | A [commit comment](domain-git.md#commit-comments) made. GitHub's event has no other action, so an edit and a deletion send nothing |
| `issues` (built) | `opened`, `reopened`, `closed`, `deleted`, `locked`, `unlocked`, `pinned`, `unpinned` | The [`issue_*` event](domain-issues.md#causes) on a plain issue. On a pull request, a facet's is `pull_request`'s alone: GitHub's docs give each event its own actions of the same names. What an issue is opened with is [W80](#open-questions) |
|  | `edited` (`changes`) | An `issue_edited`: of what really changed. A first body is [W21](#open-questions) |
|  | `labeled`, `unlabeled`, `assigned`, `unassigned` | One per label or assignee. A label deleted from the repository is [W25](#open-questions), an assignee removed as its collaborator, or blocked, [W205](#open-questions) |
|  | `milestoned`, `demilestoned`, `typed`, `untyped` | Put on an issue with none, or taken off, the milestone as it is just after ([W101](#open-questions)). One in place of another is [W81](#open-questions), a milestone deleted [W25](#open-questions), a type deleted [W87](#open-questions) |
|  | `withheld` | `transferred`, and `opened` where it goes [W82](#open-questions). `status_changed`, for another reason [W83](#open-questions) and for each change of state, first assignee and last one gone [W84](#open-questions). `closed` by a merge [W88](#open-questions) |
| `sub_issues` (built) | `sub_issue_added`, `parent_issue_added` | `sub_issue_added`: one of each, to the parent's repository and to the sub-issue's. For a sub-issue that had another parent, its leaving that one is [W180](#open-questions) |
|  | `sub_issue_removed`, `parent_issue_removed` | `sub_issue_removed`, the same way. One that goes with an issue deleted or transferred, or with a repository, is [W181](#open-questions). Another place in the parent's list sends nothing: GitHub has no action for it |
| `issue_dependencies` (built) | `blocking_added`, `blocked_by_added`, `blocking_removed`, `blocked_by_removed` | `blocked_by_added` and `blocked_by_removed`: one of each, to the blocking issue's repository and to the blocked one's. One lost is [W181](#open-questions), one in a user's repository [W183](#open-questions) |
| `label` (built) | `created`, `edited` (`changes`), `deleted` | [Its own events](domain-issues.md#labels-and-milestones), one an issue's write makes on the way too. A first description is [W85](#open-questions), a new repository's labels [W86](#open-questions) |
| `milestone` (built) | `created`, `edited` (`changes`), `closed`, `opened`, `deleted` | [Its own events](domain-issues.md#labels-and-milestones). A change that edits and closes is both ([W89](#open-questions)). A first description or due date is [W85](#open-questions) |
| `check_run` (built) | `created` | `check_run_created`, to every App with Checks: read, whoever's the run is, GitHub Actions' too |
|  | `completed` | An update that completes it, to the same. A run created complete sends both ([W6](#open-questions)), as a skipped job's does; one completed again is `withheld`, [W35](#open-questions). An update that only starts a run or reports output sends nothing: GitHub has no action for it |
|  | `rerequested` | `check_run_rerequested`, to its App |
|  | `requested_action` (`requested_action.identifier`) | `check_run_action_requested`, to its App: a button on github.com and no API, so a [seed or `/_twin/events`](domain-checks.md#causes) presses it |
| `check_suite` (built) | `requested` | A push that made the App's suite, to that App. One the App made itself is [W13](#open-questions), a branch the twin makes no suite for, a merge group's among them, [W36](#open-questions) |
|  | `completed` | The run event after which the derived status becomes `completed`, to every App with Checks: read. One that was so already is [W35](#open-questions) |
|  | `rerequested` | `check_suite_rerequested`, to its App |
| `workflow_dispatch` (built) | (no action) | `workflow_dispatched`, to Apps alone ([its members](actions.md#webhooks-of-a-dispatch)) |
| `repository_dispatch` (built) | the caller's `event_type` | `repository_dispatched`, to Apps alone |
| `workflow_job` (built) | `queued`, `in_progress`, `completed` | A [GitHub Actions job](actions.md#webhooks) queued, skipped or cancelled (`check_run_created`), and a runner's report that starts or ends it, or the end that [a cancel or the clock](actions.md#cancelling) makes (`check_run_updated`). Sent by who triggered the run. One started and ended by one report has its `in_progress` `withheld` |
| `workflow_run` (built) | `requested`, `in_progress`, `completed` | `workflow_run_requested`, the start of the first of its jobs, and the event that ends its last, each once. `workflow_run_cancel_requested` is silent: the jobs it ends tell of it. One that waits for its [concurrency group](actions.md#concurrency) is requested as `pending` |
| `status` (built) | (no action) | `status_posted`, whoever posted it and whatever the state |
| `deployment` (built) | `created` | `deployment_created`. A [deletion](domain-deployments.md#webhooks) has no event |
| `deployment_status` (built) | `created` | `deployment_status_created`, whatever the state, and the `inactive` ones [a success brings on](domain-deployments.md#inactive-deployments) |
| `deployment_review` (withheld) | `approved`, `rejected` | `deployments_reviewed`. Withheld by name: [what two of its members are isn't known](domain-deployments.md#with-a-protection). `requested` isn't sent |
| `push` (built) | (no action) | One per branch and tag that the event moved, made or deleted, whatever the event: the repository's refs are compared before and after. `prdomain.MovesRefs` says which types can, and a test holds it to what happens |
|  | (no action) | A repository made from a template: its default branch [S1]. Its other branches, a fork, and a repository made with a first commit are [W55](#open-questions) |
|  | (no action) | Refs a git push had together (`together` on [its events](git.md#pushes)): over three tags, none for its tags; over 5000 branches, none at all [S1]. Over a cap by GraphQL's `updateRefs` is [W58](#open-questions) |
|  | `withheld` | An annotated tag [W52](#open-questions), a ref that is neither branch nor tag [W53](#open-questions), a renamed branch [W54](#open-questions), a new ref with commits another ref had [W51](#open-questions), a move between unrelated histories [W60](#open-questions) |
|  | (no action) | `repository_webhook_tested`: the latest push again, to that webhook alone, or `withheld` ([W94, W200 to W202](#open-questions)) |
| `installation` (built) | `created`, `deleted` | `app_installed`, `app_uninstalled`. `repositories` is every one it covers, for a selection of all too |
|  | `new_permissions_accepted` | An `app_installation_changed` that adds a permission or raises one. One that only takes some away is [W17](#open-questions) |
|  | `suspend`, `unsuspend` | `app_installation_suspended`, `app_installation_unsuspended`, whichever side made them. The installation is as it is after it, so `suspended_at` and `suspended_by` are there in the first and null in the second |
| `installation_repositories` (built) | `added`, `removed` | An `app_installation_changed`, by the repositories covered before and after: a notice for each that isn't empty. A change of the selection that adds none is [W18](#open-questions); a repository made or deleted is [W19](#open-questions) |
| `ping` (built) | (no action) | An App registered with an active hook. A repository's or an organisation's own webhook, when it is created or when someone asks: an inactive one is [W95](#open-questions) |
| `branch_protection_rule` (built) | `created`, `edited` (`changes`), `deleted` | [Its own events](domain-branch-protection.md#causes), whichever way they came, one for each write (W67). An edit that changes nothing the payload shows is [W62](#open-questions) |
|  | `withheld` | A branch renamed with its rule [W63](#open-questions), a rule that lets only some force push [W64](#open-questions) or that lets a team or an App push [W65](#open-questions) |
| `registry_package` (built) | `published` | `container_manifest_pushed` that makes a version: each platform's manifest, then the index. `npm_version_published`. A dist-tag set or removed sends nothing [K17](packages.md#open-questions) |
|  | `withheld` | The same push again [K6](packages.md#open-questions), a tag put on a version that was there [K17](packages.md#open-questions), a package linked to nothing [K17](packages.md#open-questions), or one that is private and doesn't inherit [K5](packages.md#open-questions) |
| `package` (built) | as `registry_package` | The same causes, for own webhooks. One subscribed to `*` gets both |
| `repository_ruleset` (built) | `created`, `edited` (`changes`), `deleted` | [Its own events](rulesets.md#causes), one for each. An edit that `changes` has no place for, as one of the bypass actors alone, is [R19](rulesets.md#open-questions) |
| `repository` (built) | `created` | `repo_created` and `repo_generated`. A fork is [W113](#open-questions) |
|  | `archived`, `unarchived`, `publicized`, `privatized` | [Its own events](domain.md) |
|  | `deleted` | `repo_deleted`, to the organisation's own webhooks alone |
|  | `edited` (`changes`) | `repo_settings_changed` and `repo_topics_replaced`, when the default branch, description, homepage or topics changed: GitHub's docs name those four, so another setting sends nothing. The first topics are [W114](#open-questions), the default branch renamed [W115](#open-questions) |
| `public` (built) | (no action) | A private repository made public, after its `publicized` |
| `fork` (built) | (no action) | `repo_forked`. One the installation can't read is [W116](#open-questions) |
| `create`, `delete` (built) | (no action) | One per branch and tag that the event made or deleted, whatever the event, by the comparison `push` makes; an annotated tag as any other, and no other ref. A git push of over three tags sends none for its tags; other caps are [W112](#open-questions). A repository deleted sends none for its refs |
|  | `withheld` | A renamed branch, one of each [W110](#open-questions), a new repository's first branches [W111](#open-questions), a merge group's [Q70](merge-queue.md#open-questions) |
| `release` (built) | `created`, `published`, `released`, `prereleased`, `edited` (`changes`), `deleted` | [A release's events](domain-releases.md#webhooks), after the `push` and the `create` of the tag it made. `unpublished` has no cause here. A first name or body is [RL20](domain-releases.md#open-questions) |
| `star` (built) | `created`, `deleted` | `repo_starred`, `repo_unstarred`. A star that goes with its user's access, or as the repository goes private, is [W118](#open-questions) |
| `watch` (built) | `started` | `repo_starred`: **it means a star**, whatever its name [S16]. Subscribing to the repository is [W119](#open-questions) |
| `organization` (built) | `member_invited`, `member_added` | `member_invited`, a user or an address, and `invitation_accepted` |
|  | `withheld` | `member_removed`: a member removed, leaving, or made an outside collaborator [W143](#open-questions). An invitation cancelled or declined, and another role, send nothing: GitHub has no action for them ([W144](#open-questions)) |
| `team` (built) | `created`, `deleted` | `team_created`, `team_deleted`. Its child teams, deleted with it, are [W148](#open-questions) |
|  | `edited` (`changes`) | `team_changed`: the name, description, privacy or notification setting. A first description is [W85](#open-questions), another parent alone [W147](#open-questions), another default permission alone [W206](#open-questions). Also a team given another permission on a repository it has ([W152](#open-questions)) |
|  | `added_to_repository`, `removed_from_repository` | `team_repo_added`, `teams_repo_granted` (one per team that is new there) and `team_repo_removed`. One the team is made with is [W146](#open-questions) |
| `membership` (built) | `added`, `removed` | `team_member_added`, unless it only changes the role, and `team_member_removed`. A place in a team that comes or goes with something else, its creator's included, is [W145](#open-questions) |
| `team_add` (built) | (no action) | As `team`'s `added_to_repository`, for the repository |
| `member` (built) | `added` | `collaborator_invitation_accepted`. Access given without an invitation, as a member of the organisation is given it, is [W140](#open-questions) |
|  | `edited` (`changes`) | `collaborator_permission_changed`, between read, write and admin. To or from triage or maintain is [W141](#open-questions) |
|  | `removed` | `collaborator_removed`. An outside collaborator removed from every repository, or a user blocked (and the user who blocks them, from theirs), is [W142](#open-questions) |
| `org_block` (built) | `blocked`, `unblocked` | `user_blocked` and `user_unblocked` by an organisation. A user's own blocks send nothing |

**One cause, several deliveries.** Fixed order (twin), one GitHub allows since it promises none: that of the list `families` in `catalogue.go`: the App's own events, `push`, then `pull_request` by number, `merge_group`, `pull_request_review`, `pull_request_review_comment`, `pull_request_review_thread`, `issues`, `sub_issues`, `issue_dependencies`, `issue_comment`, `label`, `milestone`, `workflow_dispatch`, `repository_dispatch`, `workflow_job`, `check_run`, `check_suite`, `workflow_run`, `status`, `branch_protection_rule`, `registry_package`, `package`, `repository_ruleset`, `repository`, `public`, `fork`, `create`, `delete`, `star`, `watch`, `organization`, `team`, `membership`, `team_add`, `member`, `org_block`; within each, notices in the order the rule owes them (a link's parent or blocking issue first, as [the timelines](domain-issues.md#events-and-the-timeline) have it), then [webhooks](#who-gets-a-delivery).

**Later**, `withheld` by name where the App has the event: `pull_request`'s `stacked` (not modelled); `issues`' `field_added` and `field_removed`, and `label`'s `archived` and `unarchived`, which no event causes here (neither is modelled); `issue_comment`'s `pinned` and `unpinned`; `repository`'s `renamed` and `transferred`, and `organization`'s `renamed` and `deleted`, which no event causes here; `registry_package`'s and `package`'s `updated`, as nothing says what causes it ([K17](packages.md#open-questions)). Every other webhook event can't be subscribed to yet.

### Adding an event

An event type in the log needs a row whether or not GitHub announces it. Its row in the [event type table](event-log.md#adding-an-event-type) says which: `family` if it does, with the type in the family of each webhook event it can cause, with a rule; `silent:` and the reason if not. Without either `twin.New` fails, naming it.

To build a webhook event's payloads, a card touches only that event's own files and one line in each list:

1. **`internal/webhook/family_<event>.go`**: the event's family, with a rule per event type. `after` runs its function once the event is applied, `before` runs it on the old world and may return a function to run on the new. Either calls `t.Owe` with a `Notice`: the action, to whom (`Repository`, narrowed by `Only`, `Writing` and `OrgHooks`; `Owner`, for what is an organisation's, with `Beside` for a repository it names; `Installation`; `Hook`), and `About`, a type of the family's with IDs and old values. What no document settles is a `Notice` with `Withheld`, naming its open question (`withheld` is the rule for a type that only ever is). Rules read through `t.Orgs` and `t.Pulls`, and never the clock: `t.Event.At` is now.
2. **`internal/github/rest/payload_<event>.go`**: a `payloadBuilder` that returns the event's own members from `About`, with REST's own functions, and its line in `payloadBuilders` (`payloads.go`). The envelope is added around it: an `Owner` notice's has the `organization`, and a `repository` only `Beside` it. `x.notImplemented(what)` withholds the delivery with that reason.
3. **`internal/webhook/webhooktest/events.txt`**: a line per action; then `mise run gen`, which adds their schemas to `schemas.json`.
4. **`internal/webhook/webhooktest/omitted.txt`**: run a test that renders one, and it names each field that is missing, unknown or of the wrong type. Render it, or list it with the reason: by its path in the nearest named schema, or `*.user.email` for one at any depth, as the actions with a schema written out in full need, or `app.permissions.*` for every member of an object. Only a recording of the same object over REST puts a field in `corrected.txt`, and only the description contradicting itself a value (`value:…`).

A test that makes a twin gives it `webhooktest.Checked(t, rest.NewPayloads(origin))`, which validates everything it renders; one that uses `NewPayloads` alone fails a test. In `internal/server`, `serveEvents` does so.

A new webhook event also needs its row in `orgdomain.WebhookEvents`, and its family's line in `families`.

## Open questions

Each does what the last column says until a [capture](../tasks/backlog/capture-app-webhooks.md) settles it.

|  | Question | Until then |
| --- | --- | --- |
| W1 | What is `X-GitHub-Hook-Installation-Target-Type` for an App? [GitHub's own docs issue](https://github.com/github/docs/issues/41739) asks it | The header is left out |
| W2 | Which API version's shapes does a hook's payload have? The schemas differ (`merge_commit_sha`, `assignee`) and neither says | `2022-11-28`, the API's default |
| W3 | What are `status_code` and the exact `status` of a timed-out delivery? And is 502 right for a failed connection? | A timeout: the [deliveries API](#the-deliveries-api) answers 501 naming this for that delivery and for a page that has it. The control plane shows it, and redelivering it works |
| W4 | Is a 3xx a success (the `status` filter says 200–399, the advice says 2xx)? Is it followed? | Not followed. The attempt is recorded; the deliveries API refuses it as for W3 |
| W5 | Does a push that dismisses a stale approval send `pull_request_review` `dismissed`? With which `sender`? | `withheld` |
| W6 | Does a run created already complete send `completed` as well as `created`? The schema's words for the first are "A check run was completed, and a conclusion is available" | Yes, after it |
| W7 | What does the automatic retarget after a base branch's deletion send (`edited`)? | `withheld` |
| W8 | Does an App with Pull requests and not Issues get `issue_comment` for a pull request? | As documented: it needs Issues, and can't subscribe without |
| W9 | Is `ping` sent again when a hook's URL changes or it is reactivated? The schema says only when an App is registered | `withheld` |
| W10 | What answers a redelivery of a delivery over 3 days old, or of one whose hook has since changed? | 501, by name |
| W11 | How long until a delivery normally comes, and in what order do a push's events come? | At once, in the order above |
| W12 | Does an App get deliveries for what it did itself? | Yes, with its bot as `sender` |
| W13 | Does a suite an App makes itself, by asking or by its first run, send it `requested`? Only a push's is documented | `withheld` |
| W14 | Is a check run that goes stale after 14 days announced? No event causes it here, and a job of GitHub Actions' [never does](actions.md#what-the-clock-does) | Nothing is sent, and nothing shows it |
| W15 | What do `GET` and `PATCH /app/hook/config` answer for an App with no webhook? And a `PATCH` with no field, a `content_type`, `insecure_ssl` or URL GitHub doesn't take, an empty secret, or the mask as the secret? | 501, by name, changing nothing |
| W16 | Does `events` list the automatic `check_run` and `check_suite`? For an App with no webhook too? (The recorded App has Checks: read and an empty list, so it settles neither) | Listed with a webhook, and not without one |
| W17 | What does an installation that only loses permissions send? | `withheld` |
| W18 | What does a change of the repository selection that adds no repository send? The schema says `repositories_removed` is empty when it goes from all to selected, and not which action comes | `withheld` |
| W19 | Is a repository made, forked or deleted under an installation announced by `installation_repositories`? | `withheld` |
| W20 | What are `status` and `status_code` when the consumer hangs up without an HTTP response, or the connection fails in a way [S4] doesn't list? | The attempt is recorded with neither, and the control plane names this. The deliveries API refuses it as for W3 |
| W21 | What is `changes.body.from` when a pull request, an issue or a review had no body: null, which the schema doesn't allow, or an empty string? | `withheld`, the whole `edited` |
| W22 | Does reopening a pull request whose branch moved while it was closed send `synchronize` as well as `reopened`? | `reopened` is sent, `synchronize` is `withheld` |
| W23 | What does renaming the base or the head branch of an open pull request send? GitHub's docs ("Renaming a branch", read 2026-12-23) say it closes one whose head is renamed; the twin moves both names and closes nothing | `withheld`: `edited` for a base, no action named for a head |
| W24 | GitHub closes an open pull request whose head branch is deleted, and the twin leaves it open. Is the event `closed`, and does anything else come? | `closed` is `withheld` |
| W25 | Does deleting a label or a milestone send `unlabeled` or `demilestoned` for each pull request or issue that had it? | `withheld`, for each, open or not |
| W26 | Where a payload's pull request and REST's differ, which is right? The schema puts eight merge settings in the pull request itself, where no published sample [S12] has them; one sample has some on `base.repo`, where REST has none; some actions' labels, teams and repositories lack fields REST always sends, as do reviews and their comments (Copilot's) and issues (`closed_by`, `issue_field_values`, `status`, `pinned_comment`) | The eight are sent as the schema has them. The rest is as over REST |
| W27 | What does a review request of a team have for an App without Members: read? The twin's REST shows it no team, and GraphQL a [null reviewer and an error](domain-pull-requests.md#a-teams-request). Do REST's issue events and timeline leave such an event out, or show it without its team? | `withheld`; the two lists are refused by name |
| W28 | Does submitting a review, which ends its author's request, send `review_request_removed`? | Nothing is sent, and nothing shows it |
| W29 | Is a review's `state` in lower case, its `body` null when it has none, and its `updated_at` GraphQL's? All four published samples have the first two [S12], the schema names `dismissed`'s states in lower case, and GitHub's docs compare `state` with `approved` [S13]. Nothing but the schema has the third | Yes to each |
| W30 | Which moment is a payload's issue of? In the published samples [S12] of one comment's life `comments` is 0 as it is `created` (2 in one sample), and 1 as it is `edited` and `deleted`: before each, or late | `created` and `edited`: just after, as a `GET` then. `deleted`: just before |
| W31 | Is an edit that leaves a comment's or a review's text as it was announced? | `withheld` |
| W32 | What is `updated_at`, beside `thread`? Neither the docs nor the schema says whose time it is, and no sample has it | Left out |
| W33 | Does a reply in a thread, or a comment made alone, send `pull_request_review` `submitted` as well as `created`? Both APIs show a review for it, and users report the workflow trigger of the same name [S14]; the docs don't say | Both are sent, `submitted` first |
| W34 | Which moment is a `rerequested` payload's suite of? GitHub's docs say a rerequest resets the suite to `queued` with no conclusion, and all four published samples [S12] have it `completed`, with one | Just before the reset |
| W35 | Is `completed` sent again when a completed run is given a conclusion again, or when a run completes in a suite that stays `completed`? | `withheld`, for the run and for the suite |
| W36 | Does a branch made or moved by the refs API, by a revert, or by a merge queue for a group, make a suite for its commit, and send `requested`? The docs speak of code being pushed. The twin makes none | `withheld`, for each App that a push would have made one for |
| W37 | What is a run's `external_id` when its App gave none? The schema allows no null, and every published sample [S12] has an empty string; REST's is null | An empty string |
| W38 | What is a `cursor` of the deliveries list, and what is in its `Link`? The description says that the cursor is the page's first delivery and that there are a next and a previous one. What answers a cursor GitHub didn't give, or another `status`? | The delivery's ID. `next` and `prev`, where there is such a page; a `prev` near the start is the newest page, whole. The rest is a 501, by name |
| W39 | What do the deliveries API's `GET` and redelivery answer for a delivery that hasn't been sent, and `GET` for one over 3 days old? | 501, by name; a `past` delivery can be redelivered |
| W40 | What are a delivery's `response.headers` and `payload` when nothing answered? The schema allows null for each. And `payload`, for an empty body, one over the twin's 1 MiB, one broken off, or one that isn't text? | Null for both; an empty string for an empty body. The rest is a 501, by name |
| W41 | Does GitHub ever send a delivery twice unasked, or lose one? What does the deliveries list show of it then? | Only a [fault rule](#faults-and-disorder) does. One repeated is listed as a delivery of its own, with the same GUID; one lost isn't there |
| W50 | When is a push's `base_ref` another branch, and which? The schema has no description, and every published sample has null | Left out |
| W51 | A new branch or tag at commits that another ref had already, and the default branch hadn't: are they its `commits`? The pages don't settle it: "Pushed commits are all commits that are included in the compare", which for a new ref "directly based on the default branch" is with that one, and "otherwise … shows all commits until the after commit", from no commit it names (D). `distinct` hints that they are. And what is `compare` for several commits with no history in common with the default branch? | The first is `withheld`, and `create` tells of the branch all the same; the second's `compare` is left out |
| W52 | For an annotated tag, are `before` and `after` the tag's own object or the commit it names? | `withheld` |
| W53 | Is a ref that is neither a branch nor a tag (`refs/notes/x`) announced? | `withheld` |
| W54 | What does a renamed branch send: a push that deletes and one that makes, or none? | One `withheld` |
| W55 | Is a push sent for a fork's branches, the first commit of a repository made with one, or a template's branches beyond the default one? | `withheld`, one for all of them |
| W56 | What is `distinct` for a commit that the repository had and no ref reached, or that came by another ref of the same push? And for the `head_commit` of a ref made at a known commit: a published sample has true, the description says false | Left out. It is true for a commit new with the event, or made over the Git Data API and not reached before; false for one a ref reached before |
| W57 | Are the shapes of the published samples, some years old, still right: the push's own `repository`, the commit's github.com `url` (the description says the API's), its `timestamp` in UTC (git has the committer's zone), `username` only for a known email? Which address is `pusher.email` and the owner's? What are the file lists of a merge and of a rename? | As [the payload](#payloads) says; the emails are left out |
| W58 | Over 2048 commits in a push, or 3000 files in a commit, which are listed? Do the caps on refs count those of one `updateRefs`? | `withheld` |
| W59 | Are a status's `branches` the default one first and then by name, and which ten when there are more? Is `updated_at` ever another time than `created_at`? | The default one, then by name, the first ten; the same time |
| W60 | What are `commits` for a ref forced onto a history with nothing in common with the old one? The twin's compare refuses the two as well | `withheld` |
| W61 | What does a rule's `changes` say of a setting the schema doesn't name there: the number of approvals, stale approvals, code owners, conversations, signatures, force pushes, deletions, up to date, the pattern? One published sample [S12] has all of them but the last two, and the deployments' level, but its old values contradict its own `rule`, so it looks put together by hand | Only the eleven the schema names. Without one of those, `changes` is left out |
| W62 | Is an edit announced when nothing the payload's rule shows changes: who may skip the pull request, the App a check is pinned to, the parameters of a merge queue, or the same rule again? | `withheld` |
| W63 | Does renaming a branch, which takes its exact-name rule along, send `edited`? | `withheld` |
| W64 | Is every level `everyone` once a rule includes admins? The schema says so of the lock, and the samples [S12], none of which includes admins, have `non_admins`. What are the levels of force pushes and deletions when allowed, and of force pushes allowed only to some? | Yes. `everyone`, as REST's description allows them to "anyone with write access". Only to some: `withheld` |
| W65 | What fills the fields no setting of either API gives? `ignore_approvals_from_contributors`; the approving count of a rule that requires no pull request, once it did (the samples [S12] have false, and 1); `create_protected`, taken to be `block_creations`; and what a team or an App is called in `authorized_actor_names` (the samples have a user's login) | As the samples: users' logins. A rule that lets a team or an App push, or did before the edit, is `withheld` |
| W66 | Whose time zone are a rule's times in? The samples [S12] have milliseconds and an offset, `-04:00`, where REST has UTC | Milliseconds, in the sender's zone, as an [invitation's `created_at`](rest-organisation.md) is in its reader's |
| W67 | Is one write one event? In the samples [S12] a rule made on GitHub's page and an edit of it have the same second, as if the page saved it twice | One each |
| W70 | When an opening, a push, a new base or a reopening asks code owners, does each get a `review_requested`, sent by whoever caused it, and does `opened`, `synchronize`, `edited` or `reopened` come first and list them already? GitHub's docs say when owners are asked, and that the action is a review being requested, not how the two meet | Yes to each: the payloads are the pull request as it is after its cause |
| W71 | What is `reason` in `auto_merge_disabled`, which the schema requires, and in `auto_merge_enabled`, where it is optional? No sample of either was found | Disabled: the words of the timeline event's `reason` (inferred). Enabled: left out |
| W72 | Who is the `sender` when GitHub disables auto-merge itself, because of a push, a close or a draft: whoever did that, or who enabled it, as the [timeline](domain-pull-requests.md#auto-merge) has it? And does it come before or after the cause's own delivery? | `withheld`, naming it |
| W80 | Does an issue opened with labels, assignees, a milestone or a type send `labeled`, `assigned`, `milestoned` and `typed` as well as `opened`? | `opened` is sent, with all of them on the issue; each of the others is `withheld`, one for each label and assignee |
| W81 | Does an issue moved from one milestone to another send `demilestoned` as well as `milestoned`? Does another type in place of one send `typed`, `untyped` or both? | `milestoned` is sent, after a `demilestoned` that is `withheld`, as for a pull request (W100). For a type, one `withheld` without an action |
| W82 | What is told of a transfer? The schema gives `transferred` a `new_issue` and `new_repository`, and `opened` an `old_issue`, which may be null, and an `old_repository`. Which moment is each half of, and what does an App see that reads only one of the two repositories? | `transferred` in the one and `opened` in the other are `withheld` |
| W83 | What does giving a closed issue another reason send? The schema of `status_changed` has a change of the reason alone among its `changes` | One `status_changed`, `withheld` |
| W84 | Is `status_changed` sent when the status follows something else: a close, a reopening, the first assignee? The docs say only that a change of status that closes or reopens an issue sends that action too. The statuses are in public preview, and which change moves an open issue's is [believed](domain-issues.md#rest) | `withheld`, beside the action that is sent, or `withheld` itself (W205) |
| W85 | What does `changes` say of a label's, a milestone's or a team's description, or a milestone's due date, when there was none? The schema allows no null. And is a `due_on` there written as REST's? | `withheld`, the whole `edited`. Yes |
| W86 | Does a new repository send `label` `created` for its ten default labels? | One `withheld` for all of them |
| W87 | Does deleting an organisation's issue type send `untyped` for each issue that had it? | `withheld`, for each |
| W88 | GitHub closes an issue when a pull request whose body says it closes it is merged into the default branch, and when a commit that says so gets there. The twin leaves it open. Is it `closed` by whoever merged, and does it come after the pull request's? | For a merge, `closed` is `withheld` for each open issue [linked](graphql-pull-requests.md). For a commit's message nothing is sent, and nothing shows it |
| W89 | Does one change that edits a milestone and closes it, or opens it, send both, and which first? | Both, `edited` first, each with the milestone after the whole change |
| W90 | Who is the payload of a repository's or an organisation's own webhook read as? No document says; it matters where viewers see different things | The owner, who sees all of it |
| W91 | What is a repository's webhook's `last_response` once there has been a delivery? The example of a new one has `code` null, `status` `unused` and `message` null; "may return null if there have not been any deliveries within 30 days" | Left out, over REST and in `ping` |
| W92 | What answers a new or changed webhook without a URL, with another `name`, an empty secret, another `insecure_ssl` or `content_type`, no event, an unknown one, one twice, `*` beside others, or a config and an event another webhook has? The 422's words aren't documented. And for a 21st of an event [S17]: what is around the page's words, and does an inactive one count, or one for `*`? | 501, by name, recording nothing. The 21st is a 422, `custom` on `events`, and all count |
| W93 | What does `PATCH …/hooks/{id}` do to a secret when there is no `config`, to a `content_type` or `insecure_ssl` left out of a `config`, and with `events` beside `add_events` or an event both added and removed? And what does a `PATCH` that changes nothing answer? | Without a `config` it stays; the rest is a 501, unless what is left out has its default already |
| W94 | Which push does `POST …/tests` send: "the latest push to the current repository" of any branch, as it was or as it would be now? By whom, and with which GUID? | The last `push` of any branch or tag, a deletion too, as it was, with the `sender` and `pusher` it had, and a GUID of its own. Which push is unclear: W200 to W202 |
| W95 | Is an inactive webhook sent a `ping` when it is made, or asked for one? | `withheld` when made; 501 when asked |
| W96 | Can an archived repository's webhooks be changed, pinged, tested or deleted, and what refuses it? | 501, recording nothing. They can be read, and still get deliveries |
| W97 | Who gets a 403 and who a 404 from `repos/webhooks`? Which scopes and which level of `repository_hooks` do operations other than the config's need, `pings`, `tests` and redelivery above all? | A 404 for a person or a token that may not, the integration 403 for an App; every write needs `write` |
| W100 | Does a pull request that goes from one milestone straight to another send `demilestoned` as well as `milestoned`? The [events list](domain-issues.md) has both, the `demilestoned` first (captured); no webhook document says | `milestoned` is sent, `demilestoned` is `withheld` |
| W101 | Which moment are the counts and `updated_at` of the `milestone` in `milestoned` and `demilestoned` of: before the pull request or issue went in or out, or after? | Just after, as a `GET` then |
| W110 | Does renaming a branch send `delete` for the old name and `create` for the new one? | One of each, `withheld` |
| W111 | Does a repository made with a first commit, from a template or by forking send `create` for its branches? | One `withheld` for all of them |
| W112 | Is "more than three tags created at once" counted over the tags a push makes, or over all it writes, as `push`'s cap has it? Does it count those of one `updateRefs`? And does `push`'s cap of 5000 branches hold for `create` and `delete`, whose docs name only the tags'? | Over all the tags of the push, made, moved and deleted, so a push that makes two and deletes two sends neither, and nothing shows it. The other two are `withheld`, one for each ref |
| W113 | Does a fork send `repository` `created` where it is made? | `withheld` |
| W114 | What is `changes.topics.from` when a repository had no topics: null or an empty list? The schema allows both | `withheld`, the whole `edited` |
| W115 | Does renaming the default branch send `repository` `edited`, with the old name? | `withheld` |
| W116 | What does a private fork's `fork` have for an App that can't read the fork? | `withheld` |
| W117 | Is `forkee` a `GET`'s whole object, as its description says, with its `parent` and `source`? The schema has neither, and has a `public` it says nothing of | As the `repository` beside it, without them |
| W118 | Does a star that GitHub takes back, as its user loses their access or is blocked, or as the repository goes private, send `star` `deleted`? Who is its `sender`? | `withheld`, for each |
| W119 | Does subscribing to a repository send `watch` `started`? The event's description speaks of "watching, or subscribing to, a repository"; the docs of the workflow trigger of the same name, of a star [S16] | A star sends it. A subscription is `withheld` |
| W120 | Does an installation on selected repositories hear of one created beside them, which it doesn't cover? | Nothing is sent, and nothing shows it |
| W121 | What is `pusher_type` when an App makes the ref? The description has `user` or a deploy key | `user` |
| W130 | Who gets a 403 and who a 404 from `orgs/webhooks`? The description has a 404 alone, and for the config and the deliveries neither. Which level of `organization_hooks` does each operation need, `pings` and redelivery above all? | A 404 for a person who isn't an owner and for a token without `admin:org_hook`, the integration 403 for an App; every write needs `write` |
| W131 | What are `username` and `password` in a new organisation webhook's `config`? The description lists them and says nothing of them | 501, by name, recording nothing |
| W132 | Can two webhooks of an organisation share a config and an event? The description forbids it to a repository's and doesn't speak of it here | 501, by name, recording nothing |
| W133 | "OAuth apps cannot list, view, or edit webhooks that they did not create and users cannot list, view, or edit webhooks that were created by OAuth apps." Does it hold between a GitHub App and people too? | No: an owner and an App each see all of them. The twin has no OAuth apps, so nothing else is hidden |
| W140 | Is `member` `added` sent for access given without an invitation: to a member of the organisation, to who creates a repository, or as a member is made an outside collaborator? The description of `added` is of an invitation accepted | `withheld`, for each repository |
| W141 | Which words do `old_permission` and `permission` in `member` `edited` have for maintain and triage: the role's own, or `write` and `read` as `added` has them? | Sent between read, write and admin, which have one name each. `withheld` to or from the other two |
| W142 | Is `member` `removed` sent for each repository when an outside collaborator is removed from all of them, or a user is blocked? And for the blocker, off the blocked user's repositories? | `withheld`, for each repository |
| W143 | What are `state` and `role` of the `membership` in `member_removed`, whose user has none by then? The schema allows any word, REST's only those of a member or an invitee | `withheld` |
| W144 | Does an invitation to an organisation that is cancelled or declined, another role in it, or another role in a team send anything? No action's description fits | Nothing is sent, and nothing shows it |
| W145 | Is `membership` sent when a place in a team comes or goes with something else: the team made (its creator maintains it) or deleted, an invitation that names it accepted, a member removed? | `withheld`, for each member and team |
| W146 | Do `team` `added_to_repository` and `team_add` come for each repository a team is made with? And `removed_from_repository` as a repository is deleted? | `withheld`, for each. For a deletion nothing is sent, and nothing shows it |
| W147 | What does giving a team another parent send? The schema's `changes`, which `edited` requires, has no place for it | `withheld`. Beside another change, `edited` is sent and says nothing of the parent but the new one, in `team` |
| W148 | Is a team deleted with its parent announced too? | `withheld`, for each |
| W149 | Is `permission` in a `team` beside a repository the team's there, and are the `permissions` and `role_name` of that repository the team's? | The team's default permission, as its own `GET` has it; the other two are left out |
| W150 | Does an installation that doesn't cover a repository hear `team` name it? | `withheld` |
| W151 | Is `user` in `member_invited` who is invited? It has no description | It is; left out for an address |
| W152 | Does another permission on a repository send `team` `edited`? Its description names only the name, description and visibility, and its `changes` have the repository's permissions. They have three flags: what of maintain and triage? | Sent, with the three as they hold for the old permission: from maintain, `push` is true and `admin` false |
| W160 | With what status and words does GitHub refuse an App's token once its installation is suspended, over REST, GraphQL, git and the registries, and an App that makes a new one? That it is blocked is documented; the 403 "This installation has been suspended" that clients report is from memory, in no pinned document | 501, by name, at each of them, whatever is asked for: public repositories and revoking the token too |
| W161 | What answers `PUT /app/installations/{id}/suspended` for an installation that is suspended, and `DELETE` for one that isn't? The description has a 204 and a 404, and speaks of neither | 501, by name, recording nothing |
| W162 | May an App lift a suspension that the organisation made, or the organisation the App's? | 501, by name, recording nothing; an event that tells of it is refused |
| W163 | Does an App hear what happens to its installation while that is suspended: `deleted`, `new_permissions_accepted`, `installation_repositories`? | `withheld` |
| W164 | Is a delivery that was owed before the suspension still sent, and can one be redelivered during it? | Sent, as its event came first. A redelivery is 501, by name |
| W165 | Who is `suspended_by`, and a delivery's `sender`, when the App suspends its installation itself? Does suspending move `updated_at`, and is `suspended_at` written as the installation's other times are? | The App's bot. Yes, and so does unsuspending. Yes |
| W166 | Is an App whose installation is suspended still one that a repository has: does a push make a [check suite](domain-checks.md) for it, does its approval still count, is it still on a bypass list? | As if it weren't suspended: the documents name its access alone |
| W167 | Does a token made before a suspension work again after it, if its hour isn't over? Is a suspended installation listed, and counted in `installations_count`? | Yes, both: it is to "temporarily suspend an app's access" (the description of `apps/delete-installation`), and the lists' schema has `suspended_at` |
| W180 | Is a sub-issue that gets another parent in one write (`replace_parent`) announced as leaving the one it had? | `withheld`, `sub_issue_removed` and `parent_issue_removed`; its new parent is sent |
| W181 | Is a link announced as removed when one of its issues is deleted or transferred, or its repository deleted? Whether a transfer drops the links at all is [believed](domain-issues.md#sub-issues-dependencies-and-pins) | `withheld`, for each end whose repository is still there |
| W182 | What is an installation sent that can't read the other issue, one in a private repository it doesn't cover? The schemas require neither that issue nor its repository. And does a repository's own webhook have it whole? | `withheld`. An own webhook has it whole, read as the owner ([W90](#open-questions)) |
| W183 | What does a dependency in a user's repository send? `issue_dependencies` requires an `organization`, where `sub_issues` doesn't | `withheld` |
| W184 | Which moment are the issues of a `removed` of? REST's answer to removing a sub-issue is recorded with the parent as it was before, its summary still counting it | Just after, as for every payload but a deleted thing's |
| W185 | Is the other issue's repository there when both issues are in one? The schemas don't require it, and don't say when it is left out | It is there |
| W200 | What does a test push send when nobody has pushed to the repository, or when its latest push is one the twin can't tell of: an annotated tag (W52), a ref that is neither branch nor tag (W53), a renamed branch (W54), a new repository's first branches (W55)? | 501, by name, recording nothing; a test recorded through `/_twin/events` is `withheld`. What only making the payload finds (W51, W58, W60) is a 204, and the delivery `withheld` |
| W201 | Which ref is the latest push when one write moved several? And is the branch GitHub's bot makes for a [merge queue's group](merge-queue.md) one? | As W200 |
| W202 | Is an inactive webhook that is subscribed to `push` sent a test? | As W200. One that isn't subscribed is a 204 and is sent nothing, active or not (documented) |
| W203 | Which moment is a test push's `repository` of, and the names of people in it? | Now, as the payload is made when it is tested. The refs and commits are the push's |
| W204 | Are `package`'s values those of `registry_package`? GitHub's summaries of the two are the same, and their schemas nearly | Yes, and the same are left out ([K34](packages.md#open-questions)). `npm_metadata` keeps to each event's own shapes |
| W205 | Is `unassigned` sent, in `issues` and `pull_request`, for each issue a collaborator is [unassigned from as they are removed](domain-issues.md#assignees-and-reactions), and for each a user is as they are [blocked](domain.md#blocks)? | `withheld`, for each, open or not |
| W206 | What does `team` `edited` say when only the team's default `permission` changes? The schema's `changes`, which it requires, has no place for it | `withheld`. Beside another change, `edited` is sent, with the new one in `team` |

## Sources

GitHub's public docs and the pinned specs, read 2026-12-23.

- [S1] [Webhook events and payloads](https://docs.github.com/en/webhooks/webhook-events-and-payloads)
- [S2] [Best practices for using webhooks](https://docs.github.com/en/webhooks/using-webhooks/best-practices-for-using-webhooks)
- [S3] [Handling failed webhook deliveries](https://docs.github.com/en/webhooks/using-webhooks/handling-failed-webhook-deliveries)
- [S4] [Troubleshooting webhooks](https://docs.github.com/en/webhooks/testing-and-troubleshooting-webhooks/troubleshooting-webhooks)
- [S5] [Redelivering webhooks](https://docs.github.com/en/webhooks/testing-and-troubleshooting-webhooks/redelivering-webhooks)
- [S6] [Creating webhooks](https://docs.github.com/en/webhooks/using-webhooks/creating-webhooks)
- [S7] [REST: App webhooks](https://docs.github.com/en/rest/apps/webhooks), and the schemas `hook-delivery`, `hook-delivery-item`, `webhook-config` and `webhook-*` in `specs/github/`
- [S8] [Validating webhook deliveries](https://docs.github.com/en/webhooks/using-webhooks/validating-webhook-deliveries)
- [S9] [Types of webhooks](https://docs.github.com/en/webhooks/types-of-webhooks)
- [S10] [Using webhooks with GitHub Apps](https://docs.github.com/en/apps/creating-github-apps/registering-a-github-app/using-webhooks-with-github-apps)
- [S11] [Modifying a GitHub App registration](https://docs.github.com/en/apps/maintaining-github-apps/modifying-a-github-app-registration)
- [S12] [octokit/webhooks](https://github.com/octokit/webhooks), payload examples (`@octokit/webhooks-examples` 7.6.1): real payloads contributed by its users, some years old. Weaker evidence than GitHub's docs, and not a recording of ours
- [S13] [Events that trigger workflows](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#running-a-workflow-when-a-pull-request-is-approved)
- [S14] [A community discussion](https://github.com/orgs/community/discussions/124396) of `pull_request_review` triggered by a reply: users' reports, weaker than GitHub's docs
- [S15] [Automatically redelivering failed deliveries for a GitHub App webhook](https://docs.github.com/en/webhooks/using-webhooks/automatically-redelivering-failed-deliveries-for-a-github-app-webhook): the script asks for `per_page` 100 and nothing else
- [S16] [Events that trigger workflows: `watch`](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#watch): it runs "when the workflow's repository is starred". From memory, as it isn't in the pinned specs: to be read again
- [S17] [Types of webhooks](https://docs.github.com/en/webhooks/types-of-webhooks): "you can only create up to 20 webhooks that subscribe to each individual event type", in a repository and in an organisation
