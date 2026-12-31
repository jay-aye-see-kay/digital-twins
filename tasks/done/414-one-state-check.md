# 414: One state, checked

Depends on: 413, 417

Branch: `one-state`.

## Goal

We know that the twins answer as they did.

## Context

The suites are the proof; this is the random look at what they miss.

## In scope

- The same random requests to main's last build and to this one, for each twin, from the example world, with clock moves, comparing answers. Each difference is a bug, or listed for Jack.
- An adversarial read, as the reviews in `tasks/ideas/` were: refused writes that leave a trace, snapshots that miss something, two writers, slow queries.
- Sizes and times against main: lines by package, `check`, starting on the example world, a write.
- The release note, and the cards in `ready/` and `backlog/` that are no longer true.

- In the release note: every twin now needs a temporary directory that it can write to, or `--db-dir`; what 409 did to flags and paths.

- **One home for how a write works**: follow-ups, deadlines and a refused one are told in three sections of the doc of writes, in that of the state, `server.md`, `one-state.md`, `AGENTS.md` and two package comments. `pull-request-events.md` (or its new name) still draws the log. Some 4,000 words less.
- **Stale cards** found already: `ready/249`, `backlog/` `test-time-after-webhooks`, `merge-queue-cards` (`Waker`, `Follow`, `Wake`), `deliveries-past-999`, `event-type-table`, the 'saved log' lines of `buildkite-cards`, `npm-cards` and `slack-cards`, and the four `ideas/*-review-2026-12-27.md`.

## Out of scope

- The simplifications this uncovers: noted for [415](415-one-state-review.md).
- Merging to main: 415.

## Done when

- [x] No unexplained difference.
- [x] By the main session: `mise run verify` and `mise run fidelity` pass.

## Outcome of the first half: the comparison and the attack

**The three twins answer as main's do.** Every difference found is below.

### Compared by the services' own APIs

The same random requests went to main's binary and to this one, from the example worlds, by people, Apps, installations and bad tokens, with clock moves of up to a year, runner rules, faults and consistency. Each answer was compared to the byte, headers and request IDs included, and every webhook as it arrived.

| Twin | Requests | Operations |
| --- | --- | --- |
| GitHub | 490,000 | All 515 of REST in both versions, 512 of them with success; all 112 mutations and 2,332 of GraphQL's 2,342 served fields; `git` clones and pushes; both registries |
| Buildkite | 180,000 | All 69, each with success, and 241 that aren't served |
| npm | 880,000 | All 72 routes, on both origins |

Most were before [413](413-no-more-events.md) came in; 14,000 of GitHub's are of the two together, started by `--example-world` and set up by `/__control`.

**Made alike before comparing**: `/_twin/` and `/__control/` in the twin's own words; `append <type>: `, which began main's refusals; what main names in the order of a Go map (the reports in a deployment's 409, the pull request that a branch is the base of). Left as it is: redelivering an old webhook of an archived repository is a 501 that names W96, where main's names W10.

### Mended, each with a test

- **What is asked after every write read every issue and pull request**: 3.7 ms with 10,000 pull requests. A test now reads the plans.
- **A run that is deleted, and had deployed**: the next deployment had the twin refuse its own `inactive` status. Its webhook is withheld now (DP20). Main breaks for good.
- **A snapshot of npm's twin** forgot how many requests its downloads API had had, so its `Request-Id`s began again.
- **A full disk** could leave half of a request: a follow-up that couldn't be undone by itself was left out, and the rest went on without a transaction.

**Main's mistakes that are gone**: the second above; schedules that go on where Actions is off; a repository of a template with no commits, and an invitation to the address `""`, both a 500.

### Attacked, with nothing more found

- **Up to ten clients at once** on race builds of all three, a third of the requests given up half way, restores between: no race, no 500, sound databases.
- **What [416](416-speed.md) keeps**: a build that works out every kept value again and compares, and asks for deadlines where `Shell.quiet` says there are none, over 100,000 requests, 500 refused batches and a full disk. Nothing was stale. Without the drop on a rollback, that build fails at once.
- **Every table before and after 6,000 refused writes**: only what a request uses up had changed. An upload that is cut off leaves nothing.
- **One twin went on and another was put back** 1,800 times, in memory and on disk: the same answers and rows.
- **300 requests failed by a full disk**: each left nothing, and the twin went on. `webhooks/deliver` is a transaction for each delivery, so it can send one twice then.
- `refused_follow_ups` was 0 in every run but for the case above.
- Of 27 kinds of request, none was clearly slower than main's in a world of 900 issues and pull requests.

### For Jack

His answer, 2026-12-31: each stays as it is now.

1. **DP20**: a `deployment_status` for a job whose run is gone. Withheld now. Or sent, with `workflow`, `workflow_run` and `check_run` null.
2. **A repository of an empty template**: 201, with `pushed_at` as it was made, as any new one has. Or refused by name, as no page speaks of it.
3. **`rerequestReviews` of the pull request's author** is `NOT_IMPLEMENTED` now, as `requestReviews` is, until [captured](../backlog/capture-graphql-pull-lifecycle.md).

### For who goes on

- **The scripts are in `/tmp/414`**, not here: `ghrun.py <first seed> <last> <steps> <port> <seconds>`, with `NOW=<suffix of the binary>`, and `EX=1 STEP=5` for a build since 413. `bkrun.py` and `npmrun.py` still tell this side by writes.
- **`TestALargePublishIsStreamed` and `TestLogMemoryIsBounded`** measure the heap, and can fail on a machine with a load of 30. Alone they pass.

## Outcome of the second half: docs, the note, sizes, cards

**One home for each question.** How a twin takes a write, for all three, is [`docs/state.md`](../../docs/state.md): the transaction, follow-ups, deadlines, a refused one, the clock. [`writes.md`](../../docs/writes.md) is only how to add a type or an endpoint, [`server.md`](../../docs/server.md) the lock, the engine's packages and `/__control`, and [`one-state.md`](../../docs/one-state.md) the record of the decision. `pull-request-writes.md` is gone: its table of writes said again what the domains' docs say, and how a merge or a first commit is made is in [the git domain](../../docs/domain-git.md#commits-the-twin-makes). Package comments link there and don't tell it again.

| Words                            | main    | before this | now     |
| -------------------------------- | ------- | ----------- | ------- |
| `docs/*.md` and `AGENTS.md`      | 399,850 | 377,689     | 370,314 |
| Those of a write (six, now five) |         | 24,958      | 17,353  |

**What was untrue, found by reading the code beside it**

- A harness can't tell a workflow run any more, nor the run that couldn't be started. Three docs said that it could. A story can.
- `prdb` writes the default branch in `repos` too, as it is renamed.
- Old names: `Twin.Writer().Append`, `command.Seeded`, `eventlog`'s errors, `s.append`, and `events_….go` for what is `writes_….go` since 417.

**The note** is [`v0.0.11.md`](../../docs/releases/v0.0.11.md). Its commands, flags, variables and paths were tried on built binaries, v0.0.10's beside this one's. Not tried: `--tmpfs` in Docker, and a 500 over GraphQL, which [418](418-a-fault-leaves-nothing.md)'s tests have. What a consumer will miss without it: **an old variable, such as `GITHUB_TWIN_SEED_FILE`, stops nothing**, and the twin starts empty.

**Cards**: six of the backlog and five reviews of 2026-12-27 deleted, as they were done or about code that is gone; the lists for Actions, Buildkite, the merge queue and npm cut to what is left, as two of them said that none was done; [249](../done/249-design-buildkite-twin.md) moved to `done/`. The milestones and their order are as they are after the merge.

**Go changed in comments alone**: every token of the files is the same.

### Sizes

Lines of Go without generated ones, at `b19d6a12`, before [420](420-one-way-to-say-a-write.md):

| Area | main | now | tests, main | tests, now |
| --- | --- | --- | --- | --- |
| GitHub's APIs, git and registries | 95,720 | 96,532 | 111,578 | 109,773 |
| GitHub's domains and their rows | 77,675 | 71,683 | 37,935 | 35,882 |
| Fidelity, agreement, contracts | 23,145 | 22,980 | 12,736 | 12,687 |
| Buildkite's twin | 18,151 | 16,940 | 14,329 | 14,635 |
| The engine: state, writes, clock, blobs, `/__control` | 10,893 | 9,334 | 10,084 | 7,880 |
| GitHub's workflows and runner | 8,055 | 8,134 | 2,526 | 2,563 |
| npm's twin | 8,311 | 8,117 | 10,189 | 10,289 |
| The rest | 7,711 | 6,878 | 8,846 | 8,582 |
| Stories and the example world | 6,548 | 6,403 | 3,538 | 3,171 |
| All | 256,209 | 247,001 | 211,761 | 205,462 |

### For later cards

- **420** changes the write type table: step 4 of ["Adding a write type"](../../docs/writes.md#adding-a-write-type) is then its version, and `state.md`'s two excerpts of code may need its style.
- **422**, if Jack says yes, takes `state.md`'s "Read traces" with it.
- `docs/actions.md` has 29,000 words and `buildkite.md` 25,000. Nobody has asked whether they could be half.

### The last comparison, by the main session

Once more after [420](../done/420-one-way-to-say-a-write.md) and 421: 680,000 random requests to GitHub's twin, 139,000 to Buildkite's and 440,000 to npm's, on new seeds, set up by the APIs and `/__control`. Found, and mended with a test each:

- **A fault where there was none**, since 418 has a GraphQL error in our own words fail the request: `userContentEdits` and `onBehalfOf` of a review or a comment that the same mutation deleted, `rerequestReviews` of the author, and the deployment and environment mutations by an App's token, which on main refused every App.
- **No such delivery** is a 404 in an archived repository too. It was a 501 here, since the check there comes first.
- **Two tests that could fail by chance**: `TestReorderedOnAWallClock`, whose sender could wake between two writes that were one batch on main, and npm's server tests, which shared connections that other tests close.

`gen`, `verify`, `fidelity` (0 unexplained) and all 3,209 tests passed, and the mutation gate with main's kills.
