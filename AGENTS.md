# AGENTS.md

This repo builds **digital twins** of the services that dev-tooling pipelines read: GitHub, which came first and is the largest, Buildkite, and npm's registry. It is a single Go module, `github.com/jay-aye-see-kay/digital-twins`.

A digital twin is an ambitious, high-fidelity behavioural clone of a service, very accurate for the surface its consumers use and honest ("not implemented") about everything else. It is never a "mock", "fake" or "stub": shallow canned responses are the failure mode this project exists to avoid. There is little prior art and little training data for this, so reason from first principles and from real GitHub's behaviour, not from what a typical test double looks like.

## Goal

A single binary for each service, `github-twin`, `buildkite-twin` and `npm-twin` ([how they ship](docs/tools-and-shipping.md)), that finds its runtime dependencies, such as `git`, on the machine and degrades without them, that consumers can point at instead of the real one, such as `api.github.com`, and can't tell the difference for what's in scope, with time, data and faults under the test's control. We judge a twin by its **fidelity score against the real service**, not by reading its code. Only GitHub's has recordings to be scored on; what the others rest on, [each rule says](docs/labels.md).

The three stand on [one engine](docs/server.md#the-engine), and none imports another. Most of this file was written for GitHub's twin, and names GitHub; the rules hold for all three unless [Buildkite's](docs/buildkite.md) or [npm's](docs/npm.md) design says otherwise.

GitHub's twin is scoped by **GitHub domains**, not by any consumer's calls. A domain in scope is modelled from GitHub's own specs and docs and served over **both GraphQL and REST** from the one projection, because consumers can and will switch between them. No single consumer is the spec.

- Within a domain, v1 models the **core fields**. Every other field, operation and endpoint returns an explicit "not implemented" error. Never a plausible-looking `null`, empty list or default: a silent default is how a twin turns into a fake.
- Writes are in scope, milestone by milestone ([scopes](docs/milestones-scope.md)): each domain is taken to 100% for reads and writes together, organisations first, including what each kind of viewer can see.
- Later: Copilot data, and the rest of webhooks.

Keep the door open: no decision should block a read-write twin (e.g. an agent posting PR comments for another team) or an open-source release.

## Architecture rules

**Being replaced**: the event log and the second copy of the state go, by [one state](docs/one-state.md) and cards 394 to 415. Where this file or another disagrees with that decision, the decision wins, and so do its rules for working on a card. All other cards wait until 415 is done.

The twin is an **event log plus a SQLite projection**, run as a **deterministic simulation**: a single writer and a simulated clock.

**Events and projection**

- Events record causes, never effects: "comment posted", "review submitted", "commits pushed", "reaction added". Derived fields (`updatedAt`, counts, `reviewDecision`, `mergeable`) are computed by the projection, never stored in events. Otherwise the fixture author is modelling GitHub's rules, not the twin.
- One append function. Every source of events goes through it: the seed file, the `/__control` control endpoints, API writes and git pushes. Nothing writes to SQLite directly.
- The projection is SQLite via `modernc.org/sqlite` (pure Go, no cgo). It applies one event at a time; a full rebuild is fine in tests.
- Not full event sourcing: no aggregates, CQRS framework or snapshots. Events are test fixtures, so a schema change means regenerating fixtures, not migrating them.
- Validate references when loading events: a comment on a PR that doesn't exist fails loudly.
- Every event records its actor.

**Ticks, sequence and clock**

- One tick per event: apply the event, then run the systems (`updatedAt` bumps, `reviewDecision`, mergeability) in the same tick. No concurrency. Brute-force recalculation is fine at test scale.
- Every event gets a monotonically increasing **sequence number**. Order and causality always use the sequence, never timestamps. IDs come from the sequence, so ordering by ID matches GitHub's tie-break.
- Timestamps come from the clock and may repeat, so same-second ties (common on GitHub) can be tested. Assert that timestamps never decrease as the sequence rises.
- The clock steps by each write (1 s by default, 0 for tie tests) and moves when the harness says so, until it is let run, as real time does, from wherever it is (for agents using the twin interactively, and `buildkite-twin`'s [default](docs/buildkite.md#rate-limits)). It only moves forward.
- Visibility: the state is every event applied up to the clock's now. Seeded future events appear as the clock reaches them.
- GitHub's "async" behaviour is a visibility rule, not a background job. For example, `mergeable` is computed in the tick but reads `null` until N seconds later; tests can set N to 0.

**Determinism**

- No `time.Now()`, no global `rand`, no map-order or goroutine-order dependence in the twin. The clock and a seeded random source are passed in. Any run replays exactly from its seed and event log, and the [blobs they name by digest](docs/packages.md#the-blob-store). A saved log [says where its clock was](docs/server.md#a-saved-log), and a load goes on from there.
- IDs are deterministic: database IDs, node IDs, and commit SHAs (via fixed commit dates) are stable across runs.

**Writes.** A write endpoint is a command handler: check the caller's permission, validate against the projection, append an event stamped with the clock's now, apply it, answer from the projection ([how](docs/event-log.md#writes)). Seeded and API-created events are the same event.

## API layer

Generate the API's shape (field names, nullability, enums, connections) from GitHub's published specs; write behaviour by hand only where consumers depend on it.

- **GraphQL:** `gqlgen` on GitHub's whole public schema, with a field gate that answers "not implemented" for every field not listed in `fields.txt` ([GraphQL codegen](docs/graphql-codegen.md)).
- **REST:** `ogen` from GitHub's OpenAPI descriptions for the implemented operations (those with a row in the operations table), and a route table of all of GitHub's operations answering "not implemented" for the rest ([REST codegen](docs/rest-codegen.md)). One description per REST API version (`2022-11-28`, the default and the most important, and `2026-03-10`), chosen by the `X-GitHub-Api-Version` header.
- **Behaviour by hand:** `updatedAt` bump rules, ordering and tie-breaks, `Link` header pagination, page-size caps (100), rate-limit headers, search caps, `mergeable` timing.
- **Cursors** are opaque keyset cursors (sort key + ID), not offsets or frozen snapshots, so pagination under change behaves like GitHub's and exercises the consumer's duplicate and gap handling.
- **Consistent by default, inconsistent on request:** real GitHub's inconsistencies (`mergeable` starting `null`, search lagging writes, REST issues including PRs) are toggles tests can turn on.
- **Derived state computed properly:** `reviewDecision` (the latest substantive review per reviewer, dismissals, stale approvals), and `mergeable` from a real test merge of the head into the base, made again whenever either moves.

## Git

Don't emulate git: write real repos and serve them with real git.

- Bare repos are written from the projection with exact author and committer dates, as `gitmodel`'s loose objects, hashed as git does (not go-git).
- `git http-backend` serves clones, so protocol details (v2, shallow and partial clones) are faithful. sshd only if SSH clones are needed.
- The `git` binary is a runtime dependency, never linked in ([why](docs/git.md#decisions)).
- Pushes come in through a `pre-receive` hook that turns ref updates into events, all or nothing, carrying the pushed objects' exact bytes, before any ref moves. They need git 2.31 or later.
- Fidelity check: the clone and the API agree on SHAs and dates.

## Seeding

- A JSONL seed file loaded at startup, and control endpoints (`/__control/events`, `/__control/clock`, `/__control/runners`, `/__control/faults`, `/__control/consistency`): [how to make a world](docs/your-own-world.md).
- Stories are written with a Go fluent builder, e.g. `w.Repo("acme/api").PR(42).By("alice").At(t0).Review(...)`, serialised to JSONL. A seeded random generator for volume comes later.
- A small, curated base world you can talk about (2–3 repos, about 20 PRs, a few named users, fixed dates), plus small targeted stories layered on top for [boundaries](docs/base-world.md#boundary-stories).

## Fidelity

Implement from the contract. Verify against reality. Report the difference honestly.

- **Contract conformant** (offline, per scenario): implement documented semantics and exercise them through public interfaces with source-linked expectations. Register consumer examples in [the contract suite](docs/contracts.md). A missing recording or unavailable persona isn't a blocker for shipping a supported path. Don't invent defaults for missing state; explicitly reject unsupported cases before changing the world.
- **Empirically verified** (per observation): compare against real GitHub. Passing contracts, agreement or schema checks never counts as recorded evidence, nor towards MET. A contradictory recording needs investigation, not a looser assertion.

No fidelity test enters the suite until it has passed against real GitHub.

1. Features first: the human says which behaviours the twin must cover; each becomes scenarios, and that list is the coverage map.
2. Record once: run each scenario against a dedicated GitHub test org and store a normalised recording.
3. Replay often: check the twin against recordings with no GitHub calls, so building needs no token. `mise run fidelity` scores it per area and fails on any divergence that isn't "not implemented" or declared with a root cause.
4. Group divergences by likely root cause and fix them.
5. A consumer's own end-to-end assertions pass against both the twin and the test org.

Don't edit a recording to make the twin pass. If a recording looks wrong, re-record it against GitHub or raise it with the human. When live evidence is missing, implement what GitHub's pinned specs, documentation and the model support, label those rules **believed** ([the labels](docs/labels.md)), document which states are unsupported, test offline and leave a concrete capture task. Never promote a local dry run into evidence. Prefer small read-only probes of existing fixtures before creating new state or requiring new viewers.

Evaluate the original request as well as individual values: a reduced GraphQL retry is diagnostic, not a working client. Review changes to the [unsupported request baseline](docs/fidelity.md#whole-requests-and-regressions). For each domain add ordinary client workflow tests, independent of the replay harness. Machine-followable API links and downloads should work within the configured simulation; test redirects with outbound access forbidden. A workflow test is not a fidelity recording.

Comparing responses: normalise IDs, node IDs, ETags and timestamps. Compare timestamps by format, relations and order, not value.

## Fault injection

Faults are explicit and scripted through `/__control/faults` only: no random faults, no special request headers, and the consumer is unmodified.

- Match on HTTP method and path or GraphQL operation name, plus the nth call, the next N calls, or from a point onward.
- Effects: primary and secondary rate limits with GitHub's headers, GraphQL `errors` inside a 200 (with partial `data`, including `RATE_LIMITED`), 502/503, timeouts returned instantly in GitHub's real shape, and git clones failing or cut off.
- A size rule: time out any query whose result exceeds N nodes, computed from the data returned.
- Error shapes are recorded from real GitHub, like everything else.
- Tests assert outcomes (the sync finishes, nothing lost or duplicated, it resumes from the right point), not retry counts.

## Vocabulary

Use deterministic simulation testing (DST) language; the reference points are FoundationDB, TigerBeetle's VOPR and Antithesis. They simulate the world to test their own system; we build the world to test a consumer.

| Term | Meaning here |
| --- | --- |
| Deterministic simulation | Single writer, ticks, all nondeterminism injected |
| Simulated clock, time compression | Twin time is controlled by the harness, not the wall clock |
| Seed and replay | Any run reproduces exactly from seed + event log (+ the [blobs](docs/packages.md#the-blob-store) it names) |
| Fault injection (BUGGIFY-style) | Scripted faults via the control plane |
| Invariants, test oracle | Properties that must always hold; how we know it's right |
| Fidelity test | A scenario verified against real GitHub, replayed against the twin |
| Differential testing | Twin vs real GitHub on the same scenario |
| Metamorphic testing | Relations like "REST and GraphQL agree on the same data" |
| Shrinking | Reducing a failing case to the smallest one |

## Tasks

Work is tracked as cards in `tasks/`: `ready/` (numbered, in order), `done/`, `backlog/` (unnumbered ideas) and `ideas/` (explorations). When asked to grab the next task, follow [the tasks README](tasks/README.md).

The work goes through the domain [milestones](tasks/milestones.md), toward 100% fidelity for reads and writes. Prioritise working consumer workflows across domains; a pending capture need not stall independent implementation.

## Feedback loop

    mise run check    # while working, report-only: tests, lint, formatting (docs too)
    mise run verify   # before handing off, may auto-fix: regenerate, format, go mod tidy, lint --fix, all tests
    mise run fidelity # the replay's report alone (verify prints it too)
    mise run mutants  # the agreement suite's mutation gate: main session only (below)

Tools come from the Nix flake's dev shell (`nix develop`); mise is only the task runner ([tools and shipping](docs/tools-and-shipping.md)). Run everything inside the dev shell. For a narrow loop: `mise run t -- ./internal/server -run TestName`, which runs `go test` on 2 cores; a bare `go test` uses every core and is no faster ([how the checks run](docs/tools-and-shipping.md#how-the-checks-run)).

`mise run mutants` takes most of the machine, for ten minutes or more, and is never run per card. **A subagent never runs it**, not even `-only`. A card that changes what the agreement suite selects, samples or skips says so in its Outcome; the main session runs the gate every 10 to 20 cards, sooner if several such cards pile up ([the rule](docs/mutation.md#the-rule-for-cards)).

`check` and `verify` don't run a test package again that has passed with the same code, files and environment, in any checkout on the machine: `scripts/test.sh -why` says what would run, and `SUITE_FRESH=1` runs it all ([what is in the key](docs/tools-and-shipping.md#tests-that-passed-arent-run-again)). A test that starts a process names what of the checkout it reads.

Codegen and cold builds take minutes: run long commands in the background and keep working. Don't clear the Go or golangci-lint caches unless you need a cold timing; to time a rebuild, touch one file instead.

`mise run gen` skips gqlgen and ogen while their inputs are unchanged; `mise run -f gen` regenerates everything. A new input to a generator goes in its task's `sources`.

Generated files on conflict: take either side and run `mise run -f gen`. The lists every card appends to (the operations table, `internal/github/optable/*.txt`, both `fields.txt`, the event type table, `internal/eventlog/typetable/*.txt`, and the contract registry, `cmd/contracts/contracts.txt`) merge as a union of both sides' lines, and a line listed twice is refused, by name: remove one.

Lint is strict (`.golangci.yml` says why each linter is off). Determinism is enforced: `time.Now`, `time.Since`, `time.Until`, sleeps, timers and tickers are banned outside `internal/clock`, and `math/rand`, `math/rand/v2` and `crypto/rand` outside `internal/rng`. Take a clock or a seeded source as a parameter instead. A `//nolint` must name the linter and say why.

Errors are sentinels (`var ErrX = errors.New(...)`), wrapped with `%w` and checked with `errors.Is`: no ad hoc errors or `==`. `errors_test.go` fails on a hand-written type that implements `error`; an exception goes in its allowed list, with a reason.

## Docs

Each fact has one home; elsewhere, link to it. Put new docs in `docs/` and link them here. Be concise, describe how things work now, use mermaid for diagrams, and start each doc with a `#` heading and a one-line `>` summary. Record decisions that change direction as short notes in `docs/`.

### Updating the docs

A feature card updates **one domain doc**: the rule, how sure we are ([captured](docs/labels.md), with scenario and step; or believed, with its source) and any open question. Only if it applies, also: an API doc, when REST or GraphQL does something of its own; the index, for a new doc; `tasks/milestones.md`, when a milestone's status changes (not when a card finishes).

What the card did, dates, counts and scores go in its Outcome, never in a doc.

### Index

**Domains**: the model, evidence and open questions

- [domain](docs/domain.md): organisations, repositories, users, teams, permissions, visibility
- [domain-issues](docs/domain-issues.md): issues, and what pull requests share with them
- [domain-pull-requests](docs/domain-pull-requests.md): reviews, threads, `updatedAt`, `mergeable`
- [domain-git](docs/domain-git.md): objects, refs, commits, contents
- [domain-checks](docs/domain-checks.md): statuses, check runs, suites, rollup
- [domain-deployments](docs/domain-deployments.md): deployments and their statuses, what a deployment verifies, inactive deployments
- [domain-releases](docs/domain-releases.md): releases, their tags, drafts, the latest
- [actions](docs/actions.md): workflow runs, jobs and workflow files: what is built, and the design of the rest
- [actions-config](docs/actions-config.md): Actions' configuration over REST: variables, the `vars` context, secrets, whether Actions is on
- [actions-runner](docs/actions-runner.md): who runs a job's steps: the decision, and the runner beside the twin
- [buildkite](docs/buildkite.md): a second twin, of Buildkite: what is built, and the design of the rest
- [npm](docs/npm.md): a third twin, of npm's own registry: what is built, and the design of the rest
- [slack](docs/slack.md): a fourth twin, of Slack, headless: a design, and nothing of it built
- [domain-branch-protection](docs/domain-branch-protection.md): rules by pattern, merges and pushes under them, bypass, CODEOWNERS
- [rulesets](docs/rulesets.md): the design: how they combine with protection, bypass, refusals
- [merge-queue](docs/merge-queue.md): entries, groups, required checks on a group, landing and timeouts, webhooks; by a ruleset or by protection
- [app-writers](docs/app-writers.md): what an App's token may write

**APIs**: fields, operations, quirks, refusals

- [rest-organisation](docs/rest-organisation.md), [graphql-organisation](docs/graphql-organisation.md)
- [rest-pull-requests](docs/rest-pull-requests.md), [graphql-pull-requests](docs/graphql-pull-requests.md)
- [checks](docs/checks.md): over both APIs
- [diffs](docs/diffs.md): changed files and patches
- [git](docs/git.md): clones and pushes
- [rate-limits](docs/rate-limits.md): budgets, query cost, ETags

**Engine**

- [your-own-world](docs/your-own-world.md): seeds for each twin, for whoever uses one; the events of [github-twin](docs/events-github.md), [buildkite-twin](docs/events-buildkite.md) and [npm-twin](docs/events-npm.md), generated
- [event-log](docs/event-log.md): add an event type or a write
- [projection](docs/projection.md): tables, systems, add a feature
- [pull-request-events](docs/pull-request-events.md): that domain's event types
- [server](docs/server.md): flags, tokens, Apps, the control plane, the engine under every twin
- [webhooks](docs/webhooks.md): deliveries to an App
- [events-feed](docs/events-feed.md): `activity/events`, for consumers that poll
- [packages](docs/packages.md): the package model, the blob store, and the container and npm registries
- [faults](docs/faults.md), [consistency](docs/consistency.md): scripted failures and delays
- [runners](docs/runners.md): scripted runners for a twin's jobs
- [base-world](docs/base-world.md): the world and stories
- [rest-codegen](docs/rest-codegen.md), [graphql-codegen](docs/graphql-codegen.md): add an operation or a field

**Evidence and tests**

- [labels](docs/labels.md): how sure a rule is, from captured to the twin's own choice
- [fidelity](docs/fidelity.md): recordings, replay, scoring, declarations
- [raw-captures](docs/raw-captures.md): real GitHub's answers
- [public-ci](docs/public-ci.md): what public repositories show of Actions and Buildkite, observed and not captured
- [public-npm](docs/public-npm.md): what npm's public registry and its downloads API show, observed and not captured
- [capture-plans](docs/capture-plans.md): captures ready to run, for any account
- [test-org](docs/test-org.md): the lab org, actors, runbooks; [setup](docs/test-org-setup.md)
- [contracts](docs/contracts.md): consumer workflows checked offline
- [api-agreement](docs/api-agreement.md): REST against GraphQL; its [scaling](docs/agreement-scaling.md) and [mutation gate](docs/mutation.md)

**Plans and shipping**

- [milestones-scope](docs/milestones-scope.md): what each milestone covers, and MET
- [ci-plan](docs/ci-plan.md): a proposal: Actions and the Buildkite twin together, what they share, the decisions, an order
- [one-state](docs/one-state.md): the decision to drop the event log: one copy of the state, snapshots, `/__control`, and how we get there
- [writes-now](docs/writes-now.md), [organisation-domain-first](docs/organisation-domain-first.md): decisions
- [tools-and-shipping](docs/tools-and-shipping.md), [releasing](docs/releasing.md)
- [initial-brief](docs/initial-brief.md): the original intent, partly superseded (holdout scenarios, a one-pipeline v1): this file and later decisions win
