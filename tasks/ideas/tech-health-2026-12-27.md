# Tech health, 2026-12-27

> A read-only review of the whole repository after the night of cards 293 to 328: the engine is the right seam for three twins and the Buildkite twin on it is in good health; the debt is on GitHub's side of the seam, and in three things a v0.0.9 user will meet. Fifteen findings ranked by cost, with measurements, then what is good and what wasn't looked at.

## Verdict

The engine (`internal/engine`, `internal/eventlog`, `internal/projection`) is the right seam for three twins, and the Buildkite twin built on it is in good health. The debt is on GitHub's side of the seam, and in three things a v0.0.9 user will meet.

## How it was measured

On a copy of the repository at 224c1774, since deleted, one core a measurement, on an 8-core machine that other sessions were also testing on, so the times are noisy.

- **GitHub world**: the base world plus 5,000 workflow runs of 3 jobs on 1,000 commits of one branch, appended through `/_twin/events`: 51,302 events.
- **Buildkite world**: 5,000 builds of 3 jobs over 10 pipelines, told with the story builder: 50,017 events.
- **Tests**: `go test -short -cpu 2 -p 3 ./...`, not the full suite.

## Findings, by cost

Each has where it is, why it matters, what to do and a size: small, medium or large.

### 1. A push reloads the whole repository from SQLite

- **Where**: `internal/projection/prproj/git.go:32` (`loadStore`), `:73` (`loadFiles`), `:384` (`applyCommitsPushed`); reads too, at `internal/projection/prproj/read_git.go:53`, `internal/projection/prproj/read_gitobject.go:34` and `internal/projection/prproj/gate.go:241`; `internal/projection/prproj/size.go:55`.
- **Measured**: a push goes from 3 ms to 50 ms by 1,000 commits of about 60 files. `commits/{ref}/status` goes from 2 ms to 60 ms. With a commit for every run, an event cost 2.0 ms at 3,000 events and 12.7 ms at 8,500.
- **Why**: this is where a real GitHub world hurts first. `git_files` has a row for each commit and path, so the cost is commits times files, and a 1,000-file tree is far worse than what was measured.
- **Do**: keep a store per repository in memory and apply events to it, rather than read it back for each.
- **Size**: large.

### 2. GitHub's projection is slow per event, and so is startup

- **Where**: `internal/projection/projection.go:227` runs every system of every module on every event; `internal/projection/prproj/gate.go:144` recomputes the gate of every open pull request of the repository on every check event.
- **Measured**: the 51,302-event seed takes 59 to 69 s to start, against Buildkite's 6 s for 50,017. In the profile of that load, pushes are 30%, `runChecksGate` 24%, `runReviews` 16%, `runRepoSize`, `runEffectiveRules` and `runLatestPush` about 6% each, and the domains about 5%.
- **Why**: Actions now makes six or more check events for each job, and the world measured had only the base world's few open pull requests. With hundreds open, each check event costs hundreds of gates.
- **Do**: scope the gate to the pull requests the commit touches, and let the command start from an image as the tests do (`twin.Image`).
- **Size**: medium.

### 3. An event the twin makes that is refused breaks the twin for good

- **Where**: `internal/eventlog/log.go:428` (`admitOwn`).
- **Why**: tonight most events became the twin's own: jobs queued and skipped, deadlines, retries, what a runner rule does. Any rule that offers what its `Check` refuses leaves every request a 500. Inferred and not reproduced: a saved log breaks again at the same place when it is loaded, since `Follow` and `Wake` are functions of the log.
- **Do**: drop such an event loudly and show it in `/_twin/status`, or document how to recover.
- **Size**: medium.

### 4. `buildkite-twin` on its default clock refuses the 51st read for ever

- **Where**: the default `-clock step` with Buildkite's 50 requests a minute; `README.md:67` says it in one sentence, and `docs/releases/v0.0.9.md` and the Docker quickstart don't.
- **Measured**: on the binary with the example world, the 52nd `GET` by one token is a 429 "Please wait 58 seconds", and is still a 429 after real time passes, since a read moves no step clock.
- **Why**: the first use named for this twin is a backend that polls builds, and a client that waits as it is told waits for ever.
- **Do**: `-clock wall` in the image or in the quickstart, and a line in the upgrade note.
- **Size**: small.

### 5. The release note covers saved logs only

- **Where**: `docs/releases/v0.0.9.md`; the cards' checkbox asks only what a saved log or a seed no longer loads.
- **Missing**: card 328's changed answers (a `FORBIDDEN` for `mergeCommit { oid }` with `pull_requests` alone, REST serving a public repository's git data without `contents`, the permission of `repos/list-pull-requests-associated-with-commit`), and that each twin has a clock of its own.
- **Stale**: the summary of v0.0.9 at `docs/releasing.md:32`, the pointer to v0.0.5 at `README.md:9`, and the title `github-twin vX` at `.github/workflows/release.yml:74`.
- **Do**: go through tonight's Outcomes for answers that changed, and add them.
- **Size**: small.

### 6. The gate runs only at a tag

- **Where**: `.github/workflows/release.yml`; no workflow tests main, and `scripts/release/gate.sh` runs the full suite on `ubuntu-latest`.
- **Measured**: the test binary of `internal/server` reached 6.6 GB RSS in the short run.
- **Why**: 35 cards landed since the gate last ran on a runner, and a failed gate leaves a tag to delete. A new twin's first image is private until someone changes it, and the README names `buildkite-twin:edge`.
- **Do**: add `workflow_dispatch` for the gate job and run it before tagging; check the image's visibility.
- **Size**: small.

### 7. Buildkite checks a write twice, from two states

- **Where**: `internal/buildkite/rest/service_jobs.go:168-200` builds a job's facts from the projection, and `internal/buildkite/builddomain/retries.go:181` builds them from the domain's index.
- **Why**: where the two disagree, the handler passes and the domain refuses, which is a 500 "twin error". `internal/buildkite/rest/service_builds.go:569` asks the clock's now where the domain asks the event's time. HTTP statuses are in the domain (`internal/buildkite/builddomain/retries.go:115`). GitHub's `command` and `refusals` answer the domain's refusal instead.
- **Do**: have `append` answer a typed refusal of the domain's, before npm's twin copies the pattern.
- **Size**: medium.

### 8. Hand-kept switches decide when derived state is worked out again

- **Where**: `internal/projection/prproj/gate.go:76-137` (`gateScope`, `layerScope`), `internal/projection/prproj/size.go:27-54`, `internal/buildkite/buildproj/derive.go:17-50`.
- **Why**: each ends in a default that does nothing, so a new event type compiles and passes unless a story happens to cover it. No bug was found.
- **Do**: a column for each system in the event type table, which a new type has to fill.
- **Size**: medium.

### 9. GitHub is in the engine's envelope and directories

- **Where**: `internal/eventlog/event.go:102-110` has `Installation` and `Job`; `internal/projection/keyset.go`, `paginate.go`, `positions.go` and `bump.go` are GitHub's cursors and bumps; `internal/engine/trace.go` carries the agreement suite's read trace.
- **Layout**: `internal/twin`, `internal/server`, `internal/story`, `internal/world` and `internal/webhook` are GitHub's with no prefix, while Buildkite's are under `internal/buildkite/`.
- **Why**: the refusal types are in `internal/eventlog/orgdomain/refusal.go` and `internal/buildkite/pipedomain/pipedomain.go:150`, and npm's twin can import neither, so it would write a third.
- **Do**: one opaque field for the credential an actor acted through, `Refusal` in the engine, and GitHub's packages under `internal/github/`.
- **Size**: large, and mechanical.

### 10. Three costs of the engine grow with the log

- **Scheduling**: one future event replays the whole log on fresh domains (`internal/eventlog/log.go:164`, `:324`): 0.8 s on GitHub's world and 1.6 s on Buildkite's.
- **Saving**: `Save` with anything scheduled goes from 0.1 s to 1.0 s (`internal/eventlog/jsonl.go:151`).
- **Batches**: the first `POST /_twin/events` or `/_twin/runners` builds a rehearsal log, 0.4 to 0.9 s, and a refused batch throws it away to be built again (`internal/eventlog/batch.go:82`).
- **Do**: one scratch log kept caught up, for all three.
- **Size**: medium.

### 11. `GET /_twin/webhooks` has no filter and no page

- **Where**: `internal/engine/outbox/control.go:57`.
- **Measured**: with one webhook told of `build.finished` and `job.finished`, 20,000 deliveries: 8.2 s and 124 MB, holding the lock. Loading that seed took 26 s instead of 6 s.
- **Do**: `after`, a filter by state, and bodies only on request.
- **Size**: small.

### 12. Follow-ups and deadlines were solved twice

- **GitHub's**: `internal/eventlog/prdomain/auto_merge.go:312` checks every waiting auto-merge again after each event; `internal/eventlog/prdomain/queue_landing.go:226` and `internal/eventlog/prdomain/actions_limits.go:171` look at every merge queue and every unfinished run at every release, so at every read of the projection.
- **Buildkite's**: it keeps what the last event owes (`internal/buildkite/builddomain/retries.go:295`) and a line sorted by when each is due (`internal/buildkite/builddomain/time.go:239`), which is plainly better.
- **Not measured** with many unfinished runs.
- **Size**: medium.

### 13. `prproj` is the suite's long pole

- **Measured**: the short suite took 366 s of wall time at `-p 3 -cpu 2`: 116 packages, 2,953 tests, none failing. `internal/projection/prproj` took 209 s of it, `internal/server` 125 s and `internal/github/rest` 46 s.
- **The tenth that buys least on its own**: about a tenth of the tests' time is four tests that only hold the domain and the projection together (`TestRerunsAgree`, `TestLabAgreesWithProjection`, `TestBaseWorldIncrementalAndRebuildAgree`, `TestDomainAgreesWithProjection`). They are needed for as long as state is kept twice.
- **What the suite can't see**: scale on GitHub's side, which has no benchmark; races, as the detector isn't in `verify`; and anything of the real Buildkite or the real Actions.
- **Do**: shard `prproj` as the agreement suite was, and add a scale benchmark for GitHub's twin.
- **Size**: medium.

### 14. The docs are too long and partly untrue

- **Size**: 318,000 words. `docs/buildkite.md` has 23,600 and `docs/actions.md` 18,900, each with settled decisions, design and reference in one file, which every card reads and edits.
- **Labels**: three vocabularies (`docs/actions.md:9-20`, `docs/buildkite.md:9-18`, `docs/npm.md:11-18`) beside the captured and believed of `AGENTS.md`.
- **Untrue**: `AGENTS.md:15` has a Buildkite twin as later, and its goal is a single binary judged against real GitHub; `docs/event-log.md:10` has the control plane as later, and `:258` has teams out of v1.
- **A newcomer**: both README quickstarts work as written. `README.md:21` never mentions Actions, and nothing says how to write a seed for GitHub's twin: about 300 event types with no catalogue, and the story builder is `internal/`.
- **Do**: split what is built from the design, one table of labels, and a catalogue of events generated from the payloads.
- **Size**: medium.

### 15. GitHub's story builder is quadratic

- **Where**: `internal/story/ref.go:58` replays the whole log into fresh domains at each look-up, from 14 callers.
- **Measured**: 250 runs told in 12 s, and the next 250 in 30 s. Buildkite's builder tells 5,000 builds in 1.1 s.
- **Do**: read the log's own domain (`Log.Domains()`).
- **Size**: small.

## Before the release

Findings 4, 5 and 6. All three are small, and each is what a user or the tag meets first.

## Good, leave alone

- **The seam**: `engine.Config`, `Shell` against `Held`, the depguard rule, and the toy twin in `internal/engine/control`.
- **One pure derivation asked by the domain and the projection** (`internal/buildkite/jobs`, `prdomain.Plan`), held by random model tests.
- **Buildkite's API frame**: `represent`, strict bodies, a 501 that names the operation, and `served.txt`.
- **Buildkite at scale**: a write takes 1 to 3 ms and a page of 100 builds 55 ms, flat at 50,000 events.
- **Actions' run events**: 0.7 ms each whatever the log's length, and 200 MB RSS at 51,000 events.
- **Function size**: lint holds it. No function in tonight's files does too much.
- **The repairs** in `docs/releases/v0.0.9.md`.

## Not looked at

- GraphQL, `gitserve`, the registries, GitHub's webhook rules, and the fidelity and agreement harnesses.
- The readers of steps and of workflow files, and npm's packages beyond the plan.
- Whether any single rule is right.
- The full suite without `-short`, the race detector, and the mutation gate.
- Anything merged after 224c1774.
