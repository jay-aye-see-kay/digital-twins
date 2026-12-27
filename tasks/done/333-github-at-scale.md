# 333: The GitHub twin at a real repository's size

Depends on: none

## Goal

A push, a check report, a commit's status and a start cost about the same in a world of 50,000 events and 1,000 commits as in the base world.

## Context

Findings 1, 2, 13 and 15 of [the tech health review](../ideas/tech-health-2026-12-27.md), measured there: a push goes from 3 ms to 50 ms, a commit's status from 2 to 60, a seed of 51,000 events takes a minute to start where Buildkite's twin takes 6 seconds. Analytics over a year of runs is a main use.

## In scope

- A benchmark first: a world of thousands of runs, jobs, commits and open pull requests, made cheaply by the story builder (whose lookup of a ref replays the log: finding 15), with the times of a push, a report, the reads that matter and a start. It stays, small enough for the suite, large when asked.
- Each push and read reloading a repository's git store from SQLite: keep a store and apply to it, dropped where a rollback, a rebuild or an image would leave it wrong.
- The gate recomputed for every open pull request on every check event: only those the commit touches. Reviews likewise where the profile says so.
- The start from a seed, by the profile: whatever of it is work done again.

## Out of scope

- Any answer changing. Skipping systems by event type in a way that a new type passes silently: if one is skipped, a test compares with not skipping.

## Done when

- [x] The benchmark's table before and after, for 5,000 and 50,000 events, is in the Outcome; what still grows is named with its cause.
- [x] What is kept in memory equals what a fresh load gives, after each event of random worlds, refused writes, rebuilds, reused test databases and loads.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording moved, no assertion changed. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

A world of 50,000 events starts in 33 s of CPU where it took 596, a read of a commit or a file takes about a millisecond where it took 14 to 25 seconds, and a push 18 to 45 ms where it took 40 seconds. Reports, a commit's status and a file cost about the same whatever the size. **A push doesn't quite**: 10 ms in the small world and 18 in the large to a pull request's branch, and 6 and 45 to main, which 95 open pull requests wait on.

**The benchmark** is [`internal/scale`](../../docs/tools-and-shipping.md#how-the-checks-run): the base world and one repository of 60 files, with a commit, five workflow runs of three jobs for every fifty events, and a protected main. The suite runs it at 700 events. 50,000 events are 1,000 commits, 5,000 runs and 95 open pull requests: hundreds of those, let alone thousands, weren't measured.

CPU time in ms, start in s, on 2 cores of a machine that others used (load 20 to 45). The median of three processes, each the median of five batches of five calls; at 50,000 the old code ran once, for 106 minutes.

|  | 700, before | after | 5,000, before | after | 50,000, before | after |
| --- | --- | --- | --- | --- | --- | --- |
| start (s) | 0.7 | 0.5 | 8.1 | 1.7 | 596 | 32.8 |
| told by the builder (s) | 0.2 | 0.2 | 0.5 | 0.5 | 35.6 | 6.4 |
| a commit's status | 4.5 | 0.5 | 96 | 0.6 | 13,549 | 1.2 |
| a commit's check runs | 8.2 | 3.8 | 104 | 3.7 | 13,358 | 6.3 |
| a commit | 4.9 | 0.4 | 97 | 0.7 | 13,960 | 1.1 |
| a file | 6.4 | 0.2 | 184 | 0.2 | 24,575 | 0.9 |
| 100 commits | 9.4 | 2.3 | 210 | 25 | 24,447 | 37 |
| a pull request | 1.1 | 1.0 | 1.3 | 1.0 | 1.6 | 1.5 |
| 100 pull requests | 1.3 | 1.2 | 9.7 | 10 | 121 | 122 |
| 100 workflow runs | 30 | 28 | 63 | 60 | 73 | 79 |
| report a status | 5.0 | 0.9 | 102 | 0.9 | 15,435 | 2.1 |
| report a check run | 1.5 | 1.4 | 2.4 | 1.1 | 13.1 | 1.8 |
| comment | 2.1 | 1.8 | 2.2 | 1.8 | 4.4 | 2.3 |
| push to a pull request's branch | 46 | 10 | 381 | 11 | 40,629 | 18 |
| push to main | 86 | 5.6 | 499 | 11 | 38,019 | 45 |

The lists grow with what they list, up to a page.

**The steps**, each a commit:

| Step | What it gave |
| --- | --- |
| The story builder reads its log's own domain (finding 15) | the review's 250 runs in 12 s, then 30; now 5,000 runs in 6 s, with the last step. "Before" above has it already |
| A store walks back by generation, and its clones share | nothing alone at 5,000; at 50,000 the telling from 36 s to 21. The next steps stand on it |
| A repository's store is kept between loads | at 5,000: start 8.1 to 6.3 s, a push 381 to 292 ms |
| A read makes the test merges it is asked for | at 5,000: a commit's status 88 to 0.6 ms, a push 292 to 26 |
| Systems look only where an event can have changed something | at 5,000: start 6.7 to 1.7 s, a push 26 to 11 ms; at 50,000: start 386 to 89 s |
| A line of single parents is gone back over in a few steps | at 50,000: start 89 to 33 s, a push to main 190 to 45 ms |

The review took the store's reload for the whole cost of a read. Most of it was another: every read of git data made every test merge the repository ever had, 45,000 of them here.

**What still grows**, in [the backlog](../backlog/twin-read-hotspots.md#at-a-real-repositorys-size): a test merge for each open pull request at a push to its base, 0.3 to 0.4 ms each; the push webhooks' states, which read every commit; merge bases across merge commits, as this world's history has none; and memory, 370 MB resident at 50,000 events (the old code's wasn't measured alike; at 5,000 it is 156 MB against 164).

**Decisions**, in [the projection's doc](../../docs/projection.md#what-is-kept-in-memory):

- What is kept is only what never changes, commits and objects by their content. Branches and refs are read at each load, so no writer can forget to tell the memory. It belongs to a database, and goes with a rollback, a rebuild and an image.
- A traced request is given nothing kept, so its trace is whole.
- [What a system skips is listed](../../docs/projection.md#systems-that-look-narrowly), never what it does. Triggers note the refs that were written.
- The start still ticks every event. An image for the command (finding 2) wasn't needed for this.
- `prdomain` is untouched. Finding 12's checks at every release cost 2 to 3% of a start here, where few runs are unfinished.

**How it is held.** `TestKeptStoresAreAsLoaded`, `TestNarrowSystemsMissNothing` (beside the stories, the lab, the queues' tests and random worlds with refused writes, deleted repositories and a push lag), `TestWhatIsKeptIsWhatIsThere` (a failed tick, a rebuild, an image, a reused database) and `TestWalksMatchWholeHistories`. About twenty faults put in by hand and taken out again: each fails a test, but two that changed no answer. One was a clause that wasn't needed, now gone. Three others first passed, and the tests were made sharper. The first form of the latest push missed a renamed branch, which `TestLatestPush` caught.

**Assertions changed**: none. The queue tests compare with the second projection too. `check` runs the story and half the random worlds of `TestNarrowSystemsMissNothing`, `verify` all.

**The agreement suite**: nothing it selects or samples changed. What `check` skips may: a read of git data has only the test merges it asked for in its trace, not all, so more traces can hold. It runs reads without what is kept, so the mutation gate says nothing of `store.go`'s memory.

**For later cards**

- A new table or column that a narrowed system writes goes in `narrowed()` in `scope_test.go`.
- A system may use `projection.KeptBy` for what no tick changes; anything else has to be read.
- `loadStore` hands out a clone: change it freely, and write what is to last to the tables.
- `Store.FindMore`'s function panics on a fault of the twin's own, as `Store.Object` has no error to give.

**Least sure**: a repository with a thousand open pull requests, or one that merges with merge commits; and the list in `besidePulls`, which is right for every event the stories and random worlds have, and is read by nobody when a system learns to read something new.

`mise run verify` exit 0. The replay reads `total  96.3%  (5258 steps, 562699 values, 20959 diverged, 0 unexplained)`, as before; no recording moved. No network beyond `gen:specs`.
