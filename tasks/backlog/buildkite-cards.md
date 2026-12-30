# Buildkite cards

[The Buildkite twin](../../docs/buildkite.md) is the design each of these builds and updates, and its [decisions](../../docs/buildkite.md#decisions-to-make) are the owner's to accept first. [The CI plan](../../docs/ci-plan.md) orders them beside [Actions' cards](actions-cards.md). In order, for the main session to number. Card 249 made the list. None is done.

Every card also: reads again the pages its rules come from and corrects what the design says of them; labels every rule believed, as nothing is captured; takes its refusals from the design's open questions by number; and ends with `mise run verify`. A card of the twin registers a [contract](../../docs/contracts.md) for the workflow it serves.

```mermaid
flowchart LR
    e1[E1 the shell] --> k2[K2 who and tokens]
    e1 --> e3[E3 runner rules]
    e2[E2 the outbox] --> k9[K9 webhooks]
    k1[K1 the description] --> k2
    k2 --> k3[K3 clusters, pipelines]
    k3 --> k5[K5 builds and jobs]
    k4[K4 reading steps] --> k5
    k5 --> k6[K6 agents, logs, artifacts]
    k6 --> k7[K7 rules for jobs]
    e3 --> k7
    k6 --> k8[K8 unblock, retry, time]
    k6 --> k9
    k7 --> k10[K10 a backend end to end]
    k8 --> k10
    k9 --> k10
```

**Can run side by side**: E1 with K1; E2 with K2 and K4; K3 with E3; K7 with K9. K5 is alone among these: it is the state function, which K6 to K8 all change. E2 isn't run beside Actions' card 3.

## The engine, opened

Neither card changes what the GitHub twin does.

### E1. The shell takes its domains

Depends on: none.

The lock, the append function, the clock's control, the schedule's release and the generic half of `/__control` (status, events, clock, dropped, blobs, faults, consistency), in a package that imports no domain of GitHub's. `internal/twin` becomes GitHub's use of it and keeps its callers. The harness's actor comes out of `orgdomain`. A lint rule: the engine imports no twin, `internal/buildkite` nothing of GitHub's, and the reverse.

Done when: a test builds a twin of one toy domain on the shell, appends, moves the clock and reads `/__control/status`; no test of the GitHub twin changes; the lint rule fails on a deliberate import.

Files: `internal/twin`, `internal/server` (`control*.go`), `faultdomain`, `consistdomain`, `hookdomain`, `.golangci.yml`, `docs/server.md`, `docs/event-log.md`.

### E2. The outbox apart from GitHub's payloads

Depends on: none. Not beside Actions' card 3.

`Outbox`, `Sender`, the attempt's event, faults on a delivery, and `/__control/webhooks` with its `deliver` and `wait`, behind an interface a twin implements: which events owe which calls, to where, with what bytes and headers, and what a failure leads to. GitHub's families and catalogue are its implementation.

Done when: every webhook test passes unchanged; a toy rule in a test owes a call with its own signature header, and its attempt is recorded and replayed.

Files: `internal/webhook`, `internal/twin/deliver.go`, `docs/webhooks.md`.

### E3. Runner rules

Depends on: E1.

A domain like faults': `runner_scripted` and `runners_cleared`, by the harness, unstepped, under `/__control/runners`. A rule matches waiting jobs by a name and labels, for the nth, the next N or all, and says when one starts, when it ends and with which outcome, a value the twin reads. The domain answers, for a waiting job a twin describes, what is due and when; the twin's own `Wake` makes its events.

Done when: a toy twin's job is started and ended by a rule at the right seconds on each clock; a saved log loads to the same bytes; a rule that matches nothing changes nothing.

## Slice 1: builds a backend can drive

### K1. The description, and a route for every endpoint

Depends on: none.

`specs/buildkite/rest.yaml`, written from the REST pages: an operation for each documented endpoint, and schemas for what slice 1 serves, each field with its page. The generated route table, answering "not implemented". `specs/buildkite/schema.graphql` pinned by commit, if K8 allows.

Done when: every endpoint of the pages read has a route; a test names a documented endpoint that has none; the description validates.

### K2. Who there is, and tokens

Depends on: E1, K1.

`cmd/buildkite-twin` and `internal/buildkite`: organisations, users, membership, API tokens with scopes, as events, a projection and a story builder. `GET /v2/user`, `/v2/access-token`, `/v2/organizations`. Bearer tokens only; a missing scope's 403; `Link` pagination; both rate limits' headers and the 429.

Done when: a token without `read_user` is refused in Buildkite's shape; a seed loads and saves to the same bytes; `/__control` works as the GitHub twin's does.

### K3. Clusters, queues and pipelines

Depends on: K2.

Their events and reads, and the writes of pipelines (create, update, archive, unarchive, delete) and queues (create, pause and resume dispatch). A pipeline keeps its `configuration` as text and its provider settings as given.

Done when: each body validates against the description; a pipeline's slug follows the documented rule, a taken one included.

### K4. Reading steps

Depends on: none.

A strict, pure reader of a pipeline's steps from YAML or JSON: `command`, `wait`, `block`, `input` and the attributes slice 1 lists, with a reason by name for anything else. What only an agent reads is on a list, and kept.

Done when: a corpus of pipelines written for the test after the documentation's examples reads or gives a reason; no key is dropped without being on the list.

### K5. Builds and jobs

Depends on: K3, K4. Alone among this list's cards.

`build_created`. The pure function of a build's steps and reports: the jobs, each one's state, the build's state and `blocked`. Wait, block, `depends_on`, `soft_fail`, `broken`. The three lists of builds with their filters, one build, create, cancel; the lists of jobs and one job.

Done when: a table test of the function has a wait after a failure, `continue_on_failure`, a block with each `blocked_state`, a dependency that fails with and without leave, and a soft failure; REST shows `passed` where the function says `finished`; a build made over REST and one from a seed are the same event.

### K6. Agents as told, logs and artifacts

Depends on: K5.

`agent_connected` and its kin, `job_accepted`, `job_started`, `job_finished`, `steps_uploaded`, `artifact_uploaded`. The log and artifacts as blobs: a job's log in its three forms, its environment, artifacts with their download link on the clock. The agents' list.

Done when: a story runs a build whose first job uploads the rest; an upload with `replace` drops what hasn't started; a link is refused after its minute; a load that lacks a blob says which.

### K7. Runner rules for jobs

Depends on: K6, E3.

The Buildkite side of `/__control/runners`: jobs matched by step key, label, queue and tags, taken in the documented order of priority, with an exit status as the outcome.

From the review of retries and time (card 322): the twin ends a job 10 seconds after its timeout, so an end that a rule scheduled for later is refused, as the job is over. A rule's end is dropped, or moved into those 10 seconds, when its job is `timing_out`. And a rule has to answer a job that is `canceling` too: nothing else ends one.

Done when: a build made over REST finishes with no story once a rule is set, and stays scheduled without one; a rule that fails the first attempt and passes the second meets an automatic retry.

### K8. Unblocking, retries and time

Depends on: K6.

`job_unblocked` with fields as meta-data, `job_retried` by hand and by rule, rebuild, retry of failed jobs, `job_canceled`. The deadlines: a step's timeout, a scheduled job's expiry, the build's lifetime.

Done when: a job nobody takes expires when the clock passes 30 days and not before; a timed-out job fails its build; a retried job's build leaves `failed` and comes back; nothing is accepted after the lifetime.

From the review of builds (card 307): a retry moves a finished wait back (`scheduled waiting finished`) and clears its `finished_at`, which history mustn't; unblocking the first of two blocks in a row goes from `blocked` to `blocked`, so the kept state doesn't change and `finished_at` stays the first block's.

From the review of agents and uploads (card 316): a retry is a row of `jobs` with its step's `place` and `rule` and a number of its own, and the function takes the latest row of a place. An upload with `replace` deletes the row of a job that is pending. If that is a retry, `readJobs` would then take the earlier, failed attempt for the step's, where the domain (`StepsUploaded.kept`) has dropped the step. The two have to say the same. Which is right isn't documented: that the step is gone, with its earlier attempts left as history, needs a mark on their rows.

### K9. Webhooks

Depends on: K6, E2.

A webhook notification service as an event, with its events, pipelines and branches. `ping`, the four build events and the four job events, with the token or the signature header.

Done when: a build of two jobs with a block between sends each event once, in the log's order; a signature verifies as the documentation's example does; a delivery that fails is recorded and not sent again.

From the review of the outbox (card 301): its `show` hides the token header, which is the raw secret; the answer timeout needs a value and a label; `Owes` reads the projection inside `Projection.Pinned`.

From the review of builds (card 307): two blocks in a row show no change of `state` to send from, and `blocked_state` can change while `state` doesn't, so comparing `state` isn't enough for once each.

### K10. A backend, end to end

Depends on: K7, K8, K9.

A client in a test that makes a pipeline, starts a build, hears `build.finished`, reads the log and an artifact, unblocks, and retries a failure. `bk` against the twin where its commands stay within REST.

## Not carded, and why

- **Flow control** (`if`, `trigger`, `group`, matrix, parallelism, concurrency, intermediate builds, schedules): the next slice, after K5 shows how the function grows.
- **Who may do what** (teams, pipeline permissions): a design section first.
- **GraphQL**: after K1 pins the schema, with its own codegen card.
- **The link to GitHub**: after both twins' slice 1, with an engine card for two logs on one clock: one lock over both shells, and a step that finds the next due time in either log before it moves the clock (shown to be missing in card 297's review). The outbox ([card 301](../done/301-split-webhook-outbox.md)) lacks for it: a method other than POST (updating a check run is a PATCH); an order kept for one commit if a status is tried again later (`pending`, `success`, `pending` was seen in a sketch), so either no retry or an order key; and a token fetched at the send, as headers are frozen when the call is caused.
- **The Stacks API, metrics, the Agent API, a real agent**: late milestones, the last from the agent's source.
- **Captures**: [what to capture](capture-buildkite.md), by role, for when the owner has [an account](../../docs/buildkite.md#evidence).
- **What Buildkite's own clients lack**: [a list](buildkite-client-gaps.md), from running them.
