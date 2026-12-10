# Digital Twins: GitHub twin design brief

Nov 28, 2026 · @Jack

> Update 2026-12-10: where this says the twin is a single hermetic binary shipped with its own `git`, it no longer does. The twin is a single binary that uses the `git` it finds and degrades without it, and tools come from a Nix flake: see [tools and shipping](tools-and-shipping.md).

## Premise, naming and prior art

We are building a domain-specific digital twin of GitHub: very accurate for the surface our dev-tooling data platform uses, not a general clone. A general GitHub clone is not practical; the serious efforts so far all scope to what their consumers call.

- **Naming matters for agents.** Call it a "digital twin" and say the project is ambitious with little training data. "Mock" or "fake" steers agents toward shallow stubs.
- **StrongDM Digital Twin Universe.** Behavioural clones of Okta, Jira, Slack and Google services. Public SDK client libraries used as compatibility targets. End-to-end scenarios kept outside the codebase as a holdout the coding agents never see. [Simon Willison's write-up](https://simonwillison.net/2026/Feb/7/software-factory)
- **AWS Emulator (Nov 2026).** Written entirely by agents in three teams: one writes tests from the API models and verifies them against real AWS, one replays them against the emulator and files grouped divergences, one fixes issues behind a merge gate. Real AWS, not the docs, is the source of truth. [How the agents built it](https://www.aboutamazon.com/news/aws/how-autonomous-ai-agents-built-aws-emulator)
- **Verified fakes.** The older name for the idea: one test suite run against both the fake and the real thing.

## Scope for v1

v1 is a read-only GitHub twin covering exactly what our pipeline reads; everything else returns "not implemented".

- **GraphQL incremental sync.** Pull requests and all their child streams (reviews, comments, commits and so on), fetched in one nested query and windowed on the parent PR's `updatedAt`. Cursors are used only for pagination within a run. `since` filters may come later.
- **REST.** The endpoints we choose to cover, added feature by feature.
- **Copilot data.** Later; data model still unknown.
- **Git clone** over HTTP (SSH if needed).
- **Repo layout.** A Go monorepo called `digital-twins`, GitHub first. Buildkite (pipelines and builds APIs) follows on the same engine; Datadog and PagerDuty much later.
- **Open door.** Read-only now, but no decision should block a read-write twin for other teams (e.g. an agent that posts PR comments) or an open-source release.

## Core architecture

The twin is an event log plus a SQLite projection, run as a deterministic single-writer simulation with a controllable clock.

### Event log and projection

- **Events record causes, never effects.** "Comment posted", "review submitted", "commits pushed", "reaction added". Derived fields (`updatedAt`, counts, `reviewDecision`, `mergeable`) are always computed by the projection, never stored in events. Otherwise the twin isn't modelling GitHub's rules, the fixture author is.
- **One append function.** Every source of events goes through it: seed file, control endpoints, and later API writes and git push hooks. Seeding never writes to SQLite directly.
- **Projection** in SQLite via `modernc.org/sqlite` (pure Go, no cgo). It supports applying one event at a time; a full rebuild is the test-time shortcut.
- **Not full event sourcing.** No aggregates, no CQRS framework, no snapshots. Events are test fixtures, so schema changes mean regenerating, not migrating.
- **Validate references on load.** A comment on a PR that doesn't exist fails loudly at seed time.
- **Every event records who did it**, ready for permissions and writes later.

### Ticks, sequence and clock

- **Single writer, one tick per event.** Each event is applied, then the "systems" run within the same tick: `updatedAt` bumps, `reviewDecision`, mergeability. No concurrency, fully reproducible. Brute-force recalculation is fine at test scale.
- **Sequence number vs timestamp.** Every event gets a monotonically increasing sequence number for order and causality. Its timestamp comes from the clock and may repeat, so same-second ties (common on GitHub) can be tested.
- **Rules:** order and causality always use the sequence, never timestamps. IDs are assigned from the sequence, so ordering by ID matches GitHub's tie-break. Assert on load and every write that timestamps never decrease as the sequence rises.
- **Clock modes:** manual (the test harness advances it), fixed step per write (0 for tie tests, 1 s default), or follow the wall clock (for other teams' agents). The clock only moves forward.
- **Visibility:** state at a point is everything applied up to the clock's "now". Writes land at now and are visible immediately. Seeded future events appear as the clock reaches them.
- **"Async" GitHub behaviour is a visibility rule, not a background job.** E.g. `mergeable` is computed in the tick but reads as `null` until N seconds have passed; tests can set N to 0.

### Determinism

- No `time.Now()` and no global `rand` anywhere in the twin. The clock and a seeded random source are passed in. Any run replays exactly from its seed and event log.
- Deterministic IDs: database IDs, node IDs and commit SHAs (via fixed commit dates) are stable across runs, so recordings stay stable.

### Writes later

A write endpoint becomes a command handler: validate against the projection, append an event stamped with the clock's now, apply it. Harness-seeded and API-created comments are the same event, so the bump rules work unchanged. Webhooks fall out naturally from the event stream.

## API layer

Generate the API's shape from GitHub's published specs; write behaviour by hand only where our app depends on it.

- **Codegen for shape.** REST types, routing and validation from the [OpenAPI description](https://github.com/github/rest-api-description) via `ogen`. GraphQL server from the [public schema](https://docs.github.com/en/graphql/overview/public-schema) via `gqlgen`. Field names, types, nullability, enums and connection shapes come out right for free. Unimplemented operations return "not implemented".
- **Behaviour by hand.** `updatedAt` bump rules, ordering and tie-breaks, `Link` header pagination, page-size caps (100), rate-limit headers, search caps, `mergeable` timing. All verified by fidelity tests.
- **Cursors.** Opaque to clients, so any encoding is fine. Implement as keyset cursors (sort key + ID), not offsets or frozen snapshots. A too-nice snapshot twin never exercises our duplicate and gap handling.
- **Consistent by default, with switches.** Real GitHub is deliberately inconsistent in places: `mergeable` starts `null`, search lags writes, REST issues include PRs. Model these as toggles tests can turn on.
- **Derived state worth computing properly:** `reviewDecision` (latest substantive review per reviewer, dismissals, stale approvals). Mergeability can be seeded as a "mergeability calculated" event until someone needs real merges; GitHub computes it in the background too.

## Git

Don't emulate git: write real repos and serve them with real git.

- **go-git** (pure Go, community-maintained, originally source{d}) writes bare repos from events, with exact author and committer dates.
- **Real `git http-backend`** serves clones, so protocol details (v2, shallow, partial clone) are faithful. Shelling out to git is not cgo. Add sshd only if SSH clones are needed.
- **Later:** pushes arrive through a `post-receive` hook that turns ref updates into events, so the projection learns about git the same way as everything else.
- **Fidelity check:** clone and API agree on the same SHAs and dates.

## Seeding and test data

Tests use a small hand-curated world you can talk about ("repo A, the fifth PR"), plus small targeted stories for boundaries.

- **Ways in, all through the one append function:** a JSONL seed file loaded at startup; control endpoints (`/_twin/events`, `/_twin/clock`); later, API writes and git pushes.
- **Authoring:** a Go fluent builder for hand-written stories, e.g. `w.Repo("acme/api").PR(42).By("alice").At(t0).Review(...)`, serialised to JSONL. A seeded random generator comes later, for volume.
- **Base world:** 2–3 small repos, about 20 PRs, a few named users. Fixed seed dates; tests move the clock.
- **Boundary stories, layered onto the base world:**
  - Page boundaries: a PR with exactly 101 comments; a repo with 101 PRs; nested connections at 100 and 101.
  - Window boundaries: PRs updated just either side of a sync window edge; many updates in the same second.
  - Backfill chunking: PRs spread across several hourly windows with empty windows between.
  - Pagination under change: start paginating, update an item on an earlier page, finish; assert every item synced exactly once.
  - Commit dates set by the client: commits pushed today with old author or committer dates (rebases, cherry-picks).
- **Load tier (later, nightly):** one generated repo at real scale (about 30,000 PRs) to check memory, timeouts and that per-tick recalculation stays fast. Not in the first pass.

## Fidelity and verification

We judge the twin by a fidelity score against real GitHub, not by reading its code. The core rule: **no test enters the suite until it has passed against real GitHub.**

### Roles

- **Builder agent:** implements the twin. Can read the fidelity tests but not edit them, guarding against honest drift ("this test looks wrong, I'll fix it") more than cheating.
- **Inspector agent:** owns a dedicated GitHub test org and token. Writes scenarios, runs them against real GitHub, records normalised responses, and checks the twin against them. Probes awkward cases on purpose.

### Loop

1. **Features first.** You say which features and behaviours the twin must cover. The inspector turns each into scenarios, and that list is the coverage map.
2. **Record once.** The inspector runs each scenario against real GitHub and stores a normalised recording (in the spirit of [octokit/fixtures](https://github.com/octokit/fixtures)).
3. **Replay often.** The twin is checked against recordings with no GitHub calls, so the builder never needs a token and rate limits don't matter.
4. **Group divergences** by likely root cause and file them as issues for the builder.
5. **Holdout.** The inspector keeps about 20% of scenarios private and reports only their pass rate. Visible suite at 98% but holdout at 70% means the twin is fitting the tests, not GitHub.
6. **Final check.** Our app's own end-to-end assertions pass against both the twin and the real test org.

### Comparing responses

- Normalise what legitimately differs: IDs, node IDs, ETags, timestamps.
- For timestamps, compare format (ISO 8601, `Z`, whole seconds), relational rules (`created_at` ≤ `updated_at`, "this action bumped `updatedAt`") and relative order, not exact values. Real GitHub stamps most actions with server time.
- An event-script applier can replay the same story against the real org via the API, giving both systems the same history.

### Known facts to pin down first

- Every change to a PR or its children bumps the PR's `updatedAt`, **except reactions on comments** (from our own investigation; needs a recorded test).
- Whole-second timestamp ties and their sort order.
- `mergeable` reads `null` until computed.
- 404 vs 403 on private repos; rate-limit headers; page-size and search caps.

### Test org practicalities

- Needs at least two accounts: you can't approve your own PR. A GitHub App plus a machine user; check GitHub's terms on machine accounts.
- Copilot data may need real seats and real activity; check minimums before relying on recordings.

### What you read

A per-run fidelity report: pass rate by area (PRs, reviews, REST, git, later Copilot), holdout score, new divergences, and anything the builder marked "can't match".

## Error injection

Faults are explicit, scripted and set only through the control plane (`/_twin/faults`); no random faults, no special request headers, and the app under test stays unmodified.

- **Matching:** HTTP method and path, or GraphQL operation name, plus when: the nth call, the next N calls, or from a point onward.
- **Effects:**
  - Primary rate limit: 403/429 with `x-ratelimit-remaining: 0` and reset headers.
  - Secondary rate limit: 403 with `retry-after`.
  - GraphQL errors inside a 200: an `errors` array, possibly with partial `data`, including `RATE_LIMITED`.
  - Server errors: 502/503.
  - Timeouts, returned instantly using GitHub's real timeout response shape; no real waiting.
  - Git: clone failing or cut off partway.
- **Size threshold rule:** "time out any query whose result exceeds N nodes", computed from the actual data returned. Deterministic, and it tests whether the sync shrinks page sizes or paginates nested connections (e.g. 25 PRs with 110 comments fails, 10 PRs passes).
- **Modelled limits (optional):** the twin counts a real request budget, including GraphQL point costs.
- **Assert outcomes, not retries:** the sync finishes, nothing is lost or duplicated, it waits for reset and `retry-after`, and resumes from the right point. These survive refactoring.
- **Fidelity:** the inspector records real error shapes once (headers, bodies, GraphQL error types) so injected errors match GitHub's.
- **Growth:** start with documented errors, then add each unexpected error seen in production.

## Options considered

We chose an owned model (event log + projection) with codegen underneath; the alternatives below were weighed and set aside.

| Option | Verdict | Why |
| --- | --- | --- |
| Record and replay | Rejected as the twin | Not coherent, can't move through time. Used as the fidelity oracle instead. |
| Real GitHub org behind a proxy | Rejected | Not a single hermetic binary; rate-limited; no time control. |
| YAML world with timestamps, filtered by clock at read time | Rejected | "As of now" filtering spread across every query and count. Converting it to events at load just rebuilds the event log. |
| Generated purely from spec | Partly adopted | Gives shape, not data or behaviour. Used as the codegen layer only. |
| Gitea/Forgejo behind an adapter | Rejected | No GraphQL, wall-clock time, its own `updatedAt` rules, no Copilot or seeding. Useful as reference reading for merge logic. |
| Seed through the real API plus admin API | Folded in later | Strong fidelity, but needs many write endpoints now. Future writes and a GHES-style admin API cover it. |

## Vocabulary for agent briefs

Use deterministic simulation testing (DST) language in the repo's agent instructions to steer architecture from day one. FoundationDB, TigerBeetle (the VOPR) and Antithesis are the reference points; they simulate the world to test their own system, while we build the world to test our pipeline.

| Term | Meaning here |
| --- | --- |
| Digital twin | The ambitious, high-fidelity behavioural clone; never "mock" or "fake" |
| Deterministic simulation | Single writer, ticks, all nondeterminism injected |
| Simulated clock, time compression | Twin time is controlled by the harness, not the wall clock |
| Seed and replay | Any run reproduces exactly from seed + event log |
| Fault injection (BUGGIFY-style) | Scripted faults via the control plane |
| Invariants, test oracle | Properties that must always hold; how we know it's right |
| Fidelity test | A scenario verified against real GitHub, replayed against the twin |
| Differential testing | Twin vs real GitHub on the same scenario |
| Metamorphic testing | Relations like "REST and GraphQL agree on the same data" |
| Holdout | Scenarios the builder never sees |
| Shrinking | Reducing a failing case to the smallest one |

## Open questions

- [ ] Copilot: which endpoints we use, their data model, and what seats and activity the test org needs.
- [ ] Real shape of GraphQL timeout responses (502, or a 200 with a timeout error?).
- [ ] Exact `updatedAt` tie-break and sort order on equal timestamps.
- [ ] What `since` filters on per endpoint, before we adopt it.
- [ ] Does our sync ever persist `endCursor` between runs? (Believed no.)

## Suggested first steps

1. Create the `digital-twins` Go monorepo with an agent instructions file using the vocabulary above.
2. Set up the GitHub test org (App + machine user) and write the first feature list for the twin to cover.
3. Generate GraphQL and REST skeletons with `gqlgen` and `ogen`; everything returns "not implemented".
4. Build the engine: append function, sequence, clock modes, SQLite projection, `/_twin` control endpoints.
5. Seed the curated base world and implement the PR query path plus the `updatedAt` bump rules.
6. Inspector records the first fidelity tests: bump rules (including the reactions exception), same-second ties, pagination at 100/101.
7. Add go-git repo writing and `git http-backend` clones.
8. Add the fault control plane, starting with rate limits and timeouts.
