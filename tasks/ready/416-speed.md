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

- [ ] A table in the Outcome of main and now: each write of the list, a load of the example world, 3,000 issues and comments over REST, `go test ./...`, `check` and `verify` from cold.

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
- **Starting with GitHub's example world** ([413](413-no-more-events.md)), which is told in Go each time and no longer read from a file: 0.50 s, where reading the seed took 0.33, and main 0.25. In a process that has told it once already it takes 0.27. A fifth is items of the events feed, most of them for events more than 30 days before the end, which no feed shows. Ideas: tell it in one transaction, as a seed was loaded, and make no items until its last 30 days. Buildkite's takes 0.08 s and npm's 0.02.
