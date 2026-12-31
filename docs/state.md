# State

> How a twin takes a write: what checks it, what it changes, what it and time bring on, and what a read then sees. The one home of that; [writes](writes.md) is how to add one.

A twin's world is **one SQLite database, and a write is one transaction on it** ([why](one-state.md)). `internal/engine` does the writes, `internal/statedb` is the state that takes them, and neither knows a service.

```mermaid
flowchart LR
    w[a write] --> check
    subgraph tx [one transaction]
        check["Its check: refuse, or not"] --> apply["Its change: rows"] --> systems["Systems: derive rows"] --> follow{"FollowUps: what is called for now?"}
        follow -->|"a write by the twin itself"| check
    end
    follow -->|nothing| done[committed]
    clock[the clock moves] --> deadlines["Deadlines: what does time bring on next?"] --> check
```

A **module** (`statedb.Module`) is one domain: its tables, its types of write, each with its check and its change (`statedb.Checked`), and the other functions in that picture. GitHub's are [`orgdb`, `prdb`, `pkgdb`](#where-things-are) and the small ones of the harness, listed in [`internal/github/domains`](../internal/github/domains/domains.go). `internal/engine/control/toy_test.go` is a twin with one of everything, and npm's modules (`internal/npm`) are the shortest real ones.

## A write

- **It has a number, a time, an actor and a content** (`write.Write`). The content is a typed struct, and says a cause ("comment posted"), never an effect.
- **One way in**: `engine.Held.Do` for a handler, and `engine.Shell.Do` for who doesn't hold the twin: `/__control`, a story, a test. So a story's write is held to what an API's is.
- **All or nothing.** What is refused, fails or panics is rolled back, uses no number and leaves the clock as it was. Several writes of one request are one transaction, and so is [the whole request](server.md#concurrency).
- **The number** starts at 1 and rises by one, for what the twin makes by itself too. [IDs](writes.md#identifiers) are made of it.
- **The time** is a whole second in UTC, and never decreases as the number rises. Two may share one.
- **The actor** is required: a user's login, an App's bot (`slug[bot]`), or `twin` (`write.HarnessActor`) for what no person causes, such as a plan or a fault rule. No user can take that login.
- **What requests use up is no write**: budgets, a fault rule's counts, random draws, half an upload. Those are rows that `Held.UseUp` changes, with no number and no actor, and no module reads them.

## What a write brings on

Some of what a service does has no caller: auto-merge merges because an approval came, and a workflow's next job is queued because the one before it is over. That is a **follow-up**, a write like any other, by whoever the module says, held to its own check. Webhooks, git and the rest needn't know of it.

**It is asked of the rows after every write, and isn't told which write that was.** The engine makes the first that is offered, then asks all again from the start, until none offers any. It is in the transaction of its cause and has its cause's time, on every clock. `Do` returns what was asked for, not what that brought on.

## Deadlines

What time alone brings on (a job that nobody reports on, a merge group's timeout, a schedule) is a **deadline**: a follow-up with a time. No answer is kept, so there is nothing to cancel: a write before it moves it by changing what the rows say.

- **It is made as the clock gets there**: by a move of the clock, a write, or a request. There is no timer, but that the [background sender](server.md#concurrency) wakes for the next one while the clock runs.
- **It happens at its own second**, not at the clock's now, and doesn't step the clock. One whose time is past as a write first calls for it happens at once. One jump over several makes each at its own, with what it brings on.
- **A write at the deadline's own second** comes after it. One that has a time of its own (a story's) is in time, and comes before.
- **Of two at one second**, the order of the modules' lists holds.
- **When the next one is** is `next_due` of [`GET /__control/status`](server.md#status), so a harness can move the clock to it.

What GitHub only shows late, such as `mergeable`, is no deadline but [a rule of reads](#reads-see-only-what-is-visible): nothing follows from it.

## One that is refused

A follow-up or a deadline that its own check refuses is a fault of the twin's, never of whoever wrote last. So is one of their questions that fails.

- **In a test** it fails the request that it happens in, and all of that is rolled back.
- **A command** goes on without it (`engine.Config.LeaveOut`), says so once in its own output, and counts it as `refused_follow_ups` in the status, which is 0 in a sound twin. It is offered again after the next write, if the rows still call for it, as its check may take it by then.

## The clock and randomness

- **`internal/clock` is the one clock**, and the only code that reads the machine's time. It has whole seconds in UTC, to the year 9999, and only moves forward.
- **A simulated clock steps by each request that writes**, once for several writes of one (1 s by default; 0 for ties), and goes where it is told. A harness's instruction (`write.Unstepped`, such as a fault rule) steps nothing.
- **Any clock can be let run**: it then goes on from where it is at the speed of real time, and steps for no write.
- **A write may have a time of its own**, which moves the clock there first. One before the clock's now is refused. So nothing is dated back, nor ahead.
- **`internal/rng` is the one random source**, seeded. A `Fork` by a name is a stream of its own, so randomness added in one place shifts none elsewhere. What requests draw in turn comes from a stream whose position is a row (`Held.Draw`). What a write has is drawn for its number: a token's string, say.

## Where things are

| What | Where |
| --- | --- |
| **Content**: the payload's struct and its type | `prdomain/writes_<thing>.go` |
| **Pure rules**: what can be said of values alone, given facts | Beside it, exported: `CommitsPushed.Lands`, `Merging.LayersRefuse`, `RunNow.Next` |
| **The feature**: its tables, and for each type its check, its change and its `updatedAt` rule | `prdb/apply_<thing>.go`, with a line in `features()` |
| **Checks** | Beside the change if short. If long, or if several types ask it, in `check_<subject>.go` |
| **What a write brings on** | A `followX` or `xDue` function beside its rule, with a line in `module.go` |
| **Reads** for the APIs | `prdb/read_<thing>.go`, methods of `Reader`, or [functions of a `DB`](#reads-as-a-rule-asks), as all of Buildkite's and npm's are |

The packages are in `internal/github`, and `orgdomain` goes with `orgdb`, `pkgdomain` with `pkgdb` as `prdomain` does with `prdb`: **a `domain` is what can be said without the rows, and a `db` its rows.** A small domain, as each of Buildkite's and npm's, is one package of both.

## An example: cancelling a workflow run

**The feature** says, for each type of write, what checks it and what it changes ([`apply_actions.go`](../internal/github/prdb/apply_actions.go)):

```go
writes: []change{
	{statedb.Checked(checkWorkflowRunCancelRequested, applyWorkflowRunCancelRequested), none(orgdb.Believed, "domain-checks.md …")},
	{statedb.Checked(checkWorkflowRunRerequested, applyWorkflowRunRerequested), none(orgdb.Believed, "domain-checks.md …")},
```

The type is that of the functions' payload. Beside them is [what moves `updated_at`](#updatedat-bump-rules), which only GitHub's have: npm's and Buildkite's modules list the `statedb.Checked`, or `statedb.Found`, alone.

**The check** asks who writes, then what there is, then the rule, in the order in which GitHub refuses ([`check_runs.go`](../internal/github/prdb/check_runs.go), shortened):

```go
func checkWorkflowRunCancelRequested(db statedb.DB, w write.Write, p prdomain.WorkflowRunCancelRequested) error {
	run, _, err := writersRun(db, w, p.Repo, p.Run) // who may, and the facts, from rows (runNow)
	if err == nil && run.Over() {                    // the rule, which is pure
		err = fmt.Errorf("%w: %w: %d", write.ErrInvalid, prdomain.ErrWorkflowRunOver, p.Run)
	}
	return err
}
```

**The change** marks the attempt as asked to stop, and no more. It has no error to give. **A system** (`run_steps`) sees that the run changed and keeps its status, whether it has something to do now, and when time next brings something on. **The follow-up** (`followRuns`) then offers what that is, one write at a time: a queued job cancelled, then the next. **The deadline** (`runsDue`) offers the end of the job that never answers, at the time it runs out.

All of them, and the check of what a runner reports, ask one function, `runNow`, and one pure rule on it, `RunNow.Next` or `RunNow.Due`. That is the point of the pattern: **one function for each question**, whoever asks.

## Writing a check

- **The service's order and words.** Which error comes first is what a consumer sees.
- **Ask rows that are already derived** before you write a query: `repo_permissions` (through [`InRepo`](#who-may-do-what)), a branch's rules (`layersIn`), what reports say of a commit (`layerChecks`), `pulls.conflicting`. If a read answers the question, make it a function of a `statedb.DB` that both call.
- **`db.Get`, `db.Has` and `statedb.All`** have no error to look at: a query that fails is a mistake of ours, and the engine makes the panic a fault of that request.
- **Git** comes from `loadStore(db, repo)`, which gives a copy of the repository's store that is yours to change. It is cheap: commits and objects are kept between writes.
- **A rule about a later module's rows** is that module's, in its `Module.Objects`, which is asked once the write's own check took it. `prdb` so refuses settings, a visibility or a plan that a repository's rules can't live under ([`check_repo.go`](../internal/github/prdb/check_repo.go)).
- **Who may act at all** is asked of every write of a module's before its type's own check: `Module.Check`.
- **No query that reads everything.** A check runs on every write of its type, and a follow-up on every write there is.
- **No `LEFT JOIN` on a parameter** where it is asked often (`LEFT JOIN p ON p.actor_id = ?`): SQLite plans such a statement again for each other value, which takes four times as long as running it. A subselect says the same.

## Writing a change

- **It trusts the check.** It refuses nothing, and so it has no error, nor has a system: if it finds the world otherwise it panics, which is a fault (`statedb.ErrFault`). All of the write is rolled back.
- **It needn't find again what the check found.** `statedb.Found` is `statedb.Checked` whose check returns that beside its error, and whose change has it as its last argument. Nothing changes a row between the two. Buildkite's changes have their job, build or plan of steps so ([`reports.go`](../internal/buildkite/builddomain/reports.go)).
- **`tx.Exec` must change one row**, and `tx.ExecAll` may change any number, and says how many.
- **`statedb.One` and `tx.Row`** read a row that is there. That it isn't is a fault.
- **`statedb.Must(f(tx.DB, …))`** is for a function that can refuse whoever else asks it, and here has nothing to.

## Who may do what

[`orgdb/may.go`](../internal/github/orgdb/may.go) is the one answer for a person, an App's bot, an installation's token and a job's token.

| To ask | Write |
| --- | --- |
| Who, on which repository | `a, err := orgdb.InRepo(db, w, p.Repo)`: `a.By`, `a.Role`, and the repository's facts (`a.ID`, `a.Archived`, `a.Settings`, …) |
| At least a role | `a.Require(orgdomain.Write)`. Who can't see the repository hears that there is none, and an archived one is refused |
| At least a role, of a setting | `a.RequireAdmin()`, which lets an archived one be |
| An App's own permission | `a.RequireGrant(db, "issues", "pull_requests")`, any of them at write. People pass. `a.Grant` is the level |
| Who, in which organisation | `orgdb.InOrg(db, w, p.Org)`, then `a.RequireOwner()` or `a.Grant` |
| Only a person, whichever | `orgdb.UserOf(db, w)` |

`prdb` has the common pairs: `repoAccess(db, w, repo, role)`, and `pushAccess` for what moves a branch. That the installation or the job may act at all is asked of every write, before its check (`CheckActing`).

## Writing a follow-up or a deadline

- **If the rows say it, ask them.** A job is queued because its needs are over. Auto-merge merges because nothing holds the pull request. This is nearly every case.
- **If only the write can say it, a system owes it**, as a row of `owed` ([`owed.go`](../internal/github/prdb/owed.go)): the runs that a write starts, and the deletion of a head that auto-merge or a merge queue landed. A row goes once its write is made. Don't add a kind if a row says it already.
- **Offer only what your check takes**: [the rest](#one-that-is-refused) is our fault.
- **Make "nothing to do" one indexed query.** Join from what waits with `CROSS JOIN`: SQLite keeps no statistics here, and would begin with every issue or pull request. `TestAskedAfterEveryWriteScansLittle` reads the plans.
- **Order matters**, and is the list in `module.go`: what is owed (runs, then deletions), jobs, merges, the queue, then the deployments that a later one makes inactive.

For a **deadline**, besides:

- **It is an indexed `due` column and `LIMIT 1`**, the soonest first, as it is asked on every write too.
- **It offers a time and a function** that makes the write, which is called only for one that is made.
- **It is told until when to look**, for one that has to work out what it offers. One that would bring on too much says so first, as [schedules](actions.md#schedules) do.
- **Order decides between two at one second**: what a [runner rule](runners.md) has a runner report is in time, so it comes before the end of a job that nobody reports on.

## Systems

After the change, every module's systems run in the order listed in `module.go`, each reading what those before it wrote. They derive what is asked often: permissions, a branch's rules in force, `reviewDecision`, mergeability, the checks gate, counts, `updated_at`. Most work it all out again. What a change must tell a system is a row, not an argument, and so is what a system asks of the rows as they were (`was_before`, [`run_before.go`](../internal/github/prdb/run_before.go)).

### Systems that look narrowly

One that a large repository made slow does less, in two ways:

1. **`System.Runs`** lists every type with whether it runs after it. `statedb.New` refuses a type that isn't there. GitHub's come from the [write type table](writes.md#adding-a-write-type) (`gate`, `rules`, `access`).
2. **[`scope.go`](../internal/github/prdb/scope.go)** says of which pull requests a write can have changed something. A write that it doesn't know has a system look at everything. Which branch one moved is `landedOn`, and which refs it touched at all, whatever wrote them, is rows: `touched_refs`, by triggers, by which a branch gets its layers anew. `merge_queue` goes by `prdomain.MovesQueues`, as the webhooks do.

`TestNarrowSystemsMissNothing` runs a second twin that skips nothing beside the first, and compares. Tell a new type in `scope_stories_test.go`, and what a system newly reads or writes in `watch_test.go`. `TestNobodyKeepsWhatWasTaken` does the same for who may do what, in random worlds of people, teams, Apps and packages. **A token's access is no system's**: its rows are written with it and dropped with it (`addTokenAccess`), so a job that starts and ends costs no more in a large organisation.

### updatedAt bump rules

Each type of `orgdb` and `prdb` has a rule beside its check and its change: what it bumps, how sure we are, and the source ([the rules](domain-pull-requests.md#updatedat)). The `updated_at` system applies it, and nothing else sets `updated_at`, but for the row's creation and an approval that a push makes stale. `pkgdb`'s few bumps are part of the changes.

## Reads

### Reads see only what is visible

The database is reached only through `State.Read` and `State.Ask`, at the clock's now. A value that GitHub shows late ([consistency](consistency.md)) is written with the time from which it shows, and SQL compares it with `statedb.ReadNow`. Only reads use that. A check, a change and a system use the write's own time, `w.At`.

- **Who reads** is a key bound in SQL (`orgdb.AccessKey`): a login, or a token's own. A repository is visible if it is public or the key has a `repo_permissions` row. Hidden and missing are the same `ErrNotFound`.
- **Lists** go through one engine, `statedb.Paginate`: keyset cursors in GitHub's own format (`cursor:v2:` and a MessagePack `[key, id]`), and REST's `page` as an offset over the same order. Files, commits and labels page by position (`PaginatePositions`).

### Reads as a rule asks

A read is a function of a `statedb.DB`, as a check's questions are: `pkgdomain.Tags(db, p)`. The handlers of Buildkite's and npm's APIs ask for the `DB` once for a request (`Shell.Ask`). GitHub's have a `Reader`, whose methods get theirs from `State.Read`, for who asks matters to nearly all of them.

**A read's error is an answer, never a fault.** It says that there is no such thing (`ErrNotFound`), or that a cursor that a client sent is none. A read that can say neither has no error. A query that fails panics, and so does a row that points at one that isn't there. In a request or a write the engine makes that a fault, with the twin's own 500 and all of it rolled back. Whoever is in neither, such as what sends webhooks in the background, asks with `State.Ask`, which gives it as an error. `TestAFailedQueryIsAFault` breaks a query in each way in.

### Pinned reads

Inside a write, `State.Read` reads at the write's own time and sees the rows as they are so far. The [webhook outbox](webhooks.md#the-decision) reads so before and after each write.

### Search

There is no index. A search reads every row that the viewer can see, and `internal/github/search` filters and sorts in Go.

### What is kept in memory

`statedb.KeptBy` keeps a value for one database, dropped if a write rolls back. Keep what no later write changes: a repository's commits and objects (`store.go`; its refs beside them are read again where `ref_moves` says that they moved), workflow files by their text, a workflow run's plan, and who has a commit in the history of a commit (`read_assoc.go`). What does change has a version, a column that triggers raise, and is read again once that moved: the jobs of a run that isn't over (`jobsNow`). `TestKeptStoresAreAsLoaded` checks the first. What later writes do change is kept only if one function makes all of those changes, and a test compares it with the rows after each: a build's jobs (`derive` of [Buildkite's](../internal/buildkite/builddomain/derive.go)), as most writes are a report of one job of thousands.

**What one request has read** is kept for the rest of it (`prdb.Memo`), by viewer, and only while no write and no move of the clock comes between: pull requests, repositories, accounts, commits. What a reader gives is so shared by all that ask, and nobody changes what its slices and pointers lead to. `TestMemoAnswersAsAFreshRead` checks it.

## Deleting a repository

`repo_deleted` deletes the `repos` row, and the database does the rest: a table that references a repository, or anything under one, declares `ON DELETE CASCADE`, or `SET NULL` for an optional reference.

`orgdb` owns `repos`. `prdb` writes the columns that follow from its own tables: `pushed_at` and `is_empty` (`orgdb.RecordPush`), `open_issues` (by triggers on `issues`), `size` (as a commit brings new contents), and `default_branch` as that branch is renamed.

## Testing a write

- **Tests ask the rows.** `domainstest.State` is a state with nobody asking it. `Redo` calls back after each write told, with all that it brought on, and `RedoEach` after every single write. `Empty` has all of the twin's modules, `From` goes on from a story's image, and `Refusal` says why a write isn't taken.
- **Compare with main** what a change may alter without meaning to: send one random stream of writes to both binaries over HTTP, and compare the answers, `seq` in the status, and the reads. It finds what no test asks.

## The tests in shards

The pull request module's tests are its longest, so they stand in packages that run side by side, each one test at a time on one P (`prtest.Main`), as SQLite's allocations take one lock of the process.

| Under [`internal/github/prdb`](../internal/github/prdb) | What is in it |
| --- | --- |
| `prdb` itself | Every test of a feature. **A new test goes here** |
| `shards/worlds` | What goes through the largest worlds |
| `prtest` | What they share: a twin's state (`Twin`), and a story with nearly every type (`Story`). `TestNarrowSystemsMissNothing` says which type no story has |
