# Review of the engine, 2026-12-27

> An adversarial review of what every twin stands on, on a detached copy of main at 5929b96e: no fault was found in the log, its saves and loads, the dry runs, the lock or the clock, by about 150,000 random requests against the three binaries and 100,000 mutated events in process; seven findings are at the edges, none a must before the release, four of them worth fixing soon.

## Verdict

**Nothing found has to hold the release.** The core held against everything thrown at it: a saved log loaded to the same bytes every time, a twin and its reload answered alike, a refused write changed nothing, no request was a 500, nothing raced, and two runs of one seed saved the same log.

What was found is where the engine meets something that only grows, or something that isn't an event:

- **Two things grow without end in a long-lived twin**, far faster than its log: GitHub's events feed (finding 1) and any twin's outbox (finding 5).
- **Two ways are left to lose a twin for good**: 1,000 webhooks on one repository (finding 2), and a panic under the lock (finding 3).
- **The test-result cache can be made to call a failing package green** (finding 4). No test of the repository does it today.

## How it was attacked

| Probe | What it did |
| --- | --- |
| A random driver over HTTP, one for each binary | Random writes of the API, runner rules, clock moves, scheduled events, batches with a bad line, webhooks and deliveries, single and with 3 to 8 clients at once. After each round the log was saved and loaded into a second process at the first's clock, and into a third with no `-clock-start`; the same 20 to 40 requests then went to the twin and its reload, and their answers and saved logs were compared |
| The same driver, single client, twice a seed | The two final logs compared, for order that hangs on a map or on time |
| Race-built binaries | The driver with 8 clients on a step clock and on a wall clock, with a repository webhook and deliveries, and three git clients pushing while others read, moved the clock and saved |
| Events mutated from each seed, in process | Every event type of the three twins, with fields dropped, swapped, emptied and set to odd values, appended one and three at a time with clock moves; every panic, broken twin, refused own event and reload that differed was to be reported |
| By hand | Slow request bodies, a stop with a wait in progress, loops of rules, the caps of an event's children, digests as paths, names that differ by case in Unicode, the node limit of GraphQL |
| Reading | `internal/eventlog`, `internal/engine` and its packages, `internal/projection`, `internal/feed`, `scripts/suite`, the three docs and the ten cards |

Counts: 92 seeds and 435 reloads over HTTP in the main runs, about 150,000 operations; 28 runs in process with 106,500 appends, of which 20,746 were taken, and 699 reloads. The machine was shared, so times are rough.

## Findings, by cost

### 1. GitHub's events feed keeps every item for good

**Should fix.**

- **What happens**: `internal/feed` renders an item for each event that the feeds show, in both REST versions, and keeps it in a slice that nothing ever shortens. A feed shows 300 items of 30 days. The binary's memory grew from 88 MB to 809 MB over 20,000 issue comments, 36 KB a comment, in a straight line. In process, 5,000 comments held 18.2 KB of heap each with the feed and 0.4 KB without it. Every read of a feed copies the whole slice before it filters (`Seen`).
- **Reproduce**: start `github-twin -seed-file internal/world/base.jsonl`, post 20,000 comments on `acme/api#13` as `fake-token-owen`, moving the clock an hour at each 403 of the rate limit, and read the process's RSS every 4,000.
- **Where**: `internal/feed/feed.go:157` (the append), `:165` (`Seen`).
- **Fix**: keep an item only while some feed can still show it. Every feed is a filter over a repository's or an actor's items, so the newest `Limit` for each repository and actor, apart for public and not, and nothing older than `Window` behind the newest event, bound it by the world and not by its writes. The clock only moves forward, so what falls out can't come back, and a load already leaves out what is before its floor.

### 2. A thousand webhooks on one repository break GitHub's twin for good

**Should fix.**

- **What happens**: the twin takes any number of webhooks on a repository. GitHub's documented limit is 20 for an event on one repository or organisation (not checked against GitHub here). With 1,000 that hear one event, the next such event owes 1,000 calls, the outbox refuses it as a fault of a rule, and that is an observer's failure: every request after it is a 500, `twin broken`. The saved log loads, and breaks again at the next comment, until somebody takes the webhooks out of the file by hand. A consumer that makes a webhook for each run and never deletes one gets there on a long-lived twin.
- **Reproduce**: `POST /_twin/events` with 1,000 lines of `{"actor":"owen","type":"repository_webhook_created","payload":{"repo":"acme/api","webhook":{"url":"http://127.0.0.1:9/hN","content_type":"json"},"events":["issue_comment"]}}`, or 1,000 `POST /repos/acme/api/hooks`; then one comment on an issue. Save, start a twin from the file, comment again.
- **Where**: `internal/engine/outbox/outbox.go:208` (the cap, as an error of `Observe`); `internal/eventlog/orgdomain/events_repo_webhook.go:250` and the same check of an organisation's webhook in `events_org_webhook.go`, which look at a webhook's configuration and not at how many there are.
- **Fix**: refuse the webhook that is one too many in the domain's `Check`, with GitHub's 422, believed until captured. And since Apps have no such limit, have the twin's `Admit` or the domain refuse what would owe more than an event has IDs for, so that the cap is never met in a tick.

### 3. A panic under the lock is neither a crash nor a broken twin

**Should fix.**

- **What happens**: nothing in the engine recovers a panic, and net/http and gqlgen both do. So a panic in a handler, a domain or a module leaves the process serving:
  - **In a tick of the projection**: the tick's transaction is never ended, and it holds the database's one connection. The next tick waits for that connection for ever, holding the twin, so every request hangs, `/_twin/status` and `/_twin/events` too. A read fails only once its client gives up.
  - **In a domain's `Apply`**: the event is recorded and projected, the domain has half of it, what it brings on is never made, a step clock doesn't step, and the log isn't marked broken. Every later batch replays the event on the rehearsal and panics again.
- **Reproduce**: no input was found that panics; this is the mechanism, shown by a test that isn't in the repository. A module of `internal/projection`'s tests whose `Apply` panics after its `INSERT`; call `Observe` inside a function that recovers, as net/http does; then `Observe` the next event. It never returns, and a `Read` with a deadline of 3 s fails with `set the read clock: context deadline exceeded`.
- **Where**: `internal/projection/projection.go:223` (`Observe`), `internal/eventlog/log.go:483` (`apply`), `internal/engine/engine.go:271` (`Exclusive`, and the methods beside it that take the lock).
- **Fix**: recover in `Observe`, roll the tick back and return the panic as an error, which breaks the log as any observer's failure does. Recover around `Domain.Apply`, `Check`, `Follow` and `Wake` in the log, or once in `Exclusive` and the `Shell`'s own methods, and set `fatal`: the twin then says `twin broken`, and `GET /_twin/events` gives the log.

### 4. The test-result cache believes a line of a failing test's output

**Should fix.**

- **What happens**: `scripts/suite` learns that a package passed from a line of `go test`'s standard output that begins `ok`, a tab and the package. `go test` prints a failing package's own output on the same stream. So a failing test whose output has such a line, of its own package or of another that has ended, is kept as passed, and the next `check` or `verify` in any checkout prints `ok ... (cached)` for it for 14 days. No test of the repository prints one today; one that runs `go test` and passes its output on would.
- **Reproduce**: a module with one package `a`, whose test does `fmt.Println("ok  \texample.test/m/a\t0.010s")` and then `t.Fatal`. Build `./scripts/suite` and run it in that module twice with `SUITE_RESULTS` set to an empty directory: the first run fails and says `suite: 1 results kept`, the second prints `ok  example.test/m/a (cached: ...)` and exits 0.
- **Where**: `scripts/suite/run.go:244` and `:265` (`passLine`).
- **Fix**: run `go test -json` and keep a package at its own `pass` action, which a test can't write. Short of that, keep nothing until `go test` has ended, and no package that also has a `FAIL` line.
- **The rest of the key was read and found sound**: [below](#attacked-and-found-sound).

### 5. The outbox keeps every call for good, with its body

**Could fix.**

- **What happens**: a call that was attempted keeps its request's body, its headers and the event that recorded it, in a slice that only grows. Buildkite's binary with one webhook service that hears six events grew by 175 KB a build, against about 18 KB a build without the service: 152 MB after 600 builds. `take` and `Settled` walk every call there ever was, at each delivery and, on a wall clock, at each event.
- **Reproduce**: `buildkite-twin` on its example world, a rule `{"run_for":1,"outcome":{"exit_status":0}}`, a webhook service to a local listener that answers 200, then 600 times: a build of `api`, the clock a minute on, `POST /_twin/webhooks/deliver`. Read the RSS every 100.
- **Where**: `internal/engine/outbox/outbox.go:211` (the append), `internal/engine/outbox/calls.go:17` and `:39`.
- **Fix**: once a call is attempted, keep what a past call keeps, `Make` and not `Body`, and make it again for `GET /_twin/webhooks`. Keep where the first call that isn't settled is, so that `take` and `Settled` start there.

### 6. Scheduling many events, and releasing them, is quadratic

**Could fix.**

- **What happens**: each event that is scheduled copies the whole schedule to put itself in, in the rehearsal and again for real, and each one released shifts the rest down by one. The twin is held throughout. `GET /_twin/status` copies the schedule and the drops to count them.

  | Events with nothing in them (`user_created`) | Time |
  | --- | --- |
  | 10,000, 20,000 and 40,000 future ones in one `POST /_twin/events` | 8.3 s, 21.7 s, 53.1 s |
  | 50,000 such as a seed, loaded at its first second, so all but one are scheduled | 0.25 s |
  | The clock moved past 25,000, 50,000 and 100,000 that a seed scheduled | 1.3 s, 4.0 s, 15.6 s |
  | Those seeds loaded at their end, so none is scheduled | 0.5 s, 1.0 s, 2.0 s |

- **Reproduce**: n lines of `{"at":"<a second later each>","actor":"fN@x.test","type":"user_created","payload":{"email":"fN@x.test","name":"F"}}` posted to a `buildkite-twin -clock manual -clock-start` before them; or the same as `-seed-file`, then `POST /_twin/clock` past the last.
- **Where**: `internal/eventlog/log.go:355` to `:360` (`withScheduled`), `:408` (`slices.Delete(l.scheduled, 0, 1)`), `internal/engine/engine.go:384`.
- **Fix**: insert in place where the caller owns the slice, and append when the new event is the last, which a file's and a story's are. Release by moving a start index, and compact now and then. `Status` wants two lengths.

### 7. The one way left to half apply a batch can be closed

**Could fix. By reading, not reproduced.**

- **What happens**: `docs/event-log.md` owns up to it: on a wall clock a batch that passed its rehearsal can fail part way, and what was appended stays. For a request of the API it comes to this. `Held.AppendAll` reads the clock and dates each draft with it, and the rehearsal and then each real append read the wall clock again. If the second has turned by one of those readings and a scheduled event is due in the new second, that event is released first, and the next draft is then before the last event: `ErrTimestamp`. In the rehearsal that is a 500 with nothing appended; between two drafts of the real run it is a 500 with the first ones kept. A deadline of the new second doesn't do it, only a scheduled event, so it is rare.
- **Where**: `internal/engine/held.go:91` to `:93` (the drafts are dated), `internal/eventlog/batch.go:64` (the rehearsal's clock is a copy that reads the time again), `internal/eventlog/log.go:169` to `:173` (`before` is the draft's time, and what is scheduled is released up to the clock's).
- **Fix**: read the clock once for the whole batch: give the rehearsal and the real appends that instant as their now, so nothing after the drafts' own time is released between them. The sentence of the doc can then go.

## Attacked and found sound

- **A saved log**: 435 saves over HTTP and 699 in process each loaded at their own clock to the same bytes, status, runner rules and API answers. Each of the 36 tried with no `-clock-start` loaded too. Marked lines (`may_drop`) were among them: scheduled events were dropped when due in most runs.
- **A twin and its reload going on**: the same requests gave the same answers and the same saved log, but for what the docs say isn't in a log (`dropped`, deliveries owed and not sent).
- **A refused write**: several thousand refusals of API writes, single lines and batches on a step clock left the sequence, the clock and the schedule as they were. No batch was half applied.
- **Order**: three seeds a twin, run twice, saved the same log. Nothing in the engine walks a map into an order: the runners' jobs and the routes are sorted, and the log's `standing` is only looked up.
- **The lock**: no report from the race detector on the three race-built binaries, on a step and a wall clock, with deliveries and pushes; none from `go test -race` on `internal/engine/...`, `internal/clock`, `internal/projection` and `internal/twin`'s concurrency tests. A request body dripped over 4 s held nobody up on any of 20 endpoints. A stop with a `wait` of an hour in progress took 0.2 s.
- **No 500 and no panic** in any of the random runs, and no event of its own that a twin refused.
- **Loops**: a rule whose jobs upload more jobs stops at Buildkite's 500 uploads a build. A review of 1,000 comments is refused by the domain before an ID could meet the next event's.
- **Input**: a digest is checked before it is a path; labels and teams whose names differ only by case in Unicode are one name to the domain and the projection alike; GraphQL's node limit refuses a query of 76 million nodes before it runs.
- **The dry runs, by reading**: the rehearsal's schedule, drops, refusals, `made` and clock are set again at each batch, and it is thrown away when it recorded anything a refused batch didn't keep. The forecast is checked event by event against the log before it is believed. A live event can't have the time of one still scheduled, so the two can't be taken for each other.
- **The projection's kept state, by reading**: a tick that fails drops all of it, a rebuild and an image start with their own, a traced request gets none. A database handed on to the next test is first rolled back and compared byte for byte with its image.
- **The test-result cache, but for finding 4**: the key has each compiled package by its build ID, `go.mod` and `go.sum`, a made environment with an empty home, the programs on `PATH`, the flags, and every file and directory the test binary opened or looked at, absent ones too. A pass with `-short` is never taken for one without it; no test here runs only with `-short`, and none takes `testing.Short` as a value, which the pattern would miss. No `TestMain` reads a file before the log of reads begins. What a child process reads is held by `children.txt` and wasn't audited again.

## Known already, and how it stands

- **Tech health 3** (a refused own event breaks the twin): mended by card 334. No run here met one, and none broke a twin.
- **Tech health 10** (costs that grow with the log): the replay is kept now; finding 6 is what is left of it, in the number scheduled and not the log's length.
- **Tech health 11** (`GET /_twin/webhooks`): it has pages; with no query it is still all there is, with bodies.
- **By design, with a number**: each `GET` of a tarball on npm's twin is an event, about 1 KB of memory each (96 MB after 60,000). Blobs are never deleted, by `docs/packages.md`, so a refused publish's stays too (not tried).

## Not looked at

- Whether any answer of an API is right: GraphQL, REST, the registries, `gitserve` beyond one run of concurrent pushes.
- The fidelity and agreement harnesses, the mutation gate, any full suite.
- A load on a clock before the save's, which card 318 doesn't promise.
- `twin.Image` and the reused databases beyond reading them and running `internal/projection`'s tests under the race detector.
- What a runner rule does beyond two cases by hand (a job's own timeout, a rule cleared while its job runs) and the random runs' reloads.
- Cards 297, 311 and 335 beyond the code they left, and the release workflow.
- A twin killed in the middle of a write, the blob store on a disk that fills, TLS, macOS.
