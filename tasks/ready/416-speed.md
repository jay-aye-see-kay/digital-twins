# 416: As fast as main, or better

Depends on: 398 to 407

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

A write, a read and the test suites take about main's time, and nothing grows with the world that needn't.

## Context

Until here nobody tuned, and wrote down [what is slow](#slow-for-now) with an idea for each. The ideas are guesses: profile first. Made from 408's part, to go beside it.

## In scope

- Each point of the list: mended, or left with a reason (a mend that costs more concepts than it saves time).
- `prdomain`'s tests, which take 5 to 12 minutes on a busy machine, near their limit: why, against main. Then the other slowest packages.
- How long `check` and `verify` take from cold, against main.

## Out of scope

- What makes the code harder to read for a few per cent.

## Done when

- [x] A table in the Outcome of main and now: each write of the list, a load of the example world, 3,000 issues and comments over REST, `go test ./...`.
- [ ] The same of `check` and `verify` from cold: 414's, as four agents had the machine at a load of 8 to 40.

## Slow for now

What the cards before this one left slower than main, and their ideas.

- **Buildkite's twin** ([397](../done/397-buildkite-on-the-engine.md#outcome), with all numbers): 1,000 builds of 10 jobs take 1.6 times main's time, and 3 to 3.5 times with a runner rule. The rules' part is from before a `Deadline` was told until when to look ([406](../done/406-actions-runs.md)), which took off a third to a half.
- **GitHub's thin path** ([396](../done/396-github-thin-path.md#speed), with where a write's time goes): a push with a run and its job takes 4.4 ms for 3.6.
  - **`run_starts`** costs a push 0.19 ms where nothing listens, as it loads the git store and works out the push first. Idea: ask `git_files` for a workflow file at the tip before that.
  - **A push loads the store three times**, each reading every branch. Idea: keep it for the transaction. Publishing a release loads it as often, and takes 3.5 ms for 2.8 ([401](../done/401-git-and-releases.md#outcome)).
  - **`run_steps`** costs a report 0.09 ms, as `runNow` reads the run's plan, which never changes. Idea: keep it by run (`KeptBy`).
- **Workflow runs in a small world** ([406](../done/406-actions-runs.md#outcome)): a dispatch takes 2.0 ms for 1.2, a job's start or end 1.0 for 0.6, an issue that starts a run 3.8 for 2.4. After 1,800 runs all of them are faster than on main, which grows and this doesn't. **Schedules** are 3 to 4 times slower, 0.5 ms an event: a day of 144 runs takes 0.2 s for 0.07. `run_starts` is a quarter of that, as it reads what every kind of trigger would ask before it knows that the write starts nothing. Idea: `System.Runs` for it, by type.
- **A merge queue with entries** costs every write, a comment too, as on main: 25 ms with 30 queued. The `merge_queue` system works out all queues and every branch's rules again after each. Idea: `System.Runs`, by the types of `prdomain.MovesQueues`, with what `run_starts` calls beside it.
- **A build of 4,000 jobs** is quadratic, on main too, as each write reads the whole build. Idea: keep its parsed steps (`KeptBy`), which only an upload changes.
- **All that affects an answer as rows** ([407](../done/407-all-state-as-rows.md#outcome)). None of it grows with the world.
  - **A request** costs 0.1 to 0.2 ms more: its transaction, and the rows of its count and its budget. `GET /zen` takes 0.13 ms for 0.04, a repository 0.7 for 0.5, a comment 3.6 for 2.9. Idea: write the count with the budget, once a request.
  - **The list of webhooks without bodies** reads the bodies too: 0.3 s for 0.05, of 34,000. All of it with bodies is ten times faster than it was. Idea: select them only if they are asked for.
  - **A page of the events feed** takes 7.5 ms for 2.5. Idea: a column for each API version's body, where one JSON document has both, and one query for a page, where each item is one.
- **Packages' roles** cost every write of an organisation's or a package's, as on main: 9 to 10 ms with 200 packages and 12 people, as `package_roles` works out each user's role on each package again. Idea: only those of the package that is written, and all only after a write of the organisation's.
- **A deployment of a commit with many reports** ([402](../done/402-checks-and-deployments.md#outcome)): with 300 statuses and 100 check runs on it, 1.2 ms for 0.4, as it reads them all. Idea: read none if the request requires no context, and the latest of each context in SQL.

## Outcome

**Most writes are as fast as main or faster**, those whose cost grew with the world on main by far. Slower are what starts workflow runs, and Buildkite's runner rules. `go test ./...` still takes longer.

In ms a write, the least of two runs in turn at a load of 2 to 3; processor time in brackets, which other work moves less. "Before" is this card's start, at a load of 9 to 15.

|  | main | before | now |
| --- | --- | --- | --- |
| Example world, to its first answer | 227 (290) | 352 (380) | 255 (290) |
| A comment, an issue over REST, 3,000 each | 2.3 (2.8), 4.6 (5.0) | 3.7 (4.2), 6.9 (6.0) | 1.8 (2.3), 1.4 (1.6) |
| A push; its run and job by hand; by a rule | 2.4, 3.4, 3.1 | 2.4, 5.4, 5.0 | 2.1, 3.9, 3.8 |
| A pull request that merges by itself | 13.3 (16.5) | 17.0 (19.3) | 12.6 (14.1) |
| A dispatch; a job's start and end; an issue that starts a run | 1.4, 1.5, 2.9 | 2.8, 2.9, 6.2 | 1.4, 1.4, 2.5 |
| A day of 3 schedules, 144 runs | 88 (133) | 344 (407) | 162 (203) |
| A release; a rename; a status | 2.7, 1.5, 0.38 | 3.9, 2.0, 0.66 | 3.1, 1.6, 0.42 |
| A deployment beside 300 statuses and 100 check runs; with its success | 0.38, 0.68 | 1.24, 2.11 | 0.77, 0.82 |
| A grant beside 200 packages | 9.0 | 9.4 | 0.4 |
| `GET /zen`, a repository, 100 events | 0.26, 0.78, 2.7 | 0.35, 1.0, 7.4 | 0.29, 0.76, 4.3 |
| Buildkite: 1,000 builds of 10 jobs; by a rule, in s (load 6 to 13) | 3.8 (5.1), 4.2 (5.9) | 7.4 (7.7), 11.2 (13.5) | 4.8 (5.7), 7.3 (8.5) |
| `go test ./...`, in s | 343 |  | 613 (before `prdomain`'s and `fidelity`'s mends) |

**The general mends**: no goroutine for each query of a write ([`reads.go`](../../internal/projection/reads.go)), which also took the reads' second cache of statements away; two statements that SQLite planned again for each other value ([the rule](../../docs/projection.md#writing-a-check)); what is due is asked once for each state (`Shell.quiet`); an item of the events feed is made once and not twice.

**The special ones** read less: an issue counts no other's comments, `run_starts` looks closer only if a file listens, a package's roles are worked out as its access changes, `merge_queue` runs after `MovesQueues`. New in `KeptBy`: a run's plan, a step's rule (Buildkite), and who has a commit in a history. `TestNarrowSystemsMissNothing` compares the queue's entries too.

**A leak mended**: since 407 the feed's table grew by 30 KB with every comment. It is as long as main's again.

### Tests

- **`prdomain`** took 578 s of the suite, main's 36: main's rules were Go maps, and `replayed` did a story's writes again for each refusal. `copied` goes on from its image. Alone it takes 131 s for 442 (main 9), and half of the rest is three tests of 150 to 800 random runs, whose counts I left.
- **`fidelity`** replayed everything after its first failure, for 395: 84 s for 129 (main 72).
- **`world`** (78 s, main 42) tells the base world again for each story. 413 can start them from one image.

### Left, and why

- **A run's start** (3.8 ms for 3.1): no one thing in its profile is over a tenth any more.
- **A push loads the store three times**: 3 to 6% with a hundred branches, 22% of a release beside 300 tags. `ref_moves` could tell the kept store what moved.
- **A build of 4,000 jobs** is quadratic, as on main: every write still reads all of its rows, though it no longer decodes each step.
- **Webhooks**: a list without bodies takes 0.18 s for 0.05, of 34,000. Buildkite's bodies are made with the write, where main made them as they were listed.
- **`GOGC=400`** would take 10 to 15% of the processor time off every twin, and no time off a request.

### Checked

Card 398 to 406's scripts beside main's binary, answers, numbers and reads: 152 runs of 150 writes, 7,520 taken and 11,906 refused, and some 25 of packages. None differed but in the name of `/__control`.
