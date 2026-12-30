# 414: One state, checked

Depends on: 413, 417

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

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

- [ ] No unexplained difference.
- [ ] `mise run verify` and `mise run fidelity` pass.

## Outcome of the first half: the comparison and the attack

**The three twins answer as main's do.** Every difference found is below. Sizes, times, the release note and stale cards are still to do.

### Compared by the services' own APIs

The same random requests went to main's binary and to this one, from the example worlds, by people, Apps, installations and bad tokens, with clock moves of up to a year, runner rules, faults and consistency. Each answer was compared to the byte, headers and request IDs included, and every webhook as it arrived.

| Twin | Requests | Operations |
| --- | --- | --- |
| GitHub | 490,000 | All 515 of REST in both versions, 512 of them with success; all 112 mutations and 2,332 of GraphQL's 2,342 served fields; `git` clones and pushes; both registries |
| Buildkite | 180,000 | All 69, each with success, and 241 that aren't served |
| npm | 880,000 | All 72 routes, on both origins |

Most were before [413](../done/413-no-more-events.md) came in; 14,000 of GitHub's are of the two together, started by `--example-world` and set up by `/__control`.

**Made alike before comparing**: `/_twin/` and `/__control/` in the twin's own words; `append <type>: `, which began main's refusals; what main names in the order of a Go map (the reports in a deployment's 409, the pull request that a branch is the base of). Left as it is: redelivering an old webhook of an archived repository is a 501 that names W96, where main's names W10.

### Mended, each with a test

- **What is asked after every write read every issue and pull request**: 3.7 ms with 10,000 pull requests. A test now reads the plans.
- **A run that is deleted, and had deployed**: the next deployment had the twin refuse its own `inactive` status. Its webhook is withheld now (DP20). Main breaks for good.
- **A snapshot of npm's twin** forgot how many requests its downloads API had had, so its `Request-Id`s began again.
- **A full disk** could leave half of a request: a follow-up that couldn't be undone by itself was left out, and the rest went on without a transaction.

**Main's mistakes that are gone**: the second above; schedules that go on where Actions is off; a repository of a template with no commits, and an invitation to the address `""`, both a 500.

### Attacked, with nothing more found

- **Up to ten clients at once** on race builds of all three, a third of the requests given up half way, restores between: no race, no 500, sound databases.
- **What [416](../done/416-speed.md) keeps**: a build that works out every kept value again and compares, and asks for deadlines where `Shell.quiet` says there are none, over 100,000 requests, 500 refused batches and a full disk. Nothing was stale. Without the drop on a rollback, that build fails at once.
- **Every table before and after 6,000 refused writes**: only what a request uses up had changed. An upload that is cut off leaves nothing.
- **One twin went on and another was put back** 1,800 times, in memory and on disk: the same answers and rows.
- **300 requests failed by a full disk**: each left nothing, and the twin went on. `webhooks/deliver` is a transaction for each delivery, so it can send one twice then.
- `refused_follow_ups` was 0 in every run but for the case above.
- Of 27 kinds of request, none was clearly slower than main's in a world of 900 issues and pull requests.

### For Jack

1. **DP20**: a `deployment_status` for a job whose run is gone. Withheld now. Or sent, with `workflow`, `workflow_run` and `check_run` null.
2. **A repository of an empty template**: 201, with `pushed_at` as it was made, as any new one has. Or refused by name, as no page speaks of it.
3. **`rerequestReviews` of the pull request's author** says "the domain refused a mutation its resolver doesn't map", on main too. Left, or given GitHub's words once captured.

### For who goes on

- **The scripts are in `/tmp/414`**, not here: `ghrun.py <first seed> <last> <steps> <port> <seconds>`, with `NOW=<suffix of the binary>`, and `EX=1 STEP=5` for a build since 413. `bkrun.py` and `npmrun.py` still tell this side by events.
- **`TestALargePublishIsStreamed` and `TestLogMemoryIsBounded`** measure the heap, and can fail on a machine with a load of 30. Alone they pass.
