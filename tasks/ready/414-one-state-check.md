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

## Out of scope

- The simplifications this uncovers: noted for [415](415-one-state-review.md).
- Merging to main: 415.

## Done when

- [ ] No unexplained difference.
- [ ] `mise run verify` and `mise run fidelity` pass.

## Outcome of the first half: the comparison and the attack

**The three twins answer as main's do.** Every difference is explained below. The other half of this card, sizes, times, the release note and stale cards, is still to do.

### Compared by the services' own APIs

The same random requests went to main's binary and to this one, from main's example worlds, each answer compared to the byte, headers and request IDs included, and every webhook as it arrived.

| Twin | Requests | Operations |
| --- | --- | --- |
| GitHub | @GH@ | All 515 of REST, in both versions, @OK@ of them with success; all 112 mutations and 2,332 of the 2,342 fields of GraphQL; `git` clones, pushes and `ls-remote`; both registries |
| Buildkite | @BK@ | All 69, each with success, and 241 that aren't served |
| npm | @NPM@ | All 72 routes, on both origins |

With people, Apps, installations, job and bad tokens; clock moves up to a year; runner rules, faults, consistency; 4,482 odd methods and paths.

**Made alike before comparing**: `/_twin/` and `/__control/` in the twin's own words; `append <type>: `, which began main's own refusals; the order in which main names one of several, a Go map's (the reports in a deployment's 409, the pull request that a branch is the base of). **The worlds**: neither build loads the other's file, as main's has the lines that this twin makes by itself, so each loads its own.

### Mended, each with a test

- **What is asked after every write read every issue and pull request**: 3.7 ms a write with 10,000 pull requests. A test now reads the plans.
- **A snapshot of npm's twin** forgot how many requests its downloads API had had, so its `Request-Id`s began again.
- **A disk that is full** could leave half of a request, as a follow-up that couldn't be undone by itself was left out and the rest went on without a transaction.
- **A run that is deleted, and had deployed**: the next deployment made the twin refuse its own `inactive` status. The webhook is withheld now (DP20). On main this breaks the twin for good.

**Main's mistakes, not there any more**: that one; schedules that go on where Actions is off; a repository made of a template with no commits, and an invitation to the address `""`, both a 500.

### Attacked, with nothing found

- Eight clients at once on race builds of all three, some gone half way, with restores between: no race, no 500, sound databases. `go test -race` of the engine, the projection and the twins' own packages passes.
- Every table compared before and after some @REF@ refused writes: only what a request uses up had changed. A publish or an upload that is cut off leaves nothing.
- One twin went straight on and the other was put back 1,400 times, in memory and on disk: the same answers and rows.
- A disk made full at random under 200 requests: each failed whole, and the twin went on.
- `refused_follow_ups` was 0 at the end of every run, but for the case above.
- Of 27 kinds of request, none grows more with the world than on main.

### For Jack

1. **DP20**: a `deployment_status` for a job whose run is gone. Withheld now. Or sent, with `workflow`, `workflow_run` and `check_run` null.
2. **A repository of an empty template**: 201 with `pushed_at` as it was made, as any new one has. Or refused by name, as no page speaks of it.
3. **`rerequestReviews` of the pull request's author** says "the domain refused a mutation its resolver doesn't map", on main too. Left. GitHub's words aren't captured.

### For who goes on

- **The scripts are in `/tmp/414`**, not here: `ghrun.py`, `bkrun.py` and `npmrun.py <first seed> <last> <steps> <port> <seconds>`, with `build.sh` for the binaries. They set up Apps, agents and tokens by `events` on both sides, and load `--seed-file`, so [413](413-no-more-events.md) needs them to use `/__control` and `--example-world` on this side.
- **[416](416-speed.md)** as it was at c951e47d was compared and raced too, and differs in nothing. It has the slow queries still: this branch's mend goes on top.
