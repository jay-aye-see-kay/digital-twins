# Review of the Buildkite and npm twins, 2026-12-27

> An adversarial review of `buildkite-twin` and `npm-twin` before their first release, driven over HTTP on the built binaries: nothing found stops the release outright, but one link in Buildkite's jobs leads a consumer out of the simulation and should be fixed first (marked must), a saved log doesn't read back the same after the clock was moved, and a cursor walk of a build's jobs loses uploaded steps; the rest held up, and the review ran out of time before several areas, listed at the end.

Everything below was driven on the binaries built from `7e150b03` as a consumer would: `curl`, npm 11.19.1 from the dev shell, a webhook receiver on loopback, the README's commands and both `examples/`. `main` had moved to `ef2b61f4` by the end: `internal/buildkite/rest`, `internal/buildkite/buildproj`, `internal/buildkite/pipedomain`, `internal/npm/countdomain` and `internal/npm/downloads` are unchanged there, and the default start of the clock in `internal/engine/command/command.go` is too, so the findings stand on it; none was run again on it. Buildkite's behaviour is from the pages of buildkite.com/docs named in each finding, read on 2026-12-27, or "from memory". No API of Buildkite's or npm's was called, and nothing was published anywhere but to the twin.

No finding is a certain must. Finding 1 is marked must because the fix is one line and the fault is of the kind AGENTS.md rules out; the reading of Buildkite it rests on is a sentence of a page against that page's own example.

## Findings, by cost

### 1. Must fix. A block's `unblock_url` leads to buildkite.com, not to the twin

- **What happens:** a block's or an input's job has `"unblock_url": "https://buildkite.com/{org}/{pipeline}/builds/{n}#{job}"`, over REST and in every webhook that carries the job. A backend that unblocks by following the link sends its `PUT`, with its `Authorization` header, to Buildkite's real website: it fails here and leaves the simulation. Every other address of the API in a body is rooted at the twin.
- **Buildkite:** "The job's `unblockable` property indicates whether it is able to be unblocked, and the `unblock_url` property points to this endpoint", of `PUT …/jobs/{job.id}/unblock` (https://buildkite.com/docs/apis/rest-api/jobs, "Unblock a job"). The same page's example answer has the web address, which the twin copied; the sentence, the field's name and memory say the API's. AGENTS.md: "Machine-followable API links and downloads should work within the configured simulation".
- **Reproduction:**
  1. Make a pipeline whose steps are a command, a `wait`, a `block` and a command; start a build and finish the first job.
  2. `GET /v2/organizations/{org}/pipelines/{slug}/builds/1`: read `jobs[2].unblock_url`.
- **Where:** `internal/buildkite/rest/service_jobs.go:332` and `:338` (`page := at.web + "#" + j.UUID`).
- **Fix:** the API's address of the job with `/unblock`, at the request's origin or `-api-url`, as `log_url` is made; mark it believed in `specs/buildkite/rest.yaml`, and add K-question for the example's form.

### 2. Should. A saved log read back after the clock was moved answers differently, and on npm takes landed days away

- **What happens:** a twin started on what `GET /_twin/events` gave stands at its last event, not where the saved twin stood. After the README's own "fetch a tarball, move the clock, and it is counted", a save and a load put the clock back: `last-day` is an earlier day with another count, a token that had ended works again, and the next write is stamped a second that the log already has, so `time.modified` and `Last-Modified` don't move with it. All three were run on npm's twin. Buildkite's twin starts the same way, so an ended token, an expired artifact and a signed address past its minute would come back there: that follows from the cause and wasn't run.
- **The services:** time doesn't go back. The review of Actions has this as its 12, a could; here the clock is the feature (a day lands by it), so it costs more.
- **Reproduction:**
  1. Start `npm-twin` on the example world; `GET` a tarball; `POST /_twin/clock {"advance":"48h"}`.
  2. `GET :8085/downloads/point/last-day/@acme/web`: `2026-01-02`, 2269.
  3. `{"advance":"2400h"}`; `GET /-/whoami` with `fake-token-ci`: 401, as it has ended.
  4. Save `GET /_twin/events`, start a second twin on it with the same `-blob-dir`, and ask both again: `2025-12-31`, 2017, and `{"username":"alice"}`. `GET /_twin/status` has `now` at `2026-01-01T08:00:28Z`, where the first twin had 2026-04-13.
- **Where:** `internal/engine/command/command.go:108` (`SeedEnd`, the default of `-clock-start`).
- **Fix:** have the saved log carry the clock's now (a last line of the harness's, or a header as `extends` is), and start there; until then say beside "a saved log" in `docs/npm.md` and `docs/buildkite.md` that `-clock-start` has to be given the `now` of `GET /_twin/status`. Add a move of the clock before the save to the saved-log tests of both twins.

### 3. Should. A cursor walk of a build's jobs loses the steps of a later upload

- **What happens:** `GET …/builds/{n}/jobs` is in the build's order with a cursor on a job's place. Steps that a job uploads go in right after it, so a second upload of the same job lands before the cursor of a walk that began after the first: those jobs are in no page, and nothing says so. An analytics store that reads a running build's jobs page by page is short of them until it reads the build again.
- **Buildkite:** the page gives the cursor and no order (https://buildkite.com/docs/apis/rest-api/jobs); what it does is not known. `docs/buildkite.md:286` says of the twin "Steps that are uploaded between two pages show up in the pages after them, and nothing is shown twice", and the first half isn't so.
- **Reproduction:**
  1. A pipeline of one step that uploads; start a build, accept and start the job.
  2. `steps_uploaded` with six commands `c1` to `c6`; `GET …/jobs?per_page=3`: `up, c1, c2`.
  3. `steps_uploaded` again from the same job with `c7`, `c8`; follow `links.next` to the end: `c3, c4, c5`, then `c6`. The whole list is `up, c7, c8, c1 … c6`.
- **Where:** `internal/buildkite/buildproj/read.go:338` (`Key: j.place`).
- **Fix:** order the cursor's list by the order the jobs were made (the job's number), which only ever grows at its end, and leave the build's order to `GET …/builds/{n}`; or keep the order, correct the sentence, and say that a walk has to be made again once the build is over.

### 4. Could. Deleting a pipeline takes its unfinished builds away without a word

- **What happens:** `DELETE …/pipelines/{slug}` of a pipeline with a scheduled build answers 204; the build is in no list, its address is a 404, its deadlines are gone (`next_due` null), and no `build.finished` or `job.finished` is owed. A backend that waits for that build by webhook waits for ever.
- **Buildkite:** not known (from memory: the builds go with the pipeline; whether running ones are cancelled and told of first isn't on the pages read).
- **Reproduction:** make a pipeline and a webhook for `build.finished`; start a build; delete the pipeline; `GET /_twin/webhooks` and `GET /v2/organizations/{org}/builds`.
- **Where:** `pipeline_deleted` in `internal/buildkite/pipedomain`; nothing of `builddomain` asks whether builds are unfinished.
- **Fix:** refuse by name (501) the deletion of a pipeline with a build that isn't over, as no page says what becomes of it, or cancel them first as events.

### 5. Could. Rebuild and cancel take any body, malformed JSON too

- **What happens:** `PUT …/builds/{n}/rebuild` and `…/cancel` answer 200 to `{`, to `not json`, and to `{"commit":"abc","branch":"other","message":"mine"}`, whose fields are ignored: the rebuild has the first build's commit. Every other write answers 400 to the first two and a 501 by name to a field no page has (`docs/buildkite.md`, "A request's body"). A backend that believes a rebuild takes overrides passes here.
- **Buildkite:** the page has no body for either (https://buildkite.com/docs/apis/rest-api/builds, "Rebuild a build"); what it does with one isn't said.
- **Reproduction:** `curl -X PUT -H 'Authorization: Bearer …' …/builds/1/rebuild -d '{"commit":"abc"}'`, and again with `-d '{'`.
- **Where:** `internal/buildkite/rest/service_builds.go:415` and `:280`: neither calls `x.body`.
- **Fix:** read the body with `x.body` against an empty list of fields, as the other operations do.

### 6. Could. On a wall clock the example world has three builds that are `canceling` for good

- **What happens:** `api` 4, 5 and 6 read `canceling` (two with `maximum_lifetime_reached`) from the first second of a twin started with `-clock wall`, which is what the README has the backend, the report and `bk` run on. Each has a running job that no agent will ever report on. A dashboard of active builds shows three for ever; `docs/buildkite.md:144` says the builds "end as they would".
- **Buildkite:** "Builds selected for cancellation enter `canceling` and become `canceled` once cancellation completes" (https://buildkite.com/docs/pipelines/configure/maximum-build-lifetime); an agent that is gone is lost after minutes and its job ends (from memory).
- **Reproduction:** `buildkite-twin -clock wall -seed-file internal/buildkite/world/base.jsonl`; `GET /v2/organizations/acme/builds?state=canceling`.
- **Where:** `internal/buildkite/world/world.go` (the chapter that leaves jobs running); the rule is `docs/buildkite.md`, "Cancelling a job".
- **Fix:** have the world's agents report on what they run before the seed ends, or end a `canceling` job nobody reports on after the 10 seconds a timeout already gets.

### 7. Could. A build is made with names of variables that can't be

- **What happens:** `POST …/builds` with `"env":{"":"x"}`, `"env":{"A=B":"x"}` or `"meta_data":{"":""}` is a 201 and an event. Beside it, a null or an object as a value is refused by name. What the job's `env` and `env.txt` then show wasn't read.
- **Buildkite:** not known.
- **Reproduction:** `POST …/pipelines/{slug}/builds -d '{"commit":"HEAD","branch":"main","env":{"A=B":"x"}}'`.
- **Where:** `build_created`'s check in `internal/buildkite/builddomain`.
- **Fix:** a 501 by name for an empty key and one with `=`, as for the other values no page settles.

### 8. Could. The downloads API answers for a name that is empty

- **What happens:** `GET /downloads/point/last-week/acme-cli,` is a 200 with `"":null` beside the package, and `…/last-week/,` is `{"":null}`. A dashboard that joins a list with a comma too many isn't told.
- **npm:** not seen (the evidence has `null` for a name that isn't a package, O073).
- **Where:** `internal/npm/downloads` (the split of names).
- **Fix:** a 501 that says nobody has seen what npm answers to an empty name, as for the periods of Q41.

## Attacked and found sound

- **Newcomer:** the README's commands for both twins from source (no image was run), `examples/buildkite run` on a wall clock (failed, retried, opened, passed, by webhook), `examples/npm release` twice and `report`, and a world of my own built over `/_twin/events` and REST with no seed.
- **Build and job states:** block and input (fields, a wrong token's 403, a job that isn't a block, twice, `blocked_state: running`), wait and `continue_on_failure`, `soft_fail` whole and by status, automatic retries to their limit and what each job says of the other, a retry by hand taking a failed build back, `retry_failed_jobs`, a timeout through `timing_out` to -1 after 10 seconds, `depends_on` with `allow_failure` and `allow_dependency_failure` as the page's table has them, a cancelled job and a cancelled build, expiry and the lifetime after 30 days (as the lifetime's page has each row), a rebuild, uploads in YAML and JSON, a forced stop of an agent.
- **Refused by name, recording nothing:** `group`, `parallelism`, `matrix`, `if`, `branches`, `trigger`, concurrency, `notify`, `cancel_on_build_failing`, in a configuration and in an upload; a queue that isn't there; bad states, times and query names.
- **Webhooks:** the order within an event, `blocked: true` on `build.finished`, no `jobs` in a build, both headers, the signature checked with a receiver (`timestamp.body`, HMAC-SHA256), and a refused connection recorded.
- **Lists:** `page` and `per_page` with `Link`, a duplicate across pages when a build arrives (as an offset would), every documented filter of the builds lists, `job_states[]`, `exclude_jobs`, `exclude_pipeline`.
- **Tokens:** scopes (403 before 404), another organisation's token, an ended and a revoked one, no token, `Basic`, lowercase `bearer`, a token in the query; both rate limits, their headers and the 429.
- **Saved logs:** Buildkite's of 237 events and npm's of 82 loaded to identical events and, with the clock not moved since the last write, identical reads (finding 2 is the other case).
- **Malformed requests:** about 150 of Buildkite's and 570 of npm's, on both origins and `/_twin`: no 500, and `broken` stayed null. Buildkite's run lost one request, a `HEAD` of a log that hung in `curl` and was killed: that one wasn't asked again.
- **npm, publishing:** each row of "What a publish is refused with" that a token of the example world or one told by event reaches (no token, a bad one's 404 with its notice, read-only, stage-only, no bypass, another address, another's package, a scope nobody has, an unscoped name restricted, not paying, a version twice, a tag on another version, bodies that aren't a publish), each recording nothing; `latest` on a lower version; `access` null on a new and on an old package.
- **npm, reading:** both packuments, `%2f` and a plain slash, `ETag` and 304 by form, `write=true`, one version by number and tag, a restricted package to six kinds of caller, the tarball whole, in part, by `HEAD` and by `ETag`, and that only a whole 200 is counted.
- **npm, tags and deprecation:** set, set again, removed, `latest` kept, ranges, another client's forms; two writers, the stale one's 400, the second run's 422, each 501 of a packument that changes more.
- **npm, counts:** every named period, single days around today and tomorrow, 18 months, 2015-01-10, bulk with a scope and with 366 days, by version, a new package's 0, a restricted one's 404, `downloads_delay`, and the sums of versions against the package's.
- **The pinned client:** `publish`, `view`, `dist-tag`, `deprecate`, `undeprecate`, `install` of a package with a dependency and a restricted one, `whoami`, `access`, `owner ls`, `ping`, and the 501s of the rest by name.

## Not looked at

- **Time ran out before these.** Buildkite: pausing agents and queues, which agent a rule gives a job, `replace` in an upload, artifacts' signed addresses, expiry and deletion, the log's ranges beyond malformed ones, `timeouts_set`, select fields, webhooks narrowed by pipeline, cluster, branch or queue, the quotas, slugs, `bk` itself (it isn't in the dev shell's path) and `go-buildkite` beyond the example. npm: tarballs over 64 KiB and the blob directory across a load, teams and membership changing who maintains what, the name-similarity rule, `-registry-url`, a wall clock, CORS, a default token's end after 7 days (one still worked on its fifth).
- **Neither twin under requests at once**, nor the container images, nor performance.
- **What main gained since** (cards 345 and 348): only that the files of these findings are unchanged there.
- **Could not be settled without a capture:** what Buildkite's `unblock_url` really holds, the order of its jobs list, what it does with a pipeline's builds on deletion, whether a job with no label has a null `name`, and whether a blocked build can be cancelled over the API.
