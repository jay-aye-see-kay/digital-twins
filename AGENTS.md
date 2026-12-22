# AGENTS.md

This repo builds **digital twins** of the services that dev-tooling pipelines read, starting with GitHub. It is a single Go module, `github.com/jay-aye-see-kay/digital-twins`.

A digital twin is an ambitious, high-fidelity behavioural clone of a service, very accurate for the surface its consumers use and honest ("not implemented") about everything else. It is never a "mock", "fake" or "stub": shallow canned responses are the failure mode this project exists to avoid. There is little prior art and little training data for this, so reason from first principles and from real GitHub's behaviour, not from what a typical test double looks like.

## Goal

A single binary (run however people like, for example in Docker; [how it ships](docs/tools-and-shipping.md)) that finds its runtime dependencies, such as `git`, on the machine and degrades without them, that consumers can point at instead of `api.github.com`, and can't tell the difference for what's in scope, with time, data and faults under the test's control. We judge the twin by its **fidelity score against real GitHub**, not by reading its code.

The twin is scoped by **GitHub domains**, not by any consumer's calls. A domain in scope is modelled from GitHub's own specs and docs and served over **both GraphQL and REST** from the one projection, because consumers can and will switch between them. No single consumer is the spec.

- Within a domain, v1 models the **core fields**. Every other field, operation and endpoint returns an explicit "not implemented" error. Never a plausible-looking `null`, empty list or default: a silent default is how a twin turns into a fake.
- Writes are in scope, milestone by milestone ([the decision](docs/writes-now.md), [scopes](docs/milestones-scope.md)): each domain is taken to 100% for reads and writes together. The first domain is is organisations: organisations, repositories, actors, membership and repository permissions, including what each kind of viewer can see. The second is pull requests: pull requests, changed files, issue comments, reviews, review threads and comments, reactions, and commits. [domain.md](docs/domain.md) is the model; see [the decision](docs/organisation-domain-first.md).
- Later: Copilot data, webhooks, and a Buildkite twin on the same engine. See `tasks/backlog/`.

Keep the door open: no decision should block a read-write twin (e.g. an agent posting PR comments for another team) or an open-source release.

## Architecture rules

The twin is an **event log plus a SQLite projection**, run as a **deterministic simulation**: a single writer and a simulated clock.

**Events and projection**

- Events record causes, never effects: "comment posted", "review submitted", "commits pushed", "reaction added". Derived fields (`updatedAt`, counts, `reviewDecision`, `mergeable`) are computed by the projection, never stored in events. Otherwise the fixture author is modelling GitHub's rules, not the twin.
- One append function. Every source of events goes through it: the seed file, the `/_twin` control endpoints, and later API writes and git push hooks. Nothing writes to SQLite directly.
- The projection is SQLite via `modernc.org/sqlite` (pure Go, no cgo). It applies one event at a time; a full rebuild is fine in tests.
- Not full event sourcing: no aggregates, CQRS framework or snapshots. Events are test fixtures, so a schema change means regenerating fixtures, not migrating them.
- Validate references when loading events: a comment on a PR that doesn't exist fails loudly.
- Every event records its actor.

**Ticks, sequence and clock**

- One tick per event: apply the event, then run the systems (`updatedAt` bumps, `reviewDecision`, mergeability) in the same tick. No concurrency. Brute-force recalculation is fine at test scale.
- Every event gets a monotonically increasing **sequence number**. Order and causality always use the sequence, never timestamps. IDs come from the sequence, so ordering by ID matches GitHub's tie-break.
- Timestamps come from the clock and may repeat, so same-second ties (common on GitHub) can be tested. Assert that timestamps never decrease as the sequence rises.
- Clock modes: manual (the harness advances it), fixed step per write (0 for tie tests, 1 s by default), or wall clock (for agents using the twin interactively). The clock only moves forward.
- Visibility: the state is every event applied up to the clock's now. Seeded future events appear as the clock reaches them.
- GitHub's "async" behaviour is a visibility rule, not a background job. For example, `mergeable` is computed in the tick but reads `null` until N seconds later; tests can set N to 0.

**Determinism**

- No `time.Now()`, no global `rand`, no map-order or goroutine-order dependence in the twin. The clock and a seeded random source are passed in. Any run replays exactly from its seed and event log.
- IDs are deterministic: database IDs, node IDs, and commit SHAs (via fixed commit dates) are stable across runs.

**Writes.** A write endpoint is a command handler: check the caller's permission, validate against the projection, append an event stamped with the clock's now, apply it, answer from the projection ([what a handler must do](docs/event-log.md#writes)). Seeded and API-created events are the same event. Webhooks come later, from the event stream.

## API layer

Generate the API's shape from GitHub's published specs; write behaviour by hand only where consumers depend on it.

- **Shape:** GraphQL server from GitHub's [public schema](https://docs.github.com/en/graphql/overview/public-schema) via `gqlgen`; REST from the [OpenAPI descriptions](https://github.com/github/rest-api-description) via `ogen`, one per REST API version (`2022-11-28`, the default and the most important, and `2026-03-10`), chosen by the `X-GitHub-Api-Version` header. Field names, nullability, enums and connection shapes come from the specs. Unimplemented operations return "not implemented".
- **Decided for both:** REST uses ogen for the implemented operations, and a route table of all of GitHub's operations answering "not implemented" for the rest ([REST codegen](docs/rest-codegen.md)). GraphQL uses gqlgen on GitHub's whole schema, with a field gate that answers "not implemented" for every field not listed in `fields.txt` ([GraphQL codegen](docs/graphql-codegen.md)).
- **Behaviour by hand:** `updatedAt` bump rules, ordering and tie-breaks, `Link` header pagination, page-size caps (100), rate-limit headers, search caps, `mergeable` timing.
- **Cursors** are opaque keyset cursors (sort key + ID), not offsets or frozen snapshots, so pagination under change behaves like GitHub's and exercises the consumer's duplicate and gap handling.
- **Consistent by default, inconsistent on request:** real GitHub's inconsistencies (`mergeable` starting `null`, search lagging writes, REST issues including PRs) are toggles tests can turn on.
- **Derived state computed properly:** `reviewDecision` (the latest substantive review per reviewer, dismissals, stale approvals), and `mergeable` from a real test merge of the head into the base, made again whenever either moves ([mergeability](docs/domain-pull-requests.md#mergeability)).

## Git

Don't emulate git: write real repos and serve them with real git.

- Bare repos are written from the projection with exact author and committer dates: `gitmodel`'s objects, which it hashes as git does, as loose objects (not go-git; [git](docs/git.md#decisions)).
- `git http-backend` (shelling out is not cgo) serves clones, so protocol details (v2, shallow and partial clones) are faithful. sshd only if SSH clones are needed.
- The `git` binary is a runtime dependency, never linked in: git isn't a library, and libgit2 has no server side and needs cgo ([git](docs/git.md#decisions)).
- Pushes come in through a `pre-receive` hook that turns ref updates into events, all or nothing, carrying the pushed objects' exact bytes, before any ref moves ([pushes](docs/git.md#pushes)). Git 2.31 or later is needed for pushes.
- Fidelity check: the clone and the API agree on SHAs and dates.

## Seeding

- A JSONL seed file loaded at startup, and control endpoints (`/_twin/events`, `/_twin/clock`, `/_twin/faults`, `/_twin/consistency`), all through the one append function.
- Stories are written with a Go fluent builder, e.g. `w.Repo("acme/api").PR(42).By("alice").At(t0).Review(...)`, serialised to JSONL. A seeded random generator for volume comes later.
- A small, curated base world you can talk about (2–3 repos, about 20 PRs, a few named users, fixed dates), plus small targeted stories layered on top for boundaries: 100 vs 101 items at page edges and in nested connections, sync window edges, same-second updates, empty backfill windows, items updated during pagination, and commits with old author or committer dates.

## Fidelity

Implement from the contract. Verify against reality. Report the difference honestly.

- **Contract conformant** (offline, per scenario): implement documented semantics and exercise them through public interfaces with source-linked expectations. Register consumer examples in [the contract suite](docs/contracts.md). A missing recording or unavailable persona isn't a blocker for shipping a supported path. Mark unobserved rules believed and track concrete verification gaps. Don't invent defaults for missing state; explicitly reject unsupported cases before changing the world.
- **Empirically verified** (per observation): compare against real GitHub. Passing contracts, agreement or schema checks never counts as recorded evidence. A contradictory recording needs investigation, not a looser assertion. Milestone MET retains its existing meaning.

No fidelity test enters the suite until it has passed against real GitHub.

1. Features first: the human says which behaviours the twin must cover; each becomes scenarios, and that list is the coverage map.
2. Record once: run each scenario against a dedicated GitHub test org and store a normalised recording (in the spirit of [octokit/fixtures](https://github.com/octokit/fixtures)).
3. Replay often: check the twin against recordings with no GitHub calls, so building needs no token. `mise run fidelity` scores it per area and fails on any divergence that isn't "not implemented" or declared with a root cause ([fidelity replay](docs/fidelity.md)).
4. Group divergences by likely root cause and fix them.
5. A consumer's own end-to-end assertions pass against both the twin and the test org.

Don't edit a recording to make the twin pass. If a recording looks wrong, re-record it against GitHub or raise it with the human. When live evidence is missing, implement behaviour supported by GitHub's pinned specs, documentation and the model. Label those rules **believed**, document which states are unsupported, test them offline and leave a concrete capture task. Never promote a local dry run into evidence. Prefer small read-only probes of existing fixtures before creating new state or requiring new viewers.

Evaluate the original request as well as individual values: a reduced GraphQL retry is diagnostic, not a working client. Review changes to the [unsupported request baseline](docs/fidelity.md#whole-requests-and-regressions). For each domain add ordinary client workflow tests, independent of the replay harness. Machine-followable API links and downloads should work within the configured simulation; test redirects with outbound access forbidden. A workflow test is not a fidelity recording.

Comparing responses: normalise IDs, node IDs, ETags and timestamps. For timestamps compare format (ISO 8601, `Z`, whole seconds), relations (`created_at` ≤ `updated_at`, "this action bumped `updatedAt`") and order, not exact values.

Facts to pin down first: which changes bump a PR's `updatedAt` (captured: not reactions, review comment edits or thread resolution, and reviews bump about 10 s late, coalescing); whole-second ties and their sort order; `mergeable` reading `null` until computed; 404 vs 403 on private repos; rate-limit headers; page-size and search caps. [Raw captures](docs/raw-captures.md) hold real GitHub's answers to most of these, unnormalised, so this work can go ahead without the test org.

## Fault injection

Faults are explicit and scripted through `/_twin/faults` only: no random faults, no special request headers, and the consumer is unmodified.

- Match on HTTP method and path or GraphQL operation name, plus the nth call, the next N calls, or from a point onward.
- Effects: primary and secondary rate limits with GitHub's headers, GraphQL `errors` inside a 200 (with partial `data`, including `RATE_LIMITED`), 502/503, timeouts returned instantly in GitHub's real shape, and git clones failing or cut off.
- A size rule: time out any query whose result exceeds N nodes, computed from the data returned.
- Error shapes are recorded from real GitHub, like everything else.
- Tests assert outcomes (the sync finishes, nothing lost or duplicated, it resumes from the right point), not retry counts.

## Vocabulary

Use deterministic simulation testing (DST) language; the reference points are FoundationDB, TigerBeetle's VOPR and Antithesis. They simulate the world to test their own system; we build the world to test a consumer.

| Term | Meaning here |
| --- | --- |
| Digital twin | The high-fidelity behavioural clone; never "mock" or "fake" |
| Deterministic simulation | Single writer, ticks, all nondeterminism injected |
| Simulated clock, time compression | Twin time is controlled by the harness, not the wall clock |
| Seed and replay | Any run reproduces exactly from seed + event log |
| Fault injection (BUGGIFY-style) | Scripted faults via the control plane |
| Invariants, test oracle | Properties that must always hold; how we know it's right |
| Fidelity test | A scenario verified against real GitHub, replayed against the twin |
| Differential testing | Twin vs real GitHub on the same scenario |
| Metamorphic testing | Relations like "REST and GraphQL agree on the same data" |
| Shrinking | Reducing a failing case to the smallest one |

## Tasks

Work is tracked as cards in `tasks/`: `ready/` (numbered, in order), `done/`, and `backlog/` (unnumbered ideas). When asked to grab the next task, follow [the tasks README](tasks/README.md): take the lowest-numbered card in `ready/` whose dependencies are all in `done/`, do it, add an Outcome, and move it to `done/` in the same commit.

The work is heading through the domain milestones in [tasks/milestones.md](tasks/milestones.md): toward 100% fidelity for reads and writes. Prioritise working consumer workflows across domains; a pending capture need not stall independent implementation. When a card finishes, update its milestone's row.

## Feedback loop

    mise run check    # while working, report-only: go test, golangci-lint, gofmt via golangci-lint, oxfmt on the docs
    mise run verify   # before handing off, may auto-fix: regenerate (mise run gen), gofmt, go mod tidy, lint --fix, oxfmt on the docs, tests
    mise run fidelity # the replay against real GitHub's recordings: fidelity per area, divergences by root cause
    mise run mutants  # the agreement suite's mutation gate: about 50 minutes and most of the machine; main session only, every 10 to 20 cards

Tools come from the Nix flake's dev shell (`nix develop`, or direnv with `.envrc`), pinned by `flake.lock`; [mise](https://mise.jdx.dev) is only the task runner ([tools and shipping](docs/tools-and-shipping.md)). Run everything inside the dev shell. For a narrow loop: `go test ./...`. CI smoke-tests images on main and runs the release gate on version tags.

`mise run mutants` is expensive (about 50 minutes, most of the machine's cores) and is never run per card. A card that changes what the agreement suite selects, samples or skips says so in its Outcome; the main session runs the gate in batches, every 10 to 20 cards (sooner if several such cards pile up), and commits `scores.txt`: `check` must keep killing every mutant `verify` kills ([agreement meters](docs/mutation.md)). **A subagent never runs it**, not even `-only`. The harness refuses to start unless `MUTANTS_I_AM_MAIN=1` is set.

Codegen and cold builds are slow (gqlgen's output takes minutes to compile and lint): run long commands in the background and keep working. Don't clear the Go or golangci-lint caches unless you need a cold timing; to time a rebuild, touch one file instead.

`mise run gen` skips gqlgen and ogen while their inputs are unchanged, and the other generators write only what changed, so a gen with nothing changed takes about a second and leaves every mtime alone. `mise run -f gen` regenerates everything. A new input to a generator goes in its task's `sources` ([inputs](docs/graphql-codegen.md#inputs)).

Generated files on conflict: take either side and run `mise run -f gen`. The hand-edited lists every card appends to (`operations.txt`, both `fields.txt`, `accepted_scopes.txt`) merge as a union of both sides' lines (`.gitattributes`), and their generators and loaders refuse a line listed twice, naming it: remove one.

Lint is strict ([.golangci.yml](.golangci.yml) says why each linter is off). Determinism is enforced: `time.Now`, `time.Since`, `time.Until`, sleeps, timers and tickers are banned outside `internal/clock`, and `math/rand`, `math/rand/v2` and `crypto/rand` are banned outside `internal/rng`. Take a clock or a seeded source as a parameter instead. A `//nolint` must name the linter and say why.

Errors are sentinels (`var ErrX = errors.New(...)`), wrapped with `%w` and checked with `errors.Is`. err113 bans ad hoc errors and `==` comparisons. `errors_test.go` fails on any hand-written type that implements `error`; generated code is exempt, and any other exception goes in its allowed list, with a reason.

## Docs

- [Initial brief](docs/initial-brief.md): the original design brief, from a conversation before any code. It records the original intent and reasoning (options considered, open questions), but some details are already superseded: it describes holdout scenarios, and a v1 scoped to what one pipeline reads rather than to GitHub domains. Where it disagrees with this file or later decisions, they win.
- [Tools and shipping](docs/tools-and-shipping.md): the 2026-12-10 decision: tools from a Nix flake (mise only runs tasks), and the twin as a single binary that uses the `git` it finds and degrades without it.
- [Releasing](docs/releasing.md): alpha `v0.0.N` releases: `mise run release` gates and tags a commit locally, and a tag-triggered workflow (alongside image publishing) gates it again, cross-compiles and publishes a GitHub pre-release.
- [Test org setup](docs/test-org-setup.md): the handover for setting up the GitHub test org, personas and App by hand.
- [Test org](docs/test-org.md): what exists in the `ghtwin-lab` test org, how each actor authenticates, and what we learned setting it up.
- [Writes now](docs/writes-now.md): the 2026-12-03 decision that the twin takes writes, why, the milestone order, and what stays out.
- [Organisation domain first](docs/organisation-domain-first.md): why the organisation domain comes before pull requests.
- [Pull request events](docs/pull-request-events.md): the pull request domain in the engine: event types and who may cause them, identifiers, the git model (real SHAs), projection tables and systems, and decisions.
- [Raw captures](docs/raw-captures.md): real GitHub exchanges captured from the test org by `scripts/capture/`, stored unnormalised in `captures/`: what each scenario covers, the file format, the redactions, how to capture more, and what the 2026-11-29 runs settled.
- [Domain model](docs/domain.md): the GitHub domains the twin models (organisations first): entities, causes, derived state, GraphQL and REST mapping, the visibility matrix and open questions. The pinned specs it is written from are in `specs/github/` (`refresh.sh` fetches the REST description).
- [Issues domain](docs/domain-issues.md): plain issues and pull requests as one model (card 089): the shared number counter and facet tables, identifiers, visibility, `updatedAt`, a plain issue's REST body field by field, open questions, and the file layout milestone 2's cards work in side by side.
- [Pull request domain](docs/domain-pull-requests.md): the second domain, in its own file: pull requests, changed files, issue comments, reviews, threads, reactions and commits, with the `updatedAt`, `reviewDecision`, `isOutdated`, `mergeable` and `authorAssociation` rules, REST against GraphQL, and its open questions.
- [Event log](docs/event-log.md): the envelope, the one append function, the domain pattern later domains extend, JSONL, deterministic IDs, and what's not in the log yet.
- [Projection](docs/projection.md): the SQLite projection: ticks, systems, the organisation schema, how reads see only what is visible, the read trace hooks, and where later domains and systems plug in.
- [Server](docs/server.md): the `github-twin` binary: flags, the one mutex that serialises the twin, how bearer tokens map to viewers (with what GitHub returns, observed), the `/_twin` control plane, and how handlers get the viewer and a reader.
- [Base world](docs/base-world.md): the curated `acme` world the twin starts from (who is who, which fake token is which viewer, the repositories and their permissions), the `internal/story` builder that tells it, and the named stories layered on it (page edges, sync windows and ties, backfill, pagination under change, old commit dates, and the Apps that write to pull requests) with their tests through both APIs; the seeds are generated by `mise run gen`.
- [REST codegen](docs/rest-codegen.md): how the REST API is generated (ogen for implemented operations, a route table for the rest), the evidence, the not-implemented response, and how to regenerate (`mise run gen`).
- [API agreement tests](docs/api-agreement.md): how GraphQL and REST are checked to agree about the same world, the declared differences, how a new domain adds its entities, and the shards the suite runs as (one test package each, side by side), and the read traces that let `check` skip, and `verify` cross-check, the comparisons a change can't affect.
- [GraphQL codegen](docs/graphql-codegen.md): how the GraphQL API is generated (gqlgen on the whole schema, a field gate for what's implemented), the evidence, the not-implemented error, and how to implement a field and regenerate.
- [REST organisation domain](docs/rest-organisation.md): which REST operations serve the organisation domain, how each body is made field by field (modelled, derived or a documented constant, never filler), what each viewer gets, how pagination and the `Link` header work, and what of it was observed on real GitHub.
- [GraphQL organisation domain](docs/graphql-organisation.md): which GraphQL fields resolve for the organisation domain, what each viewer sees, how connections, cursors and errors behave, and what of it was observed on real GitHub.
- [REST pull requests](docs/rest-pull-requests.md): the pull request domain over REST: the 17 operations, where each field comes from (modelled, derived or a documented constant), the query parameter quirks, media types and the diff and patch, `Link` headers and 404s, what was observed on real GitHub, and what is deferred.
- [Rate limits](docs/rate-limits.md): budgets per caller and resource on the simulated clock, GraphQL query cost and the node limit, REST ETags, `Last-Modified` and 304s, with the evidence for each rule and what is declared.
- [Faults](docs/faults.md): the `/_twin/faults` control plane: rules as events, matching and counting calls, each effect's shape (rate limits, 502, 503, timeouts) with its evidence, and what replay means when firings depend on requests.
- [Consistency settings](docs/consistency.md): the `/_twin/consistency` delays (a late, coalescing `updatedAt` bump, `mergeable` null after a change), fixed in the tick and hidden at read time, with their evidence and what isn't modelled.
- [GraphQL pull requests](docs/graphql-pull-requests.md): which GraphQL fields resolve for the pull request domain, visibility, the keyed and positional cursors, derived fields and constants, what is not implemented, and what was observed on real GitHub.
- [Checks and statuses](docs/checks.md): milestone 5 over REST and GraphQL: commit statuses, App check runs and suites, GraphQL mutations and rollups, seeded required checks, the merge gate and GitHub Actions as a check source. Includes what is believed and what is refused.
- [Diffs](docs/diffs.md): how changed files are computed as GitHub shows them (git's default diff with one more line of inter-hunk context, function headings, rename detection, binary files, the patch size cap), a pull request's whole diff and patch (`git diff` and `git format-patch`), the cli/cli evidence, the git oracle, and what isn't modelled.
- [App writers](docs/app-writers.md): the contract for pull request comments, reviews and threads written with an App's installation token (cards 150 to 158): grants, ownership and what a review counts for, kept apart; each operation's answer, refusals and evidence; and what is still unknown. An App's own conversation comments, reviews, inline comments and threads are built (a verdict counts by its installation's `contents:write`, inferred; unknown cases are refused), and it resolves only the threads it started.
- [Checks domain](docs/domain-checks.md): milestone 5's model: commit statuses, check runs and suites, the status check rollup, required checks read from a seeded branch rule and the merge gate, GitHub Actions as a check source, who may cause what (check writes need an App), REST against GraphQL, and its open questions.
- [Git domain](docs/domain-git.md): milestone 3's model: a repository's data as git's objects (blobs, trees with modes, commits with exact bytes, annotated tags), reached from a story's commit specs or from objects a client sends, hashed as git does; what is built and what later cards add.
- [Git](docs/git.md): how clones are served over smart HTTP at GitHub's paths: bare repositories written from the projection, `git http-backend`, the refs (`refs/pull/N/head`), who may clone what with GitHub's observed answers, how to point a consumer at it (`insteadOf`), and why not go-git.
- [Milestone scopes](docs/milestones-scope.md): what each milestone covers (REST operations by operationId, GraphQL fields and mutations, git transports), what is out or later and why, who each operation is recorded as, and how `mise run fidelity` says a milestone is at 100%; the lists in `docs/scope/` are generated from `internal/scope`'s rules.
- [Fidelity replay](docs/fidelity.md): how captures become recordings, how they replay against the `ghtwin-lab` lab world, how values are matched and scored, and the declared divergences by root cause; `mise run fidelity`.
- [Agreement scaling](docs/agreement-scaling.md): the 2026-12-03 decision on keeping the agreement suite fast as domains are added without losing what it catches (measured growth, mutant kill rates, why Go's test cache can't skip it), and cards 057 to 062.
- [Agreement meters](docs/mutation.md): the mutation harness and gate (`mise run mutants`: which tier kills each of a list of realistic bugs, and a failure if `check` misses one `verify` kills), how to add a mutant, and the request counter (`AGREEMENT_STATS`).
- Put new docs in `docs/` and link them here. Be concise, describe how things work now, use mermaid for diagrams, and start each doc with a `#` heading and a one-line `>` summary.
- Record decisions that change direction as short notes in `docs/`, so the brief isn't the only record of intent.
