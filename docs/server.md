# Server

> How the twin binary serves GitHub's GraphQL and REST APIs and the `/_twin` control plane: the one lock that serialises the twin, how a bearer token becomes a viewer, and how handlers get the viewer and a reader.

## Running it

    go run ./cmd/github-twin -seed-file world.jsonl
    go build -o github-twin ./cmd/github-twin    # or build it

| Flag | Environment | Default |  |
| --- | --- | --- | --- |
| `-addr` | `GITHUB_TWIN_ADDR` | `127.0.0.1:8080` | Listen address. The control plane has no authentication, so keep it on loopback unless the network is the test's own |
| `-seed-file` | `GITHUB_TWIN_SEED_FILE` | none | JSONL events loaded at startup, all or nothing: a bad line fails startup with its line number. A seed whose first line is `{"extends":"<file>"}` is loaded after that file's events, found relative to its own ([how a story file is read](base-world.md#how-a-story-file-is-read)) |
| `-clock` | `GITHUB_TWIN_CLOCK` | `step` | `step` (moves on per recorded event), `manual` (the harness moves it), or `wall` (real time, for an agent using the twin interactively) |
| `-clock-start` | `GITHUB_TWIN_CLOCK_START` | where [a saved log](#a-saved-log) says its clock was, else the last event in the seed, else `2026-01-01T00:00:00Z` | Start of a step or manual clock. A wall clock ignores it. Start earlier than the seed's end to have its later events scheduled |
| `-clock-step` | `GITHUB_TWIN_CLOCK_STEP` | `1s` | Step per recorded event, `0s` for same-second ties |
| `-api-url` | `GITHUB_TWIN_API_URL` | the origin each request reached; in a webhook's payload, the address listened on | Origin API URLs in REST bodies and `Link` headers are rooted at, such as `http://twin:8080`, for a twin behind a proxy that rewrites the host ([REST organisation domain](rest-organisation.md#decisions)) |
| `-random-seed` | `GITHUB_TWIN_RANDOM_SEED` | `1` | Seed of the random source, printed at startup. A twin of the same log and seed mints the same tokens next ([how](event-log.md#clock-and-randomness)) |
| `-webhook-allow` | `GITHUB_TWIN_WEBHOOK_ALLOW` | none | Comma-separated `host[:port]` targets that [webhook deliveries](webhooks.md#outbound-access) may be sent to besides loopback, such as `app:3000` |
| `-git-dir` | `GITHUB_TWIN_GIT_DIR` | a temporary directory, removed on exit | Where the bare repositories that [git clones](git.md) are served from are written; made if need be and kept when given |
| `-blob-dir` | `GITHUB_TWIN_BLOB_DIR` | a temporary directory, removed on exit | Where the [blobs](packages.md#the-blob-store) that are too large for the event log are; made if need be and kept when given. Twins can share one |
| `-container-addr`, `-npm-addr` | `GITHUB_TWIN_CONTAINER_ADDR`, `GITHUB_TWIN_NPM_ADDR` | none: not served | Listen addresses of the [package registries](packages.md#origins), each an origin of its own, such as `127.0.0.1:8082` and `127.0.0.1:8083` |
| `-container-url`, `-npm-url` | `GITHUB_TWIN_CONTAINER_URL`, `GITHUB_TWIN_NPM_URL` | the origin each request reached | Origin that what a registry's client follows is rooted at, such as `https://ghcr.io`: the container registry's is in the `realm` of its [challenge](packages.md#signing-in) and in a [blob's redirect](packages.md#where-blobs-come-from), and in the `Location` a [push](packages.md#pushing) goes on at. Nothing follows npm's yet |
| `-registry-tls-cert`, `-registry-tls-key` | `GITHUB_TWIN_REGISTRY_TLS_CERT`, `GITHUB_TWIN_REGISTRY_TLS_KEY` | none: plain HTTP | PEM files of the certificate and key both registries serve HTTPS with. Both or neither. The twin [never makes one](packages.md#reaching-it) |

A flag beats the environment, which beats the default. Nothing reads the wall clock except `-clock wall`, which is [`buildkite-twin`'s default](buildkite.md#rate-limits): the default start is derived from the seed, never from the machine, so a run replays exactly from its seed file, flags and the requests it receives. [A saved log](#a-saved-log) replays what was recorded, from where its twin's clock was. The binary is `github-twin` (`cmd/github-twin`), named for the service, as `buildkite-twin` and `npm-twin` are.

### A saved log

`GET /_twin/events` is every event, and [always loads](event-log.md#decisions) to the same world, which goes on from where the clock was:

```sh
curl -s localhost:8080/_twin/events > saved.jsonl
github-twin -seed-file saved.jsonl
```

**A line says where that is**, behind what has happened and before what is scheduled: `{"seq":0,"at":"2026-04-13T08:00:28Z","actor":"twin","type":"clock_stood","payload":{}}`. It is no event, and is left out if the last line has that very time.

- **`-clock-start` beats it**, and a wall clock takes no notice of it. On either, what was scheduled for before then has happened.
- **To put events behind a saved log**, take the line out, or what is dated after it waits for the clock. `POST /_twin/events` refuses it, by name, as it does a `seq`. For the number of the last event, ask `GET /_twin/status`: the last line may be this one.
- **A log without it**, a seed or one that v0.0.8 saved, starts at its last line's time, and so with everything in it done. So does one of a [broken](#a-twin-that-is-broken) twin, as time may be what broke it.

The two twins then answer alike and save the same bytes (`TestASavedLogGoesOnFromItsClock`), every twin's: the flags are the same, but that `buildkite-twin` has to be told `-clock step` too, as its own clock is the real time. New tokens are none that the log has. What only requests move isn't in a log: the [rate-limit budgets](rate-limits.md) spent, how often a [fault rule](faults.md) matched, and a container upload that isn't finished.

## Pointing gh at the twin

The [gh CLI](https://cli.github.com) works against the twin unchanged. gh treats the host `github.localhost` as plain HTTP to `api.github.localhost` on port 80 (REST at `/`, GraphQL at `/graphql`), and Go's HTTP client sends `api.github.localhost` through `HTTP_PROXY`, since Go bypasses the proxy only for a literal `localhost` or a loopback IP. So with the twin on any port, and no root access or `/etc/hosts` change:

```sh
github-twin -addr 127.0.0.1:8090 -seed-file internal/world/base.jsonl    # or: mise run gh-twin
unset GITHUB_TOKEN GH_ENTERPRISE_TOKEN GITHUB_ENTERPRISE_TOKEN
export GH_HOST=github.localhost GH_TOKEN=fake-token-alice GH_CONFIG_DIR="$(mktemp -d)" \
       HTTP_PROXY=http://127.0.0.1:8090 http_proxy=http://127.0.0.1:8090 \
       HTTPS_PROXY=http://127.0.0.1:9 https_proxy=http://127.0.0.1:9 \
       GH_NO_UPDATE_NOTIFIER=1 GH_PROMPT_DISABLED=1
gh auth status --hostname github.localhost
```

- The twin gets absolute-form proxy requests with `Host: api.github.localhost`, so the URLs it writes are rooted there, which is what gh expects.
- **Never reach GitHub by accident.** Without `--hostname github.localhost`, `gh auth status` also sends the token to `api.github.com`. A fresh `GH_CONFIG_DIR` keeps this machine's own gh logins out, unsetting the other token variables keeps a real token out, and `HTTPS_PROXY` on a closed port makes any stray HTTPS request fail at once.
- **Token scopes.** gh prints `Token scopes` only for a token that starts `gho_` or `ghp_`. The base world's `fake-token-*` tokens log in without that line; issue a `gho_` one through `POST /_twin/events` (`token_issued`, above) to see it. The gh test does.
- **Clones.** `gh repo clone` runs `git clone http://github.localhost/<owner>/<repo>.git`, which git sends through `http_proxy` (lowercase: curl ignores `HTTP_PROXY`). gh's credential helper answers only for `https`, so a private clone needs the token in git's URL, as Basic's password ([git](git.md)): `git config --global url."http://x-access-token:$GH_TOKEN@github.localhost/".insteadOf http://github.localhost/`.
- An installation token (`fake-token-acme-reader-installation`) works for repository reads, but `gh auth status` and `gh repo list` with no owner read `viewer`, which GitHub refuses an installation (`Resource not accessible by integration`), so gh calls the token invalid.

What works, from `cmd/github-twin/gh_test.go`, which runs the flake's gh (`ghPin`; found as `TWIN_GH`, else on `PATH`, and refused at another version, [tools](tools-and-shipping.md)) as every base-world viewer and checks each outcome, against the twin's REST API where it can:

| Command | Against the twin |
| --- | --- |
| `gh auth status --hostname github.localhost` | works (an App's bot: GitHub's refusal) |
| `gh repo list [owner]`, `--json` | works |
| `gh repo view --json …` | works |
| `gh repo view` | works: it renders the README |
| `gh repo clone` | works, public and private |
| `gh pr list`, `--state`, `--json` | works |
| `gh pr list --author/--label/--search`, `gh search prs` | not implemented: gh's advanced issue search, `search(type: ISSUE_ADVANCED)` and `search/issues` with `advanced_search` |
| `gh pr view`, `--comments`, `--json …` (except `projectCards`) | works for user tokens, including `statusCheckRollup`; `projectItems` is limited to [PRs in no project](graphql-pull-requests.md#derived-fields-and-constants). The base reader App has neither checks nor statuses, so it reads those of [a public repository](#apps) alone; the default view asks for `projectItems`, which is refused by name to an App |
| `gh pr checks`, `--required` | works with user tokens for commit statuses, ordinary App check runs and Actions jobs, including pass (0), failure (1) and pending (8); `--json workflow,event` reports Actions metadata. The base reader App reads those of [a public repository](#apps) alone |
| `gh pr diff`, `--patch` | works |
| `gh pr status` | works with user tokens, including pending review requests and check summaries; the base reader App cannot resolve the current user |
| `gh issue list` | works |
| `gh run view --log`, `--log-failed`, with `--job` too | works with user tokens, for a run whose runner [told its logs](actions.md#logs). gh keeps the archive of a run it has read, and doesn't ask again |
| `gh run download`, with `-n`, `-p` or no run | works with user tokens, for what a harness or a story says a job [left](actions.md#artifacts). Of one name it takes the newest |
| `gh run list` with its filters, `gh run view`, `--verbose`, `--json`, `gh workflow list` | works with user tokens; `--commit` takes a whole SHA. The base reader App reads those of [a public repository](#apps) alone |

`scripts/gh-queries.sh` keeps every GraphQL query gh sends in `internal/github/graphql/testdata/gh-queries.json`, and `scripts/gh-differential.sh` runs the same commands against the test org and the twin's lab world (below).

### gh against the lab, GitHub and the twin

`cmd/github-twin/testdata/gh-differential` is what gh 2.105.0 printed on 2026-12-03 against `ghtwin-lab` as alpha, bravo, admin and charlie (`scripts/gh-differential.sh github DIR`, the only step that needs the personas' logins), saved raw: stdout, stderr and exit status of 20 commands each. `TestGhDifferential` (in `mise run check`, with the pinned gh) runs the script's twin side, which serves the lab world and runs the same commands as the same accounts, and compares each file after normalising timestamps (by format, so their order isn't compared), commit SHAs, node IDs and noreply emails' numbers. The recordings include the default and `--comments` PR views, `pr checks` with no checks, and `pr status` with no open PRs authored by or awaiting review from the viewer. They don't establish the behaviour of a populated rollup or review search; offline `TestConsumerReadsRollup` and `TestConsumerRunsGhPrChecks` exercise these against the twin.

What is not compared: commit SHAs (the lab world's commits are the twin's own, so `ls-remote` shows different SHAs; diffs and blob hashes agree) and timestamps' values (`pushedAt` differs by a second, from the twin's replayed push). git's `warning: redirecting to` note on the twin's clone is dropped: curl sees 200, not a redirect, so it comes from the harness's token-bearing `insteadOf` URL (believed, not traced). To re-record: `scripts/gh-differential.sh github DIR`, copy `DIR/github` over the testdata and review the diff.

## Layout

```mermaid
flowchart TD
    req[HTTP request] --> mux{path}
    mux -->|"/_twin/..."| ctl["engine/control, and control.go<br/>no credentials"]
    mux -->|"/o/r.git/info/refs, git-upload-pack"| git["gitserve: lock, write the repository,<br/>git http-backend (git.md)"]
    mux -->|/graphql| gx["exclusive: lock, release, buffer"]
    mux -->|"everything else"| rx["exclusive: lock, release, buffer"]
    gx --> gq["graphql: authenticate, then the field gate"]
    rx --> rt["rest: route table, authenticate, version, handler"]
    ctl --> tw
    ctl <-->|"blobs: streamed, no lock"| bl[("blob.Store")]
    ctl -->|"deliver: no lock held"| app["the App's webhook"]
    git --> tw
    gq --> tw
    rt --> tw
    pkg["container, npm: requests on<br/>origins of their own"] -->|"engine/origin: decide holding the lock"| tw
    pkg <-->|"then stream, no lock"| bl
    tw["twin.Twin on engine.Shell: one mutex<br/>Log + Clock + Projection"]
```

- `internal/engine` is the log, the clock and the projection behind the one lock, for any twin ([below](#the-engine)). `internal/twin` is GitHub's: its domains and projection, the webhooks, the feed, the fault counts, the budgets and the random source.
- `internal/blob` is the bytes the log names by digest, in files beside it ([packages](packages.md#the-blob-store)).
- `internal/server` is the HTTP surface: routing, the `exclusive` wrapper, GitHub's part of the control plane.
- `internal/github/gitserve` serves git's smart HTTP endpoints ([git](git.md)).
- `internal/github/registry` is the [package registries' origins](packages.md#origins).
- `internal/github/auth` turns credentials into a viewer for both APIs.
- `cmd/github-twin` is flags, seed file and the listeners, on [what every twin's command has](#a-twins-command). At the stop the API's requests in progress have 5 s to finish and a registry's none.

## The engine

**Being replaced** by [one state](one-state.md#the-engine): what `internal/engine` is now, its package comment says. The log, the schedule and a twin that is broken are gone from it.

What every twin stands on, and what a second one ([Buildkite](buildkite.md#what-is-built)) is built with. `internal/engine` knows no service: a twin gives it what it needs, and embeds what it gets.

| The engine has | A twin gives (`engine.Config`) |
| --- | --- |
| The log, and its load from a seed or an image | `Domains`: the log's factory, whose domains check, follow and [wake](event-log.md#a-deadline) |
| The projection, fed by the log and made current before each read | `Modules`: the projection's |
| The lock, `Exclusive`, `Traced`, and the clock's control | The API's handlers, which run inside `Exclusive` |
| The observers' order, and the wake of who waits for a change | `Around`: observers before and after the projection, for what isn't in it, as the [outbox](#the-outbox) and the events feed are |
| The one append function, for the harness's lines and for handlers, and [`Judge`](#refusals), which says what it would and records nothing | `Admit`: the refusals only those observers can make, asked before an append |
| `/_twin`'s status, events, clock, dropped and refused events and blobs, and the reading of a request's body before the twin is held (`internal/engine/control`); the `Date` of every answer (`internal/engine/dated`) | `control.Routes`: the rest |
| [Answering without holding the twin](#answering) for as long as a client takes, and the root of the addresses in an answer (`internal/engine/origin`) | Its routes, and the shape of its own 500 |
| The signature of an address that needs no credential, by a key from the seed (`internal/engine/signed`) | What is signed, how it is written, and when it ends |
| [A command's](#a-twins-command) flags for the seed and the clock, and its stop (`internal/engine/command`) | The rest of its flags, and its origins |
| A story's log and the cursor that dates its events (`internal/engine/storyline`) | The builder: who does what, in the service's words |

- **`engine.New` returns two things.** The `Shell`, which anybody may use: each method takes the lock. And `Held`, for the package that makes the twin alone: what is right only while the lock is held (append, wake, look at the log), and the lock itself for a call that must let go between two holds. So the server can't reach the log past the append function.
- **Fault rules and consistency settings are at `/_twin/faults` and `/_twin/consistency` in every twin, in its own words.** What a rule matches and does, and what can lag, are the service's: GitHub's stay in `faultdomain` and `consistdomain`. What is the same is that each is an event the harness causes, and `control.Causes`, `Clears` and `Reads` make such an endpoint.
- **Runner rules are at `/_twin/runners`** in a twin that has jobs, the same in each but for how a job ends: [runners](runners.md).
- **The harness is `twin` in every log** (`eventlog.HarnessActor`).
- **An event only the twin records** (an attempt at a delivery) says so itself, as an `eventlog.SelfRecorded`: a seed may have it, `POST /_twin/events` may not.
- **A lint rule keeps them apart** (depguard in `.golangci.yml`): the engine imports no twin, `internal/buildkite` and `internal/npm` nothing of another twin's, and nothing else imports them. Two packages are beside the engine for any twin: `internal/npmdoc`, [what npm's protocol says](npm.md#npms-documents), and `internal/restdesc`, which reads a description of a REST API for a generator and holds bodies against it. Neither imports a twin.
- **The goroutine that works on a wall clock is [the outbox's](#the-outbox)** (`KeepDelivering`). In a twin without one, what falls due on a wall clock is released by the next request.
- **Not in the engine**: **two twins on one clock**: each shell has a lock of its own and the clock has none, so sharing one is a data race, and moving it in one twin neither releases nor wakes the other. Give each its own until the card of [the link](../tasks/backlog/buildkite-cards.md#not-carded-and-why) adds what joins them.

`internal/engine/control/toy_test.go` is the smallest whole twin: doorbells, on all of the above.

### Refusals

A write is judged once, by the domain, and the API says the refusal in its service's words. `internal/engine/refusal` is what passes between them, for Buildkite's twin and npm's; GitHub's has [a classification of its own](event-log.md#the-pieces-every-write-uses).

```mermaid
flowchart LR
    H["handler: finds what the request names, reads the body"] -->|"a payload"| A["Append"]
    A --> C["the domain's Check, at the event's own time"]
    C -->|"nil"| E["recorded; answered from the projection"]
    C -->|"refusal.Because(reasons)"| T["one table in the API: kind to status and words"]
```

- **A `Reason`** is a `Kind` (the rule, a constant of the domain's), the `Field` it is about as the API names it, `Words`, whether it is the `Twin`'s own refusal, and which of the log's errors it is `As`. `refusal.Value`, the empty kind, is a value that can't be: its field and words say all.
- **No status is in a domain**, and no operation. The API maps a kind in one place, and a kind with no answer there is the twin's 500. A test finds each constant of the kind and asks for its answer, and another sends random writes and wants no 500.
- **A handler checks only what the request alone says**: a body's form, a field the twin doesn't model. An ID that names nothing by now is an empty name in the payload, which the domain refuses as it does any that isn't there.
- **Where a refusal comes before the body is read**, or has to be told with what is wrong with the request, the handler asks `Held.Judge`, or a function of the domain's that `Check` itself calls. What it may not do is work the rule out again from the projection: the two would come to differ, on a clock that has moved if on nothing else.

### Answering

A handler never writes to a client while it holds the twin. `origin.Origin` is a twin and how it says that it failed, and has two ways:

|  | For | Holding the twin | Once it is let go |
| --- | --- | --- | --- |
| `Run(w, r, decide)` | What is long, or takes the client's bytes: a blob, an upload | `Decide(r) (Answer, error)` reads and writes the twin and may open a blob. It has no `ResponseWriter`, and reading the request's body is an error | The `Answer(w, r)` reads the body and writes, for as long as the client takes. It may call `Run` again |
| `Holding(handler)` | An API whose answers fit in memory, such as a generated server's | The handler runs as any does, its body read before (`control.ReadBody`), and writes to a `Buffer` | The `Buffer` is sent. What is too long for one, such as a job's log, the handler leaves with `origin.Later`: an `Answer` that is written then, behind the headers so far |

- **An error is the twin's own**, a 500 that begins with `twin error:` or `twin broken:`. A refusal of the service's is an answer.
- **`origin.Blob(store, digest, header)`** opens a blob and is the `Answer` that streams it, or the `Range` asked for; `Whole` gives all of it and speaks of no ranges. The file is open from the decision on, so what happens to its events meanwhile doesn't end the stream.
- **GitHub's API has a wrapper of its own** (`exclusive`), around the same `Buffer`: its headers, faults and shared cache are worked out holding the twin.
- **`control.Beside(api, control)`** is how an API and `/_twin` share an origin, with every path as it was asked for. GitHub's has an `http.ServeMux`, which cleans one first.

`toy_origin_test.go` has the doorbells film who rings: a client that reads a long film slowly holds nobody up.

### A twin's command

- **`command.Seeded`** is `-seed-file`, `-clock`, `-clock-start` and `-clock-step`, read with the command's own flags. A command whose clock isn't `step` by default sets `ClockMode` first; where that is `wall`, a start or a step with no `-clock` is refused, as a wall clock has neither. Each falls back to a variable behind the twin's prefix (`command.Env`).
- **`command.Serve`** serves each origin until the command is told to stop or one of them fails. When it returns no handler is running, so the twin and its files can be closed.
- **`Server.Grace`** is how long the requests in progress have to finish. What is left after it is cut off, and the command says so. An origin that streams has none, as a transfer can take minutes.
- **`Server.Interrupts`** ends those requests' contexts at once, for an origin where one can wait (`/_twin/webhooks/wait`). It is on for all of GitHub's. A request whose body comes after the stop is then a 500 of the twin's; in Buildkite's twin, which has nothing that waits, it is answered.

### The outbox

`internal/engine/outbox` is the calls a twin owes others because of its events: a webhook, or a request to another service's API with a token. A twin that owes none doesn't make one. How calls are frozen, sent, replayed, faulted and waited for is the same for every twin, and is in [webhooks](webhooks.md#the-decision).

| The outbox has | A twin gives |
| --- | --- |
| Each call's ID, state and attempt, and the checks of an attempt as a log is loaded | `Rules.Owes`: the calls an event causes, each a URL, headers, body, due time and maybe a stamp, or the reason it can't be made |
| Sending: one at a time, on every clock, to [allowed](webhooks.md#outbound-access) targets, and an `Outcome` in no service's words | `Rules.Attempt`: the event that records an outcome, in a type and words of its own. `Config.Timeout`: how long an answer may take |
| What each [effect](webhooks.md#faults-and-disorder) does | `Call.Fault`: which calls, by its own fault rules |
| `/_twin/webhooks`, `deliver` and `wait` | `Routes(show)`: a call as its JSON shows it |

- **It plugs in by `Around`**, as an observer after the projection, and `Loaded` gives it the lock once `engine.New` has returned.
- **A signature is a header.** It is made with the body, as the call is derived. One over the time of sending is `Call.Stamp`'s, headers made as the call is taken to be sent, off the twin's clock: [Buildkite's](buildkite.md#the-request) are.
- **What a failure leads to is a rule like any other.** An attempt is an event, and `Owes` is asked about it too: GitHub's owes nothing for one. There is no setting for retries.
- **A call that is over keeps its body compressed**, and has it again for whoever lists it or asks for it to be sent once more, so a twin that runs for weeks holds little of what it sent.
- **One twin has one outbox**, whatever kinds of calls it owes: `Call.About` tells them apart, and one is in flight at a time across all.

`internal/engine/control/toy_outbox_test.go` has the doorbells call a chime, signed with the time it is sent, and an API, with a token.

## Concurrency

**One mutex, held for the whole of every operation that touches the twin.** The log, clock, projection and random source are single-writer, and some reads change state (a wall clock moves, a read releases due events), but net/http runs handlers on many goroutines. So:

- An API request runs inside `Twin.Exclusive`: it takes the mutex, makes the twin current (releases what the clock has reached) and refuses if the twin is broken, counts the request against the [fault rules](faults.md) (one that fires answers instead of the handler), then runs the handler. The handler may use the reader, the clock and the random source freely, and sees one consistent state for the whole request: nothing can land between its reads.
- Each control-plane operation (`Append`, `SetClock`, `AdvanceClock`, `Status`, `Save`, `Dropped`) takes the same mutex.
- **Nothing holds it over the network.** `POST /_twin/webhooks/deliver` (`Twin.Deliver`) takes it to take the next [webhook delivery](webhooks.md#sending-and-settling), lets go, posts it, and takes it again to record the answer. The App's handler can therefore use either API, git and the control plane before it answers, and each of its requests takes the mutex as any does. The one thing it can't do is `deliver`: that is refused (409) while one is running, not waited for.
- **One goroutine, on a wall clock only.** `Twin.KeepDelivering` sends the deliveries as they fall due, by the same steps as `deliver`, and is one more writer that takes the mutex. The command starts it once the twin is made and waits for its end before it closes the twin, so nothing outlives the server; the `twin` package starts nothing itself, so a test runs and stops it as the command does. While nothing is due it sleeps until an event is recorded or scheduled, a delivery is blocked or the twin breaks (`Held.Changes`, closed under the mutex by whoever made the change), or until the next due time, by a timer from `internal/clock`. That also releases a scheduled event, or a [deadline](event-log.md#a-deadline), on time when nobody is asking for anything. What it does depends on real time and the App, as anything on a wall clock does: the saved log is what replays.
- **A wait holds nothing.** `POST /_twin/webhooks/wait` (`Twin.Wait`) takes the mutex to look, and sleeps on the same `Changes` between looks. It doesn't poll.
- **Blobs are streamed without it.** `GET` and `PUT /_twin/blobs/{digest}` use the [blob store](packages.md#the-blob-store), which is files and no state of the twin's, and take the mutex only to read the clock for `Date`: a blob can be 10 GB.
- **A log's, an artifact's or a release asset's download is sent without it.** `/_logs/`, `/_artifacts/` and [`/_release-assets/`](domain-releases.md#downloads) take the mutex to find what a link to [a log](actions.md#logs) or [an artifact](actions.md#artifacts) leads to, and let go before they read and send that.
- **A registry request takes two steps** ([packages](packages.md#origins)). It is decided inside `Exclusive`, and what was decided then streams either way without the mutex, so a client half way through a 10 GB layer holds nothing up. A long upload takes the mutex again at its end. The decision can't reach the client: it has no `ResponseWriter`, and the body is an error to read. It mustn't start a second one inside itself, which would wait for ever.
- **`Date` is the simulated clock's now** on every answer of every origin, read as the answer is sent (`internal/engine/dated`), so after a write has stepped the clock. An answer from the [shared cache](consistency.md#the-shared-cache) keeps its first. net/http answers `OPTIONS *` itself, with the machine's.
- **A request's body is read whole before the lock is taken** (`control.ReadBody`, up to 32 MiB; a blob's isn't, as above), so a client that sends one slowly holds only itself up.
- The response is buffered while the lock is held and written to the client after it is released, so a slow client can't hold the twin.

The alternative, one goroutine owning the twin and serving requests over a channel, would make the rule structural, but handlers would have to be written as messages. A mutex lets a handler read the twin directly, and running requests one at a time is what a deterministic simulation wants anyway at test scale. The cost is that a slow handler delays everyone; if that matters, the answer is cheaper handlers, not finer locks. `TestConcurrentUseIsSerialised` and `TestConcurrentRequests` run many goroutines against the twin and fail under `go test -race` if any part is touched outside the lock.

## Callers

Both APIs ask `internal/github/auth` who is calling. The viewer is the login of an actor in the log: a user, or an App's bot (`slug[bot]`, which an installation access token acts as). No credential is the anonymous viewer, the empty login. An App authenticates as itself with a JWT, on its own operations only ([Apps](#apps)).

### Tokens

A token is declared by an event, so it goes through the one append function like everything else:

```json
{
  "at": "2026-01-01T00:00:03Z",
  "actor": "alice",
  "type": "token_issued",
  "payload": {
    "token": "alice-token",
    "login": "alice",
    "scopes": ["gist", "read:org", "repo"],
    "oauth_client_id": "178c6fc778ccc68e1d6a"
  }
}
```

- A user issues their own token (a personal access token). The harness (`twin`) may issue one for anyone, a bot's included, so a test can skip the App's JWT exchange ([Apps](#apps)).
- A token is 1 to 255 letters, digits, `_`, `.` or `-`; it is unique and case-sensitive, and kept as it is. They are fixtures, never real credentials.
- The projection stores it in `tokens` (orgproj), so a token dated in the future isn't a credential until the clock reaches it, and the control plane can issue one mid-test.
- **A GitHub Actions job's token** has an event of its own, `job_token_issued`, and the control plane's `POST /_twin/actions/token` appends it: [job tokens](actions.md#job-tokens). No `token_issued` makes one.
- `token_revoked` `{token}` ends a token for good, and its string is never issued again: a bot revokes its own (`DELETE /installation/token`), the harness any. A user's token never expires (believed, simpler than GitHub: a classic token can; see [token lifecycle](../tasks/backlog/token-lifecycle.md)).
- A user's token is a classic OAuth token and must list its `scopes` (`[]` for none), each one of GitHub's classic scopes, none twice. `oauth_client_id` is optional: the OAuth app that minted it (gh's is `178c6fc778ccc68e1d6a`). A bot's token has neither: an installation token has permissions, not scopes.

### Apps

An App's authentication is modelled as GitHub's docs describe it. Nothing of it is recorded but the persona tokens' 401 on the App's operations (`org-users`), so the rest is believed; [record App auth](../tasks/backlog/record-app-auth.md) records it.

```mermaid
sequenceDiagram
    participant C as Consumer
    participant T as Twin
    C->>T: GET /app/installations (Bearer JWT, RS256, iss = client ID or App ID)
    T-->>C: the App's installations
    C->>T: POST /app/installations/{id}/access_tokens (JWT)
    T-->>C: 201 ghs_… token, expires_at in an hour (token_issued)
    C->>T: GET /repos/acme/ops (Bearer ghs_…)
    T-->>C: 200, X-Accepted-GitHub-Permissions
    C->>T: DELETE /installation/token (the token)
    T-->>C: 204 (token_revoked)
```

- **The App's key.** `app_registered` may carry `public_key`, the PEM of the key its JWTs are signed with. `internal/appkey` makes a 2048-bit key pair deterministically from a name, from the twin's seeded source, so a story never holds a real key; `go run ./cmd/app-key <slug>` prints the private half. The base world's App is registered with `appkey.For("acme-reader")`. An App without a key can't authenticate (401 "Integration must generate a public key").
- **The JWT** (`auth/jwt.go`): RS256 only, `iss` the App's client ID or ID, `iat` not in the future and `exp` after now and at most ten minutes away, all on the simulated clock. It is taken only as `Authorization: Bearer` (captured: gh's `token` scheme is refused), and only on the App's own operations: `GET /app`, its installations and the three installation lookups, suspending one and unsuspending it, its webhook's configuration, and making a token. Anything else there (a user's token, no credential) is 401 "A JSON web token could not be decoded" from the API, with no rate-limit or version headers (captured: `org-users`, every persona). GitHub's messages for an expired JWT, one too long-lived and one issued later are believed. `GET /apps/{slug}` takes a JWT or any token. A JWT anywhere else is looked up as a token: 401 "Bad credentials".
- **Installation tokens.** `POST /app/installations/{id}/access_tokens` appends `token_issued` by the bot, with `installation` (its `app_installed` sequence), `expires_at` an hour on the clock, and `repositories` and `permissions` when the body narrows them; asking for more than the installation holds is a 422 (believed wording) and appends nothing. The token is `ghs_` and 36 letters and digits from the seeded source. An expired token, a revoked one, and one whose installation is gone are 401 "Bad credentials". A harness token may name no installation (the bot's first) and no expiry. A narrowed token's permissions are capped at what its installation holds now: one the installation loses later is gone from the token too (`orgdomain.Capped`). An empty `permissions`, `repositories` or `repository_ids` narrows the token to nothing, live and after replay. That is believed: GitHub's description gives everything only when they are "not specified", or not used, and no capture sends an empty one.
- **Suspended installations.** The App suspends its installation with `PUT /app/installations/{id}/suspended` and its JWT (204; 404 for one that isn't its own), and lifts that with `DELETE`. An owner of the organisation does both on github.com, so only the seed or `/_twin/events` tells of it: `app_installation_suspended` and `app_installation_unsuspended`, `{"app", "org"}`. The installation stays, is listed, and has `suspended_at` and `suspended_by` wherever it is read. "The app's access to the GitHub API or webhook events is blocked for that account" (the pinned description), so none of its tokens works and none can be made, but GitHub's words for that aren't documented: REST, GraphQL, git and the registries answer 501 by name, without looking at what is asked. A token made before works again afterwards, until its hour is over. The App's own operations, with the JWT, go on. A seeded event that names a suspended `installation` is refused; one that names none isn't checked. All of it is believed, with [open questions](webhooks.md#open-questions) W160 to W167; the deliveries are in [webhooks](webhooks.md#who-gets-a-delivery).
- **Permissions decide each operation.** Each REST operation's row in the [operations table](../internal/github/optable/optable.go) has its `X-Accepted-GitHub-Permissions`, sent on every answer to an installation token, and the sets of which the token must hold one. Without one, the answer is 403 "Resource not accessible by integration" before the operation runs; `metadata=read` is always held. GraphQL's fields have the same gate (`graphql/apps.go`), by field and by the type of what a field resolves to (so `node(id:)` can't get round it): FORBIDDEN with the rest of the data. A test compares what the two ask.
- **Of a public repository most reads take no permission.** GitHub's page of nearly every read of git data, issues, labels, milestones, assignees, comments, pull requests, reviews, reactions, checks, statuses and Actions ends with "This endpoint can be used without authentication or the aforementioned permissions if only public resources are requested" (documented, each page read 2026-12-27). Those rows end in ` or public`, and a token without the permission reads them there, of any account's repository, as anyone does. Not so an artifact's download, branch protection, webhooks and invitations, whose pages don't say it; the rulesets' do, and are [their own question](rulesets.md#open-questions) (R13). The header still names the permission. **GraphQL follows** by the same permissions (`readPublicly`), where a value says which repository it is in, by its ID or by what it was reached from; one of many repositories, as a user's issues are, stays refused (believed). `repos/get` alone is captured: a token read a public repository that it wasn't given (`org-apps` 010). A search by `status:` still asks for both permissions, as it looks through many repositories.
- **A public repository's answer shows nothing more of a private one.** What an answer names in another repository, as sub-issues, parents, dependencies, closing references, a timeline's other issue, a user's comments and the results of a search are, is in it only if that repository is public or the token holds the permission: `issues` for an issue, `pull_requests` for a pull request (over REST, which reads one as an issue, `issues` too), `contents` for a commit. Else it is left out of lists, counts and titles, as for somebody who can't see the repository ([issues](domain-issues.md#visibility)): `prproj/read_shown.go`. Nobody is refused for it, as what was asked about is public (believed: no page speaks of it). An App's webhooks are rendered with the same reads. `internal/github/hidden` holds the twin to it: it marks each private thing with a word, has Apps of one permission each ask everything that is served, and looks for the words in the whole of each answer. What a new operation or field needs an argument for, it asks for by name.
- **A token's reach.** A token reaches only its own installation's organisation, and of it only the repositories the installation covers and the token was narrowed to (`orgproj.Grant.Reaches`; `Reader.GrantCovers` adds a selected installation's repositories, for the writes to [comments, reviews and threads](app-writers.md#what-the-code-does-now) and checks). Its bot is one actor for every installation of its App, so this is the token's, not the bot's: the projection keeps each live token's own permission rows, and a read made with the token binds them (`orgproj.AccessKey`, from the credential in the request's context), so every lookup and list (an organisation's repositories, search, a team's, stars, pull requests, `node(id:)`) holds only what it reaches. Any other private repository is a 404 (NOT_FOUND), a write to a public one it doesn't reach a 403 (FORBIDDEN), and a team or concealed member is shown by the token's own `members` permission. Git clones follow it too: contents=read and the reach for a private repository. A write's event names the token's installation (`installation` in the envelope, [event log](event-log.md#jsonl)), and the domain checks the bot's role through that installation only. Believed, from GitHub's docs on installation tokens.
- **Writes.** `auth.MayWrite` is the one rule for who may write, called by each API's write gate (`rest.service.writeGate`, `graphql.Resolver.writeGate`): a user's token may try any write; the JWT only the App's own (making a token, configuring its webhook); an installation token revoking itself, and a write it holds the permission for. Each write says how it treats an App (its row in the operations table in REST, `mutationWrites` in GraphQL): a repository's settings, deletion and collaborators are the bot's with `administration=write`, and the domain then checks the bot's role (`orgdomain.BotLevel`: admin with administration write, write with contents write, else read) as anyone's; an organisation's settings and blocks and creating a repository are "not implemented" for a bot; a pull request's comments are the bot's own to write with `issues` or `pull_requests` ([App writers](app-writers.md#marker-comments)), and its reviews, inline comments and threads with `pull_requests` ([with limits](app-writers.md#reviews), and `contents` too to [resolve](app-writers.md#inline-comments-and-threads)); a user's own writes (`/user/...`, an invitee's answer) are the 403. A write not listed refuses Apps.
- **Who sees an App, and who installs it.** An App is private unless `app_registered` says `public`. `GET /apps/{slug}` and GraphQL's `node(id:)` of a private `App` answer its bot (a JWT or a token) and its owner; anyone else gets 404 or NOT_FOUND (the test org: a private App is a 404 to other users). A private App installs only on the organisation that owns it; a public one on any, and anyone sees it (believed, GitHub's docs: "Private GitHub Apps can only be installed on the account that owns the app", and `GET /apps/{app_slug}` needs no authentication for a public App). `GET /users/{slug}[bot]` is the bot, type `Bot`.
- **Its webhook.** `app_registered` may carry `webhook` and `events`: [configuration](webhooks.md#configuration), and [what it is owed](webhooks.md#events).

### Token scopes

From the `scopes` capture (`scripts/capture/scopes.sh`, 2026-12-01: every implemented REST operation as alpha, admin and charlie, and GraphQL as alpha and admin). The persona tokens have `gist, read:org, repo` (admin: `admin:org, delete_repo, gist, repo`), so this is what those sets show. Captured, and replayed by the `scopes` scenario:

- **REST headers.** A user's answer has `X-OAuth-Scopes` (the token's scopes, sorted, joined with `, `), `X-Accepted-OAuth-Scopes` and `X-OAuth-Client-Id` (when the token has one). An anonymous caller, a 304 and a redirect get none of them. `X-Accepted-OAuth-Scopes` depends on the operation (its row in the operations table, checked at start-up), and for a few on a 404: `users/get-by-username` accepts nothing but its 404 says `repo`.
- **GraphQL headers.** The same `X-OAuth-Scopes` and client ID, and `X-Accepted-OAuth-Scopes: repo` on every answer.
- **PR project items.** The classic token scope check for gh's Projects query is **believed** from the [response quoted in cli/cli#12904](https://github.com/cli/cli/issues/12904), not a lab capture. Without `read:project` (included in `project`), the twin reports `INSUFFICIENT_SCOPES` on the item ID and project ID and title. The quoted response has two more errors on `optionId` and `name` inside a union fragment that the twin's scope walker skips. gh tolerates this refusal and displays no projects.
- **GraphQL refusal.** `User.email` needs `user:email` or `read:user`; `Organization.requiresTwoFactorAuthentication` and `pendingMembers` need `admin:org`, and so do `RepositoryCollaboratorEdge.permissionSources` and `PermissionSource.permission` (captured in `org-reads`). A query selecting one, with a token whose scopes don't include it, is refused before it runs: no `data` key, one `INSUFFICIENT_SCOPES` error for each place the field is selected, in document order, at its location, with no `path`, and GitHub's message word for word. Fields beside it don't run. A fragment on the field's own type and an alias are checked; a fragment that narrows an interface or union (`repositoryOwner { ... on User { email } }`, `node(id:)`) is not, and the field resolves.
- **What a member gets past the check.** Behind such a fragment, alpha's `pendingMembers` was a connection, not FORBIDDEN, so the twin shows it to any user (believed: the same list the owner sees). A bot that isn't an owner still gets FORBIDDEN (believed).

Believed, not captured: the scope implications (`repo` includes `public_repo`, `admin:org` includes `read:org`, `user` includes `user:email`), from GitHub's docs (`orgdomain.Grants`); that a refused query costs what it would have (every captured one cost 1) and comes after the node limit. Not modelled, because the persona tokens can't show it: REST scope enforcement, fields gated by `repo` or `read:org`, `X-Accepted-OAuth-Scopes` on a 404 never captured (the twin sends none), fine-grained PATs. App permissions are [Apps](#apps). See [token-scopes](../tasks/backlog/token-scopes.md), [fine-grained-tokens](../tasks/backlog/fine-grained-tokens.md) and [github-app-auth](../tasks/backlog/github-app-auth.md).

GitHub sends `X-OAuth-Client-Id` twice on most pull request reads, but not every time for the same persona and operation; no rule fits, so the twin sends it once (a declared divergence).

### What GitHub returns (observed, not yet a recording)

Observed 2026-11-29 against `api.github.com` with `curl` and the `ghtwin-alpha` persona's token, read-only:

| Request | GitHub's answer | The twin |
| --- | --- | --- |
| REST, `Authorization: Bearer bogus` (or `token bogus`, any case of the scheme) on `/user`, and on public `/orgs/github` | 401, `{"message": "Bad credentials", "documentation_url": "https://docs.github.com/rest", "status": "401"}` | the same |
| `Bearer ` with an empty token | 401 `Bad credentials` | the same |
| A bare word (`Authorization: bogus`), or `Basic ...` | 401 `Requires authentication` (for Basic on `/user`, with that operation's `documentation_url`) | 401 `Requires authentication`, with the generic `documentation_url`. Basic isn't implemented, though GitHub takes a token as its password |
| Bad token on a path GitHub doesn't have | 404 | 404 |
| Bad token with an unsupported `X-GitHub-Api-Version` | 401, with no `X-GitHub-Api-Version-Selected` | the same: route, then credentials, then version |
| No credential on REST `/user` | 401 `Requires authentication` | The same: the twin passes an anonymous caller through to the operation, which answers 401 (with that operation's `documentation_url`) where GitHub does and serves the public reads |
| `POST /graphql` with a bad token, with or without a valid body | the same REST-shaped 401 | the same, before the body is read |
| `POST /graphql` with no credential | 403, `{"message": "API rate limit exceeded for <ip>. (But here's the good news: Authenticated requests get a higher rate limit. Check out the documentation for more details.)", "documentation_url": "https://docs.github.com/rest/overview/resources-in-the-rest-api#rate-limiting"}` with no `status` key, and `X-RateLimit-Limit: 0`, `Remaining: 0`, `Used: 0`, `Resource: graphql`, `Reset` an hour away | the same, with the caller's address from the connection |
| Valid token | 200 with `X-RateLimit-Limit: 5000` and `X-OAuth-Scopes` | the budget's headers ([rate limits](rate-limits.md)) and the [scope headers](#token-scopes) |

domain.md and its open question 26 said an anonymous GraphQL call is a 401; what was observed is the 403 above.

**Edge answers.** Some of these answers come from in front of GitHub's API, with that front's headers rather than the API's (captured in `reads`, `limits`, `root`, `media-types`, `org-users` and `issues-graphql`). A handler marks its response with the front (`internal/github/edge`), and `internal/server/headers.go` sends the front's headers instead of the API's:

| Front | Answers | Its headers |
| --- | --- | --- |
| GitHub's edge | every `Bad credentials` 401, `Requires authentication` 401s but anonymous `GET /user/repos`'s (which the API answers), and the 404 for a path GitHub doesn't have | no `X-GitHub-Api-Version-Selected`; `Access-Control-Expose-Headers` with `X-GitHub-Edge-Region` after `X-GitHub-Request-Id` and no `Warning` |
| Varnish | anonymous `POST /graphql`'s 403 | `Server: Varnish`, `X-XSS-Protection: 1; mode=block`, a looser `Content-Security-Policy`, its own expose list, no `Vary` |
| fasthttp | anonymous `GET /rate_limit` | `Server: fasthttp`, `X-XSS-Protection: 1; mode=block`, no `Strict-Transport-Security`, its own expose list, no `Vary` | A 5xx from the twin itself (the projection failing while it looks a token up) is a 500 in the twin's own shape. |

### Handlers

A handler gets both things without any locking of its own, because it only runs inside `Exclusive`:

- **The viewer**: `auth.ViewerFrom(r.Context())`. REST puts it there before it calls the operation (an ogen handler's `ctx`), GraphQL before it executes the query (a resolver's `ctx`). It is an `orgproj.Viewer`, which is what every read takes.
- **A reader**: construct the handlers with `Twin.Reader()` (an `*orgproj.Reader`). Every read goes through `Projection.Read`, which has already made the projection current. Use it only inside the request: don't keep it in a goroutine that outlives the handler.

`TestHandlerSeesViewerAndReader` is the pattern. `graphql.New(authn, reader)` and `rest.New(clock, authn, reader)` take the reader (the organisation domain is served over both, see [GraphQL organisation domain](graphql-organisation.md) and [REST organisation domain](rest-organisation.md)). `server.New` passes `Twin.Reader()`.

A GraphQL query runs its resolvers one at a time even though gqlgen would run them in goroutines, because the twin's reads aren't safe to run concurrently; see [graphql-codegen.md](graphql-codegen.md#running-one-field-at-a-time).

## Writes

A write handler gets the viewer and the reader as a read does, plus `Twin.Writer()`, the way to append an event (the twin's one append function, never SQLite): `server.New` passes it to `rest.New` and `graphql.New`, and a handler calls `Append(viewer, payload)` inside the request's `Exclusive`, so the event is stamped with the clock's now, checked by the domains and applied before the handler reads its answer back. A request that writes has an incomplete read trace, so the agreement suite never skips or memoises it. What a handler must do, in order, and the shared pieces it does it with, are in [event log: writes](event-log.md#writes); the decision is in [writes now](writes-now.md). Implemented: `POST /orgs/{org}/repos`, `POST /user/repos`, `DELETE /repos/{owner}/{repo}` and `createRepository` ([REST organisation](rest-organisation.md#writes)).

## Control plane

`/_twin` is the harness's way to read and change the twin. It isn't GitHub's API: no credentials, no GitHub error shapes. Status, events, the clock, dropped events and blobs are [every twin's](#the-engine).

| Endpoint |  |
| --- | --- |
| `GET /_twin/status` | `seq` (the last event recorded), `now`, `clock`, `pending` (how many events are scheduled) and `next_due` (when the first of them, or a [deadline](event-log.md#a-deadline), comes), `dropped` (count), `random_seed`, `broken` (null, or [why](#a-twin-that-is-broken)), and `refused_own` (count: more than 0 is [a fault of the twin's](#an-event-of-its-own-that-it-refuses)) |
| `GET /_twin/events` | Every event, recorded then scheduled, as JSONL: a seed that rebuilds this twin, and [always loads](event-log.md#decisions), and goes on [where its clock was](#a-saved-log). A scheduled event that something has since made invalid has `"may_drop":true`. A [broken](#a-twin-that-is-broken) twin gives its events as they were before what broke it |
| `POST /_twin/events` | Append JSONL events (blank lines skipped). A line is a saved-log line with `at` optional, so the clock stamps it, and `seq`, `may_drop` and `refused` absent, and none is [where a clock stood](#a-saved-log). Each goes through `Log.Append`, so a future `at` is scheduled: it is refused only for what is wrong with itself, not for another scheduled event |
| `GET /_twin/clock` | `{"now", "mode", "step_seconds"}` |
| `POST /_twin/clock` | `{"set": "<RFC 3339>"}` or `{"advance": "<duration>"}`, whole seconds, up to the year 9999; releases what became due and returns it in `dropped` if any were refused |
| `GET /_twin/dropped` | `dropped`: scheduled events refused when their time came, with the reason. `refused_own`: [events the twin made itself and refused](#an-event-of-its-own-that-it-refuses), each with why, and `after`, the last event before it |
| `GET /_twin/faults` | The [fault rules](faults.md) in force, oldest first, with how many calls, or webhook deliveries, each matched and faulted |
| `POST /_twin/faults` | Script a fault rule: a `fault_scripted` event, appended and answered as `POST /_twin/events` does |
| `DELETE /_twin/faults` | Clear the rules: a `faults_cleared` event |
| `GET /_twin/consistency` | The [consistency settings](consistency.md) in force: `updated_at_delay`, `mergeable_delay`, `mergeable_push_delay`, `push_visibility_delay`, `search_delay`, `issue_lists_exclude_pulls`, `anonymous_cache`, `webhook_delay`, `workflow_run_delay`, `events_delay`, `repo_setup_delay` |
| `POST /_twin/consistency` | Change some of them (`at` optional): a `consistency_set` event, appended and answered as `POST /_twin/events` does |
| `GET /_twin/actions` | Whether the twin [starts workflow runs](actions.md#the-switch) by itself (`start_runs`), the `repositories` the harness said something else of, and `not_started`: the [runs it couldn't start](actions.md#a-run-that-isnt-started), each with its event, file, commit, who refuses it, the `reasons`, and the `checks` it would have; and the `standing_dismissals`, each with how many runs it `dismissed`. [Answers about checks say so too](checks.md#a-check-that-is-missing) |
| `POST /_twin/actions` | Turn that off or on: `{"start_runs": false}`, with a `repo` for one alone (`at` optional): a `workflow_runs_set` event, appended and answered as `POST /_twin/events` does |
| `POST /_twin/actions/dismiss` | Forget [runs that weren't started](actions.md#a-run-that-isnt-started): `{"repo"}`, with a `seq`, a `path` or a `reason` for some, and `"standing": true` for those to come too: a `workflow_runs_dismissed` event. 422 if there is none |
| `GET /_twin/limits` | GitHub's limits the harness may set: `invitation_rate_limit` (null, GitHub's 50 or 500 by organisation, until it is set) and `invitation_lifetime` in seconds (default 604800, 0 for never) ([rate limits](rate-limits.md#invitations)) |
| `POST /_twin/limits` | Change one or both (`at` optional): an `invitation_limits_set` event, appended and answered as `POST /_twin/events` does |
| `GET /_twin/webhooks` | The deliveries webhooks are owed, Apps', repositories' own and organisations' own, each with its request, or why the twin can't make it, and what the consumer answered. All, or a page of them: `after`, `limit`, `state`, `bodies=false` ([webhooks](webhooks.md#driving-it)) |
| `POST /_twin/webhooks/deliver` | Send what is due, one by one, until nothing is: `{"max", "from_sequence"}`, both optional. Answers what was sent and whether all is `settled`; 409 on a wall clock or while another runs, 503 if it was cut short ([webhooks](webhooks.md#driving-it)) |
| `POST /_twin/webhooks/wait` | Answer once every delivery is settled, or an event of a type has come: `{"settled": true}` or `{"until": {"type", "after"}}`, with `timeout` in real seconds. 408 if it passes, 409 if a blocked delivery means it never settles ([webhooks](webhooks.md#driving-it)) |
| `POST /_twin/actions/token` | Give a job of a workflow run that is in progress its `GITHUB_TOKEN`: `{"job": <ID>}`, and `token` for a string of your own. 201 with `token`, `expires_at`, `permissions`, `repository` and `job`; 422 for a job that isn't running or has one ([job tokens](actions.md#job-tokens)) |
| `GET /_twin/actions/job?job=<ID>` | A job of a workflow run as GitHub hands it to a runner: its workflow file, and the contexts `github`, `inputs`, `vars`, `secrets`, `needs`, `matrix` and `strategy` with what the twin doesn't know of them named: [handing a job to a runner](actions.md#handing-a-job-to-a-runner). It reads, and appends nothing. 422 for a job that isn't there, and for one of a run that the twin didn't start from a file |
| `GET /_twin/actions/artifacts?job=<ID>` | What the jobs of the job's workflow run have left, the newest first, each with a link to its archive: [artifacts](actions.md#artifacts). It reads, and appends nothing. 422 for a job that isn't there |
| `POST /_twin/actions/artifacts` | Have a job that is in progress leave an artifact: `?job=<ID>&name=<name>`, and `retention_days`, with the zip as the body, 32 MB at most. 201 with `id`, `name`, `digest`, `size_in_bytes`, `expires_at`, `repository` and `job`; 422 for what [can't be one](actions.md#artifacts) |
| `GET /_twin/blobs` | `{"blobs": [{"digest", "size", "inline"}]}`: each [blob](packages.md#the-blob-store) the log names, once, in the log's order. One that isn't `inline` has to be moved beside `GET /_twin/events` |
| `GET /_twin/blobs/{digest}` | A stored blob's bytes, or a `Range` of them, whether or not the log names it. 404 if it isn't there |
| `PUT /_twin/blobs/{digest}` | Store the body, of any size: 201 `{"digest", "size"}`. 422 if it isn't the digest's, 400 for a digest that isn't `sha256:` and lowercase hex |

`POST /_twin/events` is atomic: every line is decoded and the whole batch is rehearsed on a rehearsal log (`Log.AppendBatch`: the recorded events on domains of its own, a copy of the schedule and of the clock), and if any line is bad nothing is appended, the clock doesn't move, and the answer is `{"message", "line", "appended": []}` naming the first bad line (1-based, blank lines counted). Blank lines, including a trailing newline and CRLF, are skipped in POST bodies and in seed files, as JSONL tools leave them. Statuses: 400 for a line or body that can't be understood (JSON, unknown fields, a `seq`) and a bad duration or time (one past the year 9999 too), 422 for an event the log refuses (reference, rule, duplicate, timestamp order), 409 for a clock that can't move that way (backwards, a wall clock), 413 over 32 MiB (a blob has no limit), 500 for a twin fault.

## When the twin is at fault

### An event of its own that it refuses

The twin makes events itself: a workflow's jobs, a merge that was waiting, a timeout, what a runner rule does. If it then refuses one, it drops that and goes on ([how](event-log.md#one-that-is-refused)). `refused_own` in `GET /_twin/status` is then more than 0, and something didn't happen that should have: a job that isn't over, say. Assert that it is 0 at the end of a test, and report one that isn't, with the event and its reason from `GET /_twin/dropped`. The world is otherwise sound, and saves and loads as it is.

### A twin that is broken

If the projection fails on an event, the twin can't get past [a fault of its own](event-log.md#one-that-is-refused), or it panics as it checks or applies an event, the log is broken for good (`eventlog.ErrBroken`). The twin doesn't keep serving the stale projection: it logs the cause once, and every API request and control write answers 500 `{"message": "twin broken: ...", "status": "500"}` with the cause. `GET /_twin/status` still works and shows `broken`.

**To get the world back**, save it and start another twin from it. What broke the twin isn't among its events, and those before it are sound:

```sh
curl localhost:8080/_twin/events > saved.jsonl    # works on a broken twin too
github-twin -seed-file saved.jsonl
```

- **A panic**: the message has what it was and where in the code. One of a handler's own, outside the log, ends its request and nothing else.
- **A write broke it**: the world is as it was before that write. Don't send it again.
- **A scheduled event did**: it is the line whose `seq` is one more than the one that `status` shows. It breaks the next twin too, so take the line out, and the `seq` of those after it, which is optional.
- **Something the twin does by itself did**: the message names it and the event it came after. It happens again as that line is loaded. Take out the end of the log from that event on, or, for what time brings on, start the clock before it (`-clock manual -clock-start`) and change what calls for it: end the job that would time out.

Please report it with the log.

## Decisions

- **The binary is `github-twin`**, flags with environment fallbacks. The environment is a convenience for containers; every flag is documented above.
- **One mutex**, over a goroutine that owns the twin (above), and never held while the twin calls an App.
- **Tokens are `token_issued` events** in the organisation domain, not a side table or flag, so they replay, can be future-dated, can be issued mid-run, and a log is the whole fixture. The alternative, a `-tokens` flag or file, would be state outside the log, which only [blobs](packages.md#the-blob-store) are.
- **The default clock start comes from the seed**, so a seed is fully visible unless the harness asks otherwise. A fixed default would silently schedule a seed dated after it.
- **A broken twin answers 500, not 503**, so a consumer's retry logic doesn't treat it as a transient fault and hide it.
- **Authentication is by the credential, before the version and before the body**, in the order GitHub does it (table above).

## Not yet

- Scope enforcement beyond what the persona tokens show ([token scopes](#token-scopes)). Rate-limit and cache headers are [rate limits](rate-limits.md).
- A user's token expiring, and Basic auth ([backlog](../tasks/backlog/token-lifecycle.md)); user-to-server App tokens and a narrower App recorded ([github-app-auth](../tasks/backlog/github-app-auth.md)).
- A request log (which would put fault firings in the record too).
