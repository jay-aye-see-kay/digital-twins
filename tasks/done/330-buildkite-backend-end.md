# 330: Buildkite: a backend, end to end

Depends on: 322, 323, 327

## Goal and scope

A client in a test that makes a pipeline, starts a build, hears `build.finished`, reads the log and an artifact, unblocks, and retries a failure. `bk` against the twin where its commands stay within REST.

## Context

Card K10 of [Buildkite cards](../backlog/buildkite-cards.md); the design is [the Buildkite twin](../../docs/buildkite.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**Slice 1 is closed: a consumer that knows the twin's address and nothing else is served end to end**, and so are Buildkite's own two clients, as far as the twin goes. Nothing is captured.

- [`examples/buildkite`](../../examples/buildkite/main.go) is a consumer to copy, on Buildkite's Go client: a backend that adds its webhook, starts builds, hears that each has finished, retries what failed, opens a block, and reads logs and artifacts; and a report that pages through a while of builds, their jobs, logs and JUnit artifacts, and finds flaky tests, slow steps and waits by queue. It has the scopes that its comment names and no more. Lint keeps the twin's packages out of it.
- `go-buildkite` 5.43.0 and `bk` 3.78.0 run against the command: [how, and what for](../../docs/buildkite.md#buildkites-own-clients).
- The example world has a chapter more, at its end: `shop`, built each weekday of June 2025 by agents. The README's part on Buildkite runs both programs on it, and `TestREADME` runs the README.

**What each call of the clients came to** is a list, and a test holds it: [`go-buildkite.txt`](../../cmd/buildkite-twin/testdata/go-buildkite.txt) (217 methods: 55 served, 162 a 501 by name) and [`bk.txt`](../../cmd/buildkite-twin/testdata/bk.txt) (64 command lines: 42 work, 19 are a 501 by name, 3 need GraphQL). Every body the twin sends, the fourteen kinds of webhook among them, is read by the client as it was sent: **no answer broke on its body**.

**The finds**, each of a request, and the twin's fault. Fixed, each with a test:

1. **Every build started by either client without an author was a 501**: they send `"author": {}`. It is as none now.
2. **`go-buildkite`'s unblocking with fields was a 501**: it sends them in the query too, by a slip, as `?Fields=map[…]`. That one name is ignored there, and any other unknown one is refused as before (K39).
3. **`bk build download` was a 404** `No build found` for any build with a command: it asks for each log by its build's ID where the pages have the number. A log's address takes either (K70); the pages of builds and artifacts rule the ID out for theirs.
4. **36 methods were told `404 Not Found`**, as if Buildkite had no such thing: 14 addresses that no page has and its own client asks for, such as a PATCH of a queue where the page has a PUT. They, and two that `bk`'s source has, are a 501 by name (`clients.go`).
5. **Six operations on teams were a 403 that no token could avoid**: their pages ask for `view_teams`, which isn't among the scopes. A 501 that says so.

**Left, by name**, in [client gaps](../backlog/buildkite-client-gaps.md): annotations, without which `bk build view` fails but for `--summary`; **a paused agent reads as idle to `bk`**, as no page shows the fields it looks at; and the rest in the order a consumer meets it. [What to capture](../backlog/capture-buildkite.md) is a list by role, not runnable plans: this twin has no recording format yet.

**Decisions**

- **`bk` is pinned as a Go module of its own** (`cmd/buildkite-twin/testdata/bk`), and not in the flake as `gh` is: a flake's would come from Nix's cache, outside the network this card was given, and every machine's shell would need it at once. The checksums are in its `go.sum`; the test builds it. No shell has to change.
- **A client's request is evidence of what Buildkite takes, never of what it answers.** So the first three are believed and served, and the fields that the client reads and no page shows are only noted (K1).
- **The backend looks when it hears**: a webhook says when, and the API what. Buildkite's pages promise no second try, so it also catches up.
- **The world's chapter ends before July**, as its open builds end 30 days after they were made.
- **The README's second part is on a wall clock**, on which webhooks, rules and the limits' minute go by themselves.

**Assertions changed**: the six `view_teams` operations are a 501 where a 403 was wanted (`TestEveryDocumentedEndpointHasARoute`); the example world has a pipeline more (`TestTokens`); `TestREADME` runs two twins. In the world, `web`'s build 3 is now timed out: time has passed.

**For later cards**

- The world's clock begins on 2025-06-27, not 06-04. Its IDs up to event 84 are as they were.
- An operation more changes a line in both lists: run the two tests with their `…_UPDATE=1`, and read the difference.
- 331 and Actions: a page is no list of what clients ask for. Running a real client at each of its methods is what showed it.
- The release gate fetches `bk`'s modules from Go's proxy the first time.
- `docs/releases/v0.0.9.md` has no line of this card: v0.0.8 had no Buildkite, and none of its seeds is touched.

**Least sure**: that a log is found by its build's ID (K70), which rests on one command of `bk`'s; what an `author` of `{}` shows as creator; and whether a PATCH and a PUT are one to Buildkite.

`mise run verify`, `mise run gen:check` and `mise run contracts` (244 of 244) exit 0. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained), unmoved; no recording changed. The race detector passed on the command with its clients and examples, the API and the server. Nothing the agreement suite selects, samples or skips changed, and no mutants were run. Network: pages of `buildkite.com/docs`, Go's module proxy, and the two clients' source from it.
