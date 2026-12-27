# 347: The projection's tests in shards

Depends on: 339

## Goal

The longest test package no longer decides how long `verify` takes, and a change to one part of the projection runs again what can see it.

## Context

`internal/projection/prproj` takes 279 s of wall time under load, the longest of all; 41% of its CPU is one test that rebuilds after every event, by design ([339](../done/339-reuse-test-results.md), [test time](../backlog/test-time-after-webhooks.md), finding 13 of [the tech health review](../ideas/tech-health-2026-12-27.md)). The agreement suite was cut in shards before ([api agreement](../../docs/api-agreement.md)).

## Done when

- [x] The tests of `prproj` stand in packages that run side by side, none over a third of today's time, with what they share in one place; a test that belongs to no shard fails.
- [x] The same tests run, by a comparison of their names and of the worlds and events they cover, before and after; coverage of `prproj` by its tests is no lower.
- [x] `internal/server` likewise if its profile says so, or the Outcome says why not.
- [x] CPU and wall time of `verify` with nothing kept, before and after, are in the Outcome.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

The tests of `prproj` stand in four packages that run side by side, the longest at 27% of what the one took, for a third less CPU time. What is where, what they share and where a new test goes: [the tests in shards](../../docs/projection.md#the-tests-in-shards).

### The table

8 cores shared with other agents, one run each. `verify` is `SUITE_FRESH=1 mise run verify`, before and after in worktrees at the same main (c4aad119), one after the other, at a load average of 4 to 9.

|  | Before | After |
| --- | --- | --- |
| `verify`: wall | 369 s | 304 s |
| `verify`: CPU, user + system | 1,537 s | 1,413 s |
| `prproj` in that run: wall | 184.5 s | `prproj` 49.5 s, `still` 45.1 s, `stepping` 45.0 s, `worlds` 35.0 s |
| `prproj`'s binaries alone, user CPU | 254 s | 168 s |
| All of `prproj`'s tests, wall, binaries side by side | 194 s | 62 s (measuring coverage too) |

With card 346's tests and its longer story merged in, the four are 53, 51, 51 and 37 s.

### One P

Splitting alone would have saved no CPU time. What did is that a second core buys these tests nothing: modernc's SQLite has one lock for the process. All that isn't the rebuild took 101 CPU seconds and 55 s of wall time as the suite ran it, 73 and 67 s with two tests at a time, and 63 and 69 s with one test on one P. So `prtest.Main` has each package run that way, and the packages are what runs side by side.

### Decisions

- **Packages, with a package of helpers** (`prtest`). A shard picked by a flag can't be kept apart by card 339's results.
- **Nothing of `prproj` is exported for it.** The tests that need `export_test.go` stay in `prproj`, and with them every test of a feature. Only the rebuild, `TestLabAgreesWithProjection`, `TestNoStoredTimeIsLater` and the base world's rebuild moved.
- **The tests that stay keep their words** (`newTwin`, `w.strings`, `w.pr`): a small `twin` in `prproj_test.go` wraps the shared one. The other way was some 400 renamed uses in 30 files.
- **The rebuild is cut by its two clocks**, no further: each is a quarter of what the package took, and half of `internal/server`.

### The same tests, on the same events

Before and after, one binary's `-v` and count coverage against the four's together:

- **Names**: the 207 tests and subtests there were, each still run, and one more line: `TestIncrementalAndRebuildAgree` is in two packages with a subtest each.
- **Coverage of `prproj`**: 62.04% before and after, with no block lost.
- **Worlds and events**: how many times each of the 7,467 blocks of `prproj`, `internal/projection` and `internal/eventlog` ran. Apart from `TestTwoLayers…` (below), every block of `eventlog` and all but one of `prproj` ran exactly as often. The others differ by the empty database that each process makes once.
- `TestEveryTestIsInAShard` was tried on a copy of the packages, with a test in a file of helpers, one in a directory Go skips, a package without `prtest.Main`, a step twice and a step gone. It fails on each.

### Found

**`TestTwoLayersAgree` compared nothing since card 256.** Its twin was built by hand, without what calls a replay's `after`, so none of its 81 pairs of rules was compared after an event. It is now built as every other twin is; the comparison runs, and passes.

### Why not `internal/server`

It is now the longest, at 96 s, and its profile gives no reason to cut it. It has no long pole (408 tests, the longest 14.6 s and 10.2 s, then under 5), and it does use its second core: 92 s of wall time at 176 CPU seconds, against 139 s at 148 on one P. It doesn't decide how long `verify` takes either: that is 304 s, by all the packages over four at a time. Cutting it would mean a home for the helpers of 157 test files.

### For later cards

- A new event type is told in `prtest/story.go`, where `story_test.go` was. A test of a feature goes in `prproj`, as before; its events and its times come from `prtest` (`Start`, `Story`, `CheckDomainAgreement`).
- `prproj` itself grows with every card. When it is well past the rebuilds, move what needs no `export_test.go` to `shards`.
- A change to the module runs all four, as each applies all of it. What runs less is a change to a test, or to the lab or the base world ([projection](../../docs/projection.md#the-tests-in-shards)).
- Other packages whose tests are ticks from end to end may gain by one P: noted in [test time](../backlog/test-time-after-webhooks.md#what-is-left-after-card-339).

Nothing changes in what the agreement suite selects, samples or skips.

### Least sure of

- One P was measured on this machine only, on Linux and arm64, and always beside other work.
- `TestEveryTestIsInAShard` reads the source as text: a rebuild called in another form than `prtest.IncrementalAndRebuildAgree(t, …)` fails it, though it runs.

`mise run verify` passes; `mise run fidelity` reads `total  96.3%  (5258 steps, 562699 values, 20959 diverged, 0 unexplained)`, and no recording changed.
