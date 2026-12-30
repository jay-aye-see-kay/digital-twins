# Server

> How the twin binary serves GitHub's GraphQL and REST APIs and the `/__control` control plane: the one lock that serialises the twin, how a bearer token becomes a viewer, and how handlers get the viewer and a reader.

## Running it

    go run ./cmd/github-twin --seed-file world.jsonl
    go build -o github-twin ./cmd/github-twin    # or build it

| Flag | Environment | Default |  |
| --- | --- | --- | --- |
| `--addr` | `GITHUB_TWIN_ADDR` | `127.0.0.1:8080` | Listen address. The control plane has no authentication, so keep it on loopback unless the network is the test's own |
| `--seed-file` | `GITHUB_TWIN_SEED_FILE` | none | JSONL events loaded at startup, all or nothing: a bad line fails startup with its line number. A seed whose first line is `{"extends":"<file>"}` is loaded after that file's events, found relative to its own ([how a story file is read](base-world.md#how-a-story-file-is-read)) |
| `--clock-start` | `GITHUB_TWIN_CLOCK_START` | the last event in the seed, or `2026-01-01T00:00:00Z` with none; with `--clock-run`, the machine's time | When the clock starts. One before the seed's end starts there |
| `--clock-step` | `GITHUB_TWIN_CLOCK_STEP` | `1s` | How far a clock that doesn't run moves for each write. With `0` it moves only when [told](#the-clock) |
| `--clock-run` | `GITHUB_TWIN_CLOCK_RUN` | `false` | The clock runs, as real time does, from where it starts: for an agent, or a person, using the twin interactively. [`/__control/clock`](#the-clock) lets it run later |
| `--from-snapshot` | `GITHUB_TWIN_FROM_SNAPSHOT` | none | A [snapshot](#snapshots) to start from, which brings its own world, clock and random source. So none of the flags of those goes with it, and their variables are passed over |
| `--db-in-memory` | `GITHUB_TWIN_DB_IN_MEMORY` | `true` | With `false` the world is in a scratch file, for one that may be larger than memory |
| `--db-dir` | `GITHUB_TWIN_DB_DIR` | the system's temporary directory | Where the twin has its scratch files, in a directory of its own: that database, snapshots on their way, and the repositories that git serves. Removed on exit, but not if the process is killed |
| `--api-url` | `GITHUB_TWIN_API_URL` | the origin each request reached; in a webhook's payload, the address listened on | Origin API URLs in REST bodies and `Link` headers are rooted at, such as `http://twin:8080`, for a twin behind a proxy that rewrites the host ([REST organisation domain](rest-organisation.md#decisions)) |
| `--random-seed` | `GITHUB_TWIN_RANDOM_SEED` | `1` | Seed of the random source, printed at startup. A twin of the same log and seed mints the same tokens next ([how](event-log.md#clock-and-randomness)) |
| `--webhook-allow` | `GITHUB_TWIN_WEBHOOK_ALLOW` | none | Comma-separated `host[:port]` targets that [webhook deliveries](webhooks.md#outbound-access) may be sent to besides loopback, such as `app:3000` |
| `--container-addr`, `--npm-addr` | `GITHUB_TWIN_CONTAINER_ADDR`, `GITHUB_TWIN_NPM_ADDR` | none: not served | Listen addresses of the [package registries](packages.md#origins), each an origin of its own, such as `127.0.0.1:8082` and `127.0.0.1:8083` |
| `--container-url`, `--npm-url` | `GITHUB_TWIN_CONTAINER_URL`, `GITHUB_TWIN_NPM_URL` | the origin each request reached | Origin that what a registry's client follows is rooted at, such as `https://ghcr.io`: the container registry's is in the `realm` of its [challenge](packages.md#signing-in) and in a [blob's redirect](packages.md#where-blobs-come-from), and in the `Location` a [push](packages.md#pushing) goes on at. Nothing follows npm's yet |
| `--registry-tls-cert`, `--registry-tls-key` | `GITHUB_TWIN_REGISTRY_TLS_CERT`, `GITHUB_TWIN_REGISTRY_TLS_KEY` | none: plain HTTP | PEM files of the certificate and key both registries serve HTTPS with. Both or neither. The twin [never makes one](packages.md#reaching-it) |

A flag beats the environment, which beats the default. Nothing reads the machine's time but a clock that runs, as [`buildkite-twin`'s does by default](buildkite.md#rate-limits): the default start is derived from the seed, never from the machine, so a run replays exactly from its seed file, flags and the requests it receives. [A saved log](#a-saved-log) replays what was recorded, from where its twin's clock was. The binary is `github-twin` (`cmd/github-twin`), named for the service, as `buildkite-twin` and `npm-twin` are.

### A saved log

`GET /__control/events` is every event, and [always loads](event-log.md#decisions) to the same world, which goes on from where the clock was:

```sh
curl -s localhost:8080/__control/events > saved.jsonl
github-twin --seed-file saved.jsonl
```

**A line says where that is**, behind what has happened and before what is scheduled: `{"seq":0,"at":"2026-04-13T08:00:28Z","actor":"twin","type":"clock_stood","payload":{}}`. It is no event, and is left out if the last line has that very time.

- **`--clock-start` beats it**, and a clock that runs takes no notice of it. On either, what was scheduled for before then has happened.
- **To put events behind a saved log**, take the line out, or what is dated after it waits for the clock. `POST /__control/events` refuses it, by name, as it does a `seq`. For the number of the last event, ask `GET /__control/status`: the last line may be this one.
- **A log without it**, a seed or one that v0.0.8 saved, starts at its last line's time, and so with everything in it done. So does one of a [broken](#a-twin-that-is-broken) twin, as time may be what broke it.

The two twins then answer alike and save the same bytes (`TestASavedLogGoesOnFromItsClock`), every twin's: the flags are the same, but that `buildkite-twin` has to be told `--clock-run=false` too. New tokens are none that the log has. What only requests move isn't in a log: the [rate-limit budgets](rate-limits.md) spent, how often a [fault rule](faults.md) matched, and a container upload that isn't finished.

## Pointing gh at the twin

The [gh CLI](https://cli.github.com) works against the twin unchanged. gh treats the host `github.localhost` as plain HTTP to `api.github.localhost` on port 80 (REST at `/`, GraphQL at `/graphql`), and Go's HTTP client sends `api.github.localhost` through `HTTP_PROXY`, since Go bypasses the proxy only for a literal `localhost` or a loopback IP. So with the twin on any port, and no root access or `/etc/hosts` change:

```sh
github-twin --addr 127.0.0.1:8090 --seed-file internal/world/base.jsonl    # or: mise run gh-twin
unset GITHUB_TOKEN GH_ENTERPRISE_TOKEN GITHUB_ENTERPRISE_TOKEN
export GH_HOST=github.localhost GH_TOKEN=fake-token-alice GH_CONFIG_DIR="$(mktemp -d)" \
       HTTP_PROXY=http://127.0.0.1:8090 http_proxy=http://127.0.0.1:8090 \
       HTTPS_PROXY=http://127.0.0.1:9 https_proxy=http://127.0.0.1:9 \
       GH_NO_UPDATE_NOTIFIER=1 GH_PROMPT_DISABLED=1
gh auth status --hostname github.localhost
```

- The twin gets absolute-form proxy requests with `Host: api.github.localhost`, so the URLs it writes are rooted there, which is what gh expects.
- **Never reach GitHub by accident.** Without `--hostname github.localhost`, `gh auth status` also sends the token to `api.github.com`. A fresh `GH_CONFIG_DIR` keeps this machine's own gh logins out, unsetting the other token variables keeps a real token out, and `HTTPS_PROXY` on a closed port makes any stray HTTPS request fail at once.
- **Token scopes.** gh prints `Token scopes` only for a token that starts `gho_` or `ghp_`. The base world's `fake-token-*` tokens log in without that line; issue a `gho_` one through `POST /__control/events` (`token_issued`, above) to see it. The gh test does.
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
    mux -->|"/__control/..."| ctl["engine/control, and control.go<br/>no credentials"]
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

- `internal/engine` is the log, the clock and the projection behind the one lock, for any twin ([below](#the-engine)). `internal/twin` is GitHub's: its domains and projection, the webhooks, the feed, the fault counts and the budgets.
- `internal/blob` is the bytes that writes name by digest, in chunks of the state ([packages](packages.md#the-blob-store)).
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
| `/__control`'s status, events, clock, dropped and refused events and blobs, and the reading of a request's body before the twin is held (`internal/engine/control`); the `Date` of every answer (`internal/engine/dated`) | `control.Routes`: the rest |
| [Answering without holding the twin](#answering) for as long as a client takes, and the root of the addresses in an answer (`internal/engine/origin`) | Its routes, and the shape of its own 500 |
| The signature of an address that needs no credential, by a key from the seed (`internal/engine/signed`) | What is signed, how it is written, and when it ends |
| [A command's](#a-twins-command) flags for the seed and the clock, and its stop (`internal/engine/command`) | The rest of its flags, and its origins |
| A story's log and the cursor that dates its events (`internal/engine/storyline`) | The builder: who does what, in the service's words |

- **`engine.New` returns two things.** The `Shell`, which anybody may use: each method takes the lock. And `Held`, for the package that makes the twin alone: what is right only while the lock is held (append, wake, look at the log), and the lock itself for a call that must let go between two holds. So the server can't reach the log past the append function.
- **Fault rules and consistency settings are at `/__control/faults` and `/__control/consistency` in every twin, in its own words.** What a rule matches and does, and what can lag, are the service's: GitHub's stay in `faultdomain` and `consistdomain`. What is the same is that each is an event the harness causes, and `control.Causes`, `Clears` and `Reads` make such an endpoint.
- **Runner rules are at `/__control/runners`** in a twin that has jobs, the same in each but for how a job ends: [runners](runners.md).
- **The harness is `twin` in every log** (`eventlog.HarnessActor`).
- **An event only the twin records** (an attempt at a delivery) says so itself, as an `eventlog.SelfRecorded`: a seed may have it, `POST /__control/events` may not.
- **A lint rule keeps them apart** (depguard in `.golangci.yml`): the engine imports no twin, `internal/buildkite` and `internal/npm` nothing of another twin's, and nothing else imports them. Two packages are beside the engine for any twin: `internal/npmdoc`, [what npm's protocol says](npm.md#npms-documents), and `internal/restdesc`, which reads a description of a REST API for a generator and holds bodies against it. Neither imports a twin.
- **The goroutine that works while the clock runs is [the outbox's](#the-outbox)** (`KeepDelivering`). In a twin without one, what falls due is made by the next request.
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
- **`origin.Blob(store, digest, header)`** opens a blob and is the `Answer` that streams it, or the `Range` asked for; `Whole` gives all of it and speaks of no ranges. It reads a chunk at a time, and holds the twin for that alone; nothing deletes a blob, so what is written meanwhile doesn't end the stream.
- **GitHub's API has a wrapper of its own** (`exclusive`), around the same `Buffer`: its headers, faults and shared cache are worked out holding the twin.
- **`control.Beside(api, control)`** is how an API and `/__control` share an origin, with every path as it was asked for. GitHub's has an `http.ServeMux`, which cleans one first.

`toy_origin_test.go` has the doorbells film who rings: a client that reads a long film slowly holds nobody up.

### A twin's command

- **`command.Seeded`** is `--seed-file`, `--clock-start`, `--clock-step` and `--clock-run`, read with the command's own flags. A command whose clock runs by default sets `ClockRun` first; a step is refused of one that runs. Each falls back to a variable behind the twin's prefix (`command.Env`). `command.Usage` has the help write flags with two hyphens.
- **`command.Worlds`** are what stands on a database, one after another: the command gives a function that makes a `World` (the twin, a handler for each origin, and who sends the webhooks) of its flags or of [a snapshot](#snapshots), and a restore calls it again. So whatever a server or a twin keeps, or draws from the seed as it is made, is right after one. It has `/__control/snapshot` too.
- **`engine.Version`** is the release it was built as.
- **`command.Serve`** serves each origin until the command is told to stop or one of them fails. When it returns no handler is running, so the twin and its files can be closed.
- **`Server.Grace`** is how long the requests in progress have to finish. What is left after it is cut off, and the command says so. An origin that streams has none, as a transfer can take minutes.
- **`Server.Interrupts`** ends those requests' contexts at once, for an origin where one can wait (`/__control/webhooks/wait`). It is on for all of GitHub's. A request whose body comes after the stop is then a 500 of the twin's; in Buildkite's twin, which has nothing that waits, it is answered.

### The outbox

`internal/engine/outbox` is the calls a twin owes others because of its events: a webhook, or a request to another service's API with a token. A twin that owes none doesn't make one. How calls are frozen, sent, replayed, faulted and waited for is the same for every twin, and is in [webhooks](webhooks.md#the-decision).

| The outbox has | A twin gives |
| --- | --- |
| Each call's ID, state and attempt, and the checks of an attempt as a log is loaded | `Rules.Owes`: the calls an event causes, each a URL, headers, body, due time and maybe a stamp, or the reason it can't be made |
| Sending: one at a time, on every clock, to [allowed](webhooks.md#outbound-access) targets, and an `Outcome` in no service's words | `Rules.Attempt`: the event that records an outcome, in a type and words of its own. `Config.Timeout`: how long an answer may take |
| What each [effect](webhooks.md#faults-and-disorder) does | `Call.Fault`: which calls, by its own fault rules |
| `/__control/webhooks`, `deliver` and `wait` | `Routes(show)`: a call as its JSON shows it |

- **Its calls are rows** of the table `calls`, written in the transaction of the write that owes them, so an image has them. Only which one is being sent is in memory: an image has that as owed. It plugs in by `Around`, and `Begin` gives it the twin once `engine.New` has returned.
- **A signature is a header.** It is made with the body, as the call is derived. One over the time of sending is `Rules.Stamp`'s, headers made as the call is taken to be sent, off the twin's clock: [Buildkite's](buildkite.md#the-request) are.
- **What a failure leads to is a rule like any other.** An attempt is an event, and `Owes` is asked about it too: GitHub's owes nothing for one. There is no setting for retries.
- **One twin has one outbox**, whatever kinds of calls it owes: `Call.About` tells them apart, and one is in flight at a time across all.

`internal/engine/control/toy_outbox_test.go` has the doorbells call a chime, signed with the time it is sent, and an API, with a token.

## Concurrency

**One mutex, held for the whole of every operation that touches the twin.** The log, clock, projection and random source are single-writer, and some reads change state (a clock that runs moves, a read makes what is due), but net/http runs handlers on many goroutines. So:

- An API request runs inside `Twin.Exclusive`: it takes the mutex, makes the twin current (releases what the clock has reached) and refuses if the twin is broken, counts the request against the [fault rules](faults.md) (one that fires answers instead of the handler), then runs the handler. The handler may use the reader, the clock and the random source freely, and sees one consistent state for the whole request: nothing can land between its reads.
- Each control-plane operation (`Append`, `SetClock`, `AdvanceClock`, `Status`, `Save`, `Dropped`) takes the same mutex.
- **Nothing holds it over the network.** `POST /__control/webhooks/deliver` (`Twin.Deliver`) takes it to take the next [webhook delivery](webhooks.md#sending-and-settling), lets go, posts it, and takes it again to record the answer. The App's handler can therefore use either API, git and the control plane before it answers, and each of its requests takes the mutex as any does. The one thing it can't do is `deliver`: that is refused (409) while one is running, not waited for.
- **One goroutine.** `Twin.KeepDelivering` sends the deliveries as they fall due while the clock runs, and sleeps while it doesn't, by the same steps as `deliver`, and is one more writer that takes the mutex. The command starts it once the twin is made and waits for its end before it closes the twin, so nothing outlives the server; the `twin` package starts nothing itself, so a test runs and stops it as the command does. While nothing is due it sleeps until an event is recorded or scheduled, a delivery is blocked or the twin breaks (`Held.Changes`, closed under the mutex by whoever made the change), or until the next due time, by a timer from `internal/clock`. That also releases a scheduled event, or a [deadline](event-log.md#a-deadline), on time when nobody is asking for anything. What it does depends on real time and the App, as anything on a wall clock does: the saved log is what replays.
- **A wait holds nothing.** `POST /__control/webhooks/wait` (`Twin.Wait`) takes the mutex to look, and sleeps on the same `Changes` between looks. It doesn't poll.
- **A blob is streamed a chunk at a time.** The [blob store](packages.md#the-blob-store) takes the mutex for each 256 KiB, and never while the client's end is waited for: a blob can be 10 GB.
- **A log's, an artifact's or a release asset's download is sent without it.** `/_logs/`, `/_artifacts/` and [`/_release-assets/`](domain-releases.md#downloads) take the mutex to find what a link to [a log](actions.md#logs) or [an artifact](actions.md#artifacts) leads to, and let go before they read and send that.
- **A registry request takes two steps** ([packages](packages.md#origins)). It is decided inside `Exclusive`, and what was decided then streams either way, taking the mutex for each chunk alone, so a client half way through a 10 GB layer holds nothing up. The decision can't reach the client: it has no `ResponseWriter`, and the body is an error to read. It mustn't start a second one inside itself, which would wait for ever.
- **`Date` is the simulated clock's now** on every answer of every origin, read as the answer is sent (`internal/engine/dated`), so after a write has stepped the clock. An answer from the [shared cache](consistency.md#the-shared-cache) keeps its first. net/http answers `OPTIONS *` itself, with the machine's.
- **A request's body is read whole before the lock is taken** (`control.ReadBody`, up to 32 MiB; an artifact's and a registry's aren't, as above), so a client that sends one slowly holds only itself up.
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
- **A GitHub Actions job's token** has an event of its own, `job_token_issued`, and the control plane's `POST /__control/actions/token` appends it: [job tokens](actions.md#job-tokens). No `token_issued` makes one.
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
- **Suspended installations.** The App suspends its installation with `PUT /app/installations/{id}/suspended` and its JWT (204; 404 for one that isn't its own), and lifts that with `DELETE`. An owner of the organisation does both on github.com, so it is [`suspended`](#apps-and-installations) of `PUT /__control/apps/{slug}/installations/{account}`, or in a seed `app_installation_suspended` and `app_installation_unsuspended`, `{"app", "org"}`. The installation stays, is listed, and has `suspended_at` and `suspended_by` wherever it is read. "The app's access to the GitHub API or webhook events is blocked for that account" (the pinned description), so none of its tokens works and none can be made, but GitHub's words for that aren't documented: REST, GraphQL, git and the registries answer 501 by name, without looking at what is asked. A token made before works again afterwards, until its hour is over. The App's own operations, with the JWT, go on. A seeded event that names a suspended `installation` is refused; one that names none isn't checked. All of it is believed, with [open questions](webhooks.md#open-questions) W160 to W167; the deliveries are in [webhooks](webhooks.md#who-gets-a-delivery).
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

`/__control` is the harness's way to read and change the twin. It isn't the service's API: no credentials, none of its error shapes. It has only what no reasonable call of the API can do, and one shape in every twin:

- **Settings** are read with `GET` and changed with `PUT`. What a `PUT` leaves out stays as it is.
- **Rules** are listed with `GET`, added to with `POST` and cleared with `DELETE`.
- **Whatever changes something answers as a `GET` of the same path then would.** A body's unknown field is a 400.
- **What the service has itself**, a person or an App, is [made or changed with `PUT`](#setting-a-world-up) and read over the service's API.
- **What a twin has nothing of isn't there**: a 404 that says so.

| Endpoint | In |  |
| --- | --- | --- |
| `GET status` | all | [How the twin stands](#status) |
| `GET`, `POST clock` | all | [The clock](#the-clock) |
| `GET`, `PUT snapshot` | all | The world as a file, and [back](#snapshots) |
| `POST events` | all | Do writes, a line of JSON each, until [413](../tasks/ready/413-no-more-events.md): all of them or none. `at` is optional and moves the clock there first, and there is no `seq`. The answer names the first bad line |
| `GET`, `PUT rate-limits` | GitHub, Buildkite | `{"enabled": false}`: from then on no request spends anything and none is refused for it, and every budget reads full. Turned on again they are full, so off and on is the reset. On by default |
| `GET`, `POST`, `DELETE runners` | GitHub, Buildkite | [Who runs a job, and how it ends](runners.md) |
| `GET webhooks`, `POST webhooks/deliver`, `POST webhooks/wait` | GitHub, Buildkite | [The deliveries owed](webhooks.md#driving-it) |
| `GET`, `POST`, `DELETE faults` | GitHub | [Scripted failures](faults.md) of requests and of webhook deliveries |
| `GET`, `PUT consistency` | GitHub, npm | What is shown late: [GitHub's](consistency.md), and [when npm's counts land](npm.md#when-a-day-lands) |
| `PUT users/{login}`, `PUT orgs/{login}` | all | Accounts, in each service's words: [GitHub's](#accounts), [Buildkite's](buildkite.md#setting-a-world-up), where a user is an email address, and [npm's](npm.md#setting-a-world-up) |
| `PUT orgs/{slug}/agents/{agent}` | Buildkite | [An agent](buildkite.md#setting-a-world-up) that connects, or goes |
| `POST downloads` | npm | [How often a package was downloaded](npm.md#telling-them) on each of some days |
| `PUT apps/{slug}`, `PUT` and `DELETE apps/{slug}/installations/{account}` | GitHub | [Apps](#apps-and-installations), with a private key and tokens |
| `POST repos/{owner}/{repo}/push` | GitHub | [A push without git](#a-push) |
| `PUT packages/{package_type}/{owner}/{package_name}` | GitHub | [A package's settings](#a-package), and its downloads |
| `POST repos/{owner}/{repo}/check-runs/{check_run_id}/request-action` | GitHub | Somebody presses a button that the check run shows on github.com: `{"as": "ada", "identifier": "fix"}`. Its App [hears of it](webhooks.md#events) |
| `GET`, `PUT actions` | GitHub | Whether the twin [starts workflow runs](actions.md#the-switch) by itself (`start_runs`, with a `repo` for one alone), and the [runs it couldn't start](actions.md#a-run-that-isnt-started). [Answers about checks say so too](checks.md#a-check-that-is-missing) |
| `POST actions/dismiss` | GitHub | Forget [those](actions.md#a-run-that-isnt-started): `{"repo"}`, with a `seq`, a `path` or a `reason` for some, and `"standing": true` for those to come too. 422 if there is none |
| `GET`, `PUT limits` | GitHub | [Limits on invitations](rate-limits.md#invitations): `invitation_rate_limit` (null, GitHub's 50 or 500 by organisation, until it is set) and `invitation_lifetime` in seconds (default 604800, 0 for never) |
| `POST actions/token` | GitHub | Give a job that is in progress its `GITHUB_TOKEN`: `{"job": <ID>}`, and `token` for a string of your own. 201 with `token`, `expires_at`, `permissions`, `repository` and `job`; 422 for a job that isn't running or has one ([job tokens](actions.md#job-tokens)) |
| `GET actions/job?job=<ID>` | GitHub | A job as GitHub hands it to a runner: its workflow file, and the contexts `github`, `inputs`, `vars`, `secrets`, `needs`, `matrix` and `strategy`, with what the twin doesn't know of them named ([handing a job to a runner](actions.md#handing-a-job-to-a-runner)). 422 for a job that isn't there, or of a run that the twin didn't start from a file |
| `POST actions/job` | GitHub | What a job's runner says of it: `{"repo", "run"}`, with a `status`, a `conclusion`, `steps`, `outputs`, a `log`, a `runner` and an `environment_url`, as far as it knows them. It is how [`github-runner`](actions-runner.md) reports |
| `GET actions/artifacts?job=<ID>` | GitHub | What the jobs of the job's run have left, the newest first, each with a link to its archive ([artifacts](actions.md#artifacts)) |
| `POST actions/artifacts` | GitHub | Have a job that is in progress leave an artifact: `?job=<ID>&name=<name>`, and `retention_days`, with the zip as the body. 201 with `id`, `name`, `digest`, `size_in_bytes`, `expires_at`, `repository` and `job`; 422 for what [can't be one](actions.md#artifacts) |

Each is behind `/__control/`. A refusal is `{"message"}`: 400 for a body that can't be understood, 409 for a clock that would go back, 413 over 32 MiB, 422 for a write that the twin's own rules refuse, 500 for a fault of the twin's.

### Setting a world up

A script sets a world up with the service's own API, and with these for what that has no operation for: what people do on github.com's pages, and what GitHub does itself. [Buildkite's twin](buildkite.md#setting-a-world-up) and [npm's](npm.md#setting-a-world-up) are the same, with less of their own. This makes a repository with a pull request, and a review bot that hears of it:

```sh
twin=http://localhost:8080
put() { curl -sSf -X PUT "$twin/__control/$1" -d "$2"; }
api() { curl -sSf -H "Authorization: Bearer $1" "$twin/$2" -d "$3"; }

put users/ada '{"name": "Ada", "tokens": {"ada-token": {"scopes": ["repo", "admin:org"]}}}'
put orgs/initech '{"owner": "ada"}'
api ada-token orgs/initech/repos '{"name": "web", "auto_init": true}'
curl -sSf $twin/__control/repos/initech/web/push -d '{"as": "ada", "branch": "fix", "from": "main",
  "commits": [{"message": "Fix it", "files": {"src/a.ts": "let a = 1\n"}}]}'

put apps/critic '{"owner": "initech", "name": "Critic", "external_url": "https://critic.test",
  "permissions": {"metadata": "read", "pull_requests": "write"}, "events": ["pull_request"],
  "webhook": {"url": "http://localhost:3000/", "content_type": "json", "secret": "not-a-secret"}}'
put apps/critic/installations/initech '{"tokens": {"critic-token": {}}}'

api ada-token repos/initech/web/pulls '{"title": "Fix it", "head": "fix", "base": "main"}'
```

- **A `PUT` makes what isn't there**, and changes what is. It changes the members it is given: `""` empties a text, and `null` takes away what is under a name (a token, a file, somebody's access). The same `PUT` twice is no mistake.
- **All of it or none**: one that is refused, a 422, leaves nothing.
- **It is done by who would do it**: the user, the first owner of the organisation, or GitHub. So webhooks go out as they would, with that sender. Register an App last, and all it is sent is a `ping` and its installation.
- **What is said once**, as something is made, may be told again and not changed: a 422 names it.
- **It answers with the IDs**, which the service's API can't be asked for before, or a 204 if it has none. Members of an organisation are the API's: the owner invites, and the user accepts.

#### Accounts

| `PUT users/{login}` |  |
| --- | --- |
| `name`, `email`, `bio`, `company`, `location`, `blog`, `twitter_username`, `hireable`, `pronouns` | The profile, in `GET /users/{username}`'s words |
| `time_zone` | Where GitHub last knew them to be, such as `Europe/Vienna`: some times are [shown in it](rest-organisation.md) |
| `emails` | A list in `GET /user/emails`' shape: `email`, `primary`, `verified`, and `visibility` (`public` or `private`) for the primary one. Each is added, or changed if it is there |
| `two_factor` | `off`, `sms` or `secure` (an app, a key or a passkey) |
| `flagged` | Whether GitHub holds them for spam |
| `tokens` | By the token's own string, `{"scopes": [...]}`: any word, never a real one |

| `PUT orgs/{login}` |  |
| --- | --- |
| `owner` | Who makes it. Needed for a new one |
| `plan` | `name`, `space`, `private_repos` and `seats`, as `GET /orgs/{org}` has them |
| `default_repository_branch`, `two_factor_requirement_enabled`, `members_can_change_repo_visibility`, `members_can_delete_repositories`, `members_can_delete_issues`, `members_can_invite_outside_collaborators`, `members_can_create_teams`, `members_can_view_dependency_insights`, `readers_can_create_discussions`, `display_commenter_full_name_setting_enabled` | The settings that `GET /orgs/{org}` shows and its `PATCH` can't change |
| `members_can_publish_public_packages`, `members_can_publish_private_packages`, `members_can_publish_internal_packages`, `packages_inherit_access` | Its settings [for packages](packages.md#who-may-do-what), whose names are the twin's own |

Both answer `{"id", "login"}`.

#### Apps and installations

`PUT apps/{slug}` takes `owner`, `name`, `description`, `external_url`, `public`, `permissions` and `events` as `GET /apps/{slug}` has them, and `webhook`, with `url`, `content_type`, `secret` and `insecure_ssl` as `PATCH /app/hook/config` has them, and `active`. A new App has an owner, a name and an `external_url`. Those, `description` and `public` stay as they were registered, and an App registered without a webhook gets none later.

It answers `{"id", "slug", "client_id", "pem"}`. `pem` is the private key [to sign its JWTs with](#apps), on the twin's clock, and is made from the slug, so it is always the same.

| `PUT apps/{slug}/installations/{account}` |  |
| --- | --- |
| `repositories` | The names of those it is on. A new installation is on all if there are none |
| `repository_selection` | `all`, to have it on all again |
| `permissions` | What it holds: for a new one, all that the App asks for. If the App asks for more later, this is an owner accepting it |
| `suspended` | Whether an owner has suspended it |
| `tokens` | Installation tokens by their own strings, with no JWT and no end: `{}`, or narrowed to `permissions` and `repositories` |

It answers `{"id"}`. `DELETE` uninstalls it, with its tokens.

#### A push

`POST repos/{owner}/{repo}/push` is a push by the user `as`, in every way: refused by [protection](domain-branch-protection.md#what-a-rule-does-to-a-branch), starting workflows, sending webhooks.

- **`branch`** is where to. One that isn't there begins at the branch `from`. `"force": true` has one that is there begin at `from` again.
- **`commits`** have a `message` and `files` by path: a text, `null` to delete it, or `content` with an `encoding` (`base64`) and a git `mode` (`100755` for a program). `author` and `committer` have a `name`, an `email` and a `date`, and are the user, now, unless told.
- **It answers `{"commits"}`**, their SHAs in order.

Everything else of git is one call of the API: a branch, a tag, a merge.

#### A package

`PUT packages/{package_type}/{owner}/{package_name}`, once it was published, by `container` or `npm` and the name that GitHub's API has. `204` and no answer.

| Member |  |
| --- | --- |
| `visibility` | `public`, which can't be undone, `private` or `internal` |
| `repository` | The one it is linked to, `"initech/web"`, or `null` |
| `inherit_access` | Whether its access is that repository's. Either way what was given is gone |
| `users`, `teams` | Who has which role: `{"ben": "write", "cleo": null}` |
| `downloads` | How often each version was downloaded in all, which only rises: `{"1.0.0": 6000}` |

### Status

```json
{
  "version": "v0.0.11",
  "seq": 316,
  "clock": { "now": "2026-01-01T00:01:00Z", "running": false, "step_seconds": 1 },
  "next_due": "2026-01-01T06:00:00Z",
  "webhooks_waiting": 2,
  "refused_follow_ups": 0
}
```

- **`seq`** is the number of the last write, so whoever polls sees whether there was one.
- **`next_due`** is when time alone brings something on next (a job that expires, a schedule), or null. Move the clock there and it has happened.
- **`webhooks_waiting`** is how many deliveries keep [`wait`](webhooks.md#driving-it) from answering. npm's twin has none.
- **`refused_follow_ups`** is a fault of the twin's if it isn't 0 ([below](#an-event-of-its-own-that-it-refuses)).

### The clock

```sh
curl localhost:8080/__control/clock -d '{"advance": "720h"}'                  # by a duration
curl localhost:8080/__control/clock -d '{"set": "2026-02-01T00:00:00Z"}'      # to a time
curl localhost:8080/__control/clock -d '{"run": true}'                        # let it run from here
```

- **It only moves forward**, in whole seconds, up to the year 9999. What falls due on the way happens at its own second.
- **A simulated clock** stands still but for what these say and `step_seconds` for each write. **One that runs** goes on at the speed of real time from wherever it was, and steps for no write; the twin then sends webhooks by itself. So tell a history on a simulated clock, and let it run.
- **Nothing stops one that runs**, and `advance` and `set` move it as they do the other.

### Snapshots

```sh
curl localhost:8080/__control/snapshot > base.db      # dump
curl -T base.db localhost:8080/__control/snapshot     # put this twin back there
github-twin --from-snapshot base.db                   # start others there, as many as you like
```

**What comes after a restore is what came after the dump**: the same answers, IDs, new tokens and webhooks, whatever happened between. The time comes back too, and whether the clock runs. A `PUT` answers as `GET status` then would.

- **For the very build that made it.** Any other build refuses it (422) and says which one made it, as it does what is no snapshot. The world then stays as it was.
- **A `PUT` makes a new world beside the old one, and then takes its place.** A request that is on its way ends in the world that it came to, so nothing of it is in the new one. `webhooks/deliver` and `webhooks/wait` give up with a 503. A webhook that was being sent as the snapshot was made is owed in it.
- **A dump holds the twin while the file is written**, not while it is sent. On its way, either way, a snapshot is a file and not in memory.
- **A webhook that is owed has the address in it that the twin had** when it was caused. If the next twin listens elsewhere, give both the same `--api-url`.

It is SQLite, but its tables are nobody's to rely on.

## When the twin is at fault

### An event of its own that it refuses

The twin makes events itself: a workflow's jobs, a merge that was waiting, a timeout, what a runner rule does. If it then refuses one, it drops that and goes on ([how](event-log.md#one-that-is-refused)). `refused_follow_ups` in `GET /__control/status` is then more than 0, and something didn't happen that should have: a job that isn't over, say. Assert that it is 0 at the end of a test, and report one that isn't, with what the twin's log says of it. The world is otherwise sound, and saves and loads as it is.

### A twin that is broken

If the projection fails on an event, the twin can't get past [a fault of its own](event-log.md#one-that-is-refused), or it panics as it checks or applies an event, the log is broken for good (`eventlog.ErrBroken`). The twin doesn't keep serving the stale projection: it logs the cause once, and every API request and control write answers 500 `{"message": "twin broken: ...", "status": "500"}` with the cause. `GET /__control/status` still works and shows `broken`.

**To get the world back**, save it and start another twin from it. What broke the twin isn't among its events, and those before it are sound:

```sh
curl localhost:8080/__control/events > saved.jsonl    # works on a broken twin too
github-twin --seed-file saved.jsonl
```

- **A panic**: the message has what it was and where in the code. One of a handler's own, outside the log, ends its request and nothing else.
- **A write broke it**: the world is as it was before that write. Don't send it again.
- **A scheduled event did**: it is the line whose `seq` is one more than the one that `status` shows. It breaks the next twin too, so take the line out, and the `seq` of those after it, which is optional.
- **Something the twin does by itself did**: the message names it and the event it came after. It happens again as that line is loaded. Take out the end of the log from that event on, or, for what time brings on, start the clock before it (`--clock-start`, with `--clock-step 0`) and change what calls for it: end the job that would time out.

Please report it with the log.

## Decisions

- **The binary is `github-twin`**, flags with environment fallbacks. The environment is a convenience for containers; every flag is documented above.
- **One mutex**, over a goroutine that owns the twin (above), and never held while the twin calls an App.
- **Tokens are `token_issued` events** in the organisation domain, not a side table or flag, so they replay, can be future-dated, can be issued mid-run, and a log is the whole fixture. The alternative, a `-tokens` flag or file, would be state outside the log.
- **The default clock start comes from the seed**, so a seed is fully visible unless the harness asks otherwise. A fixed default would silently schedule a seed dated after it.
- **A broken twin answers 500, not 503**, so a consumer's retry logic doesn't treat it as a transient fault and hide it.
- **Authentication is by the credential, before the version and before the body**, in the order GitHub does it (table above).

## Not yet

- Scope enforcement beyond what the persona tokens show ([token scopes](#token-scopes)). Rate-limit and cache headers are [rate limits](rate-limits.md).
- A user's token expiring, and Basic auth ([backlog](../tasks/backlog/token-lifecycle.md)); user-to-server App tokens and a narrower App recorded ([github-app-auth](../tasks/backlog/github-app-auth.md)).
- A request log (which would put fault firings in the record too).
