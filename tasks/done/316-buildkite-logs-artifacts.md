# 316: Buildkite: agents as told, logs and artifacts

Depends on: 307

## Goal and scope

`agent_connected` and its kin, `job_accepted`, `job_started`, `job_finished`, `steps_uploaded`, `artifact_uploaded`. The log and artifacts as blobs: a job's log in its three forms, its environment, artifacts with their download link on the clock. The agents' list.

## Context

Card K6 of [Buildkite cards](../backlog/buildkite-cards.md); the design is [the Buildkite twin](../../docs/buildkite.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [x] A story runs a build whose first job uploads the rest.
- [x] An upload with `replace` drops what hasn't started.
- [x] A link is refused after its minute.
- [x] A load that lacks a blob says which.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**A backend can read what a build's jobs wrote and left behind.** A job's log is served as JSON, as text and by its last bytes, as large as it is; its environment; artifacts with their states, filters and links that end after a minute; and agents, listed, paused, resumed and told to stop. A job can upload the rest of its build. That is 26 operations more, on ten event types more. The rules, and how sure each is: [agents, logs and artifacts](../../docs/buildkite.md#agents-logs-and-artifacts). All of it is documented or believed; nothing is captured.

**The conditions, by test**

- `TestConsumerFollowsADynamicPipeline`: a build whose first job uploads three times, polled, paged through and read, a new contract.
- `TestAnUploadThatReplaces`: what waits goes, and what runs, is taken, is over or is skipped stays.
- `TestArtifacts`: a link is good after 59 seconds and a 403 after 60.
- `TestLargeLogs`: a load without its blobs fails and names both digests that the log lacks.
- `docs/releases/v0.0.9.md` has no line of this card: v0.0.8 had no Buildkite.

**Telling a log, cheaply**: `"log": "text"` in `job_finished`, over the control plane or in a seed; `job_log_written` for one that grows; and over 64 KiB, `PUT /_twin/blobs/{digest}` and then its digest and size.

**Decisions**

- **A job's number is its name in events and nothing else.** It counts the jobs made before it, so 307's seeds mean what they did. Where a job is listed is `jobs.place`, a text that sorts as the build's order and never changes: an upload gives its steps places between two others and moves none, and a cursor stays good while steps are uploaded.
- **A step's place is its identity for the function**, which takes the latest job of each place. So a retry (K8) is one more row with the same `place` and `rule` and a new number, and the earlier attempt's row is never written again. No event makes such a row yet, so this isn't tested.
- **An agent is `agent:<organisation>/<name>`** as an actor. The harness can still report of any job, as in 307's seeds, and `agent` is then left out of the job, since nobody said which it was.
- **Two pages speak of an uploaded step and a failed uploader**, and one reading fits both: the step waits for its uploader to end, not to pass.
- **An upload is kept as its document**, a text that is JSON or YAML, and read again at each load.
- **`header_times` are worked out from the log** as it is sent, from the agent's own timestamps, and aren't told.
- **HTML only where a page says enough**: a log with no terminal codes. Agents since v4 put a timestamp on every line, so for most real logs it is a 501 that names the reason. K46 is the way out: Buildkite's renderer is a Go package.
- **What is large is sent after the twin is let go**, by `x.after`, for operations marked `by hand` in `served.txt`.

**In the engine**, `blob.OpenDir`: what `github-twin` did with its `-blob-dir`, now shared by both commands.

**Measured**, on this machine while others used it: a log of 100 MB as JSON at some 250 MB/s, with 120 allocations. A page of 100 of 5,000 artifacts takes 5 to 10 ms, the last or a filtered one too. A page of 100 builds of ten jobs takes 60 ms as before (57 to 60 ms in card 307, side by side), and 115 ms and 2.8 MB where each job shows its agent, measured while the machine was busier. An event of a build of 4,000 jobs takes 9.5 ms, where it took 6.5. `BenchmarkArtifacts`, `BenchmarkLargeBuild` and `BenchmarkWriteJSON` repeat most of it.

**For later cards**

- K7: a rule's outcome can have a `log`, a `builddomain.Content`. A text is enough for a short one; for a digest, `Scripted` has to be a `blob.Namer`. Its events can be the harness's, with no agent, or a made-up agent's that it connects first. An agent that has gone leaves its name free, and one agent has one job at a time.
- K8: a lost agent whose job its step would retry is refused, by `JobFinished.checkRetry`, as an end is. `BUILDKITE_RETRY_COUNT` is a literal 0, and `BUILDKITE_TIMEOUT` isn't there. `agent_stopping` with `force` on an agent at work waits for `job_canceled`. The function has no cancelled dependency yet.
- K9: `agent.*` webhooks have their events here. A job's log and artifacts aren't in a payload.
- Not served, by name: step uploads (their schema isn't in the description), deleting a log, and an artifact in somebody's own bucket.
- 317, Actions' logs: `joblog.Reader` reads a log kept in pieces without holding it, and would have to move to the engine to be shared.

**Least sure**: what a log answers before its job starts (K43); which lines make `header_times`; which variables `env` has beyond the example (K44); that a pipeline's own `agents` don't reach uploaded steps (K41).

`mise run verify` exit 0, `mise run gen:check` exit 0, `mise run contracts` 221 of 221. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained), unmoved; no recording changed. The race detector passed on the server, `joblog` and the command. Nothing the agreement suite selects, samples or skips changed, and no mutants were run. Network: pages of `buildkite.com/docs` only.

### After the review

Outside models agreed on 450 random builds with 1,000 uploads, on 268 growing logs and on the scopes. Fixed, each with a test:

- **An upload's top-level `env` reaches every command that hasn't started**, and later uploads', as the page says (B74). It reached the uploaded steps alone, which was labelled believed and was wrong. A job keeps what it had as it started. That a step's own `env` is over it is believed (K41).
- **An agent of one organisation can't touch another's job.** It could take one where both had a cluster of one name, and the domain and the projection then disagreed. An agent reports in its own organisation alone, and clusters are compared by a number of their own. The other events that name two things of different owners look both up in one organisation already.
- **A client that leaves a log** ends the reading of it, as JSON and as HTML.
- **An artifact's path** can't have an empty segment, `.` or `..`: a client folds them, and the signature then fails.
- **`bytes=-` with a number too large for a machine** is all of the log.
- **A range of a download that isn't there** is S3's XML and not Go's text.
- **A step whose uploader isn't in the build** counts as nobody's, and not as the first step's. No event makes one until K8.

**Left as it is**: making a build of 4,000 jobs holds the twin for about half a second (460 to 540 ms here, on a busy machine). Some 27% of the time measured was holding the body against the description, some 27% reading the steps, three times over, and the rest is mostly the event. The first could be done after the lock is let go, but the generated server encodes inside it, so all operations on builds would have to be served by hand for a quarter of the time.

**For K8**, [in its card](../backlog/buildkite-cards.md): what an upload with `replace` does to a retry that is pending, where the projection and the domain would differ.

- **An altered signature of a link** is refused: the text is compared, as several decode to the same bytes.

After these, `mise run verify`, `mise run gen:check` and `mise run contracts` exit 0, and the fidelity total is the same.
