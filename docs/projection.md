# Projection

> How GitHub's twin takes a write: what checks it, what changes, what follows from it, and what a read then sees. With how to bring back the check of a write that has none yet.

A twin's world is one SQLite database, and a write is one transaction on it ([one state](one-state.md)). Each domain is a `projection.Module`: `orgproj` (accounts, repositories, Apps), `prproj` (git, issues, pull requests, checks, Actions), `pkgproj` (packages), and the small ones of the harness. [`internal/domains`](../internal/domains/domains.go) lists them. [`internal/engine`](../internal/engine/do.go) does the writes.

```mermaid
flowchart LR
    ev[a write] --> check
    subgraph tx [one transaction]
        check["Check, Objects: refuse, or not"] --> apply["Apply: change rows"] --> systems["Systems: derive rows"] --> follow{"FollowUps: what is called for now?"}
        follow -->|"a write by the twin itself"| check
    end
    follow -->|nothing| done[committed]
    clock[the clock moves] --> deadlines["Deadlines: what does time bring on next?"] --> check
```

## Where things are

| What | Where |
| --- | --- |
| **Content**: the payload's struct and its type | `prdomain/events_<thing>.go`, in `internal/eventlog` |
| **Pure rules**: what can be said of values alone, given facts | Beside it, exported: `CommitsPushed.Lands`, `Merging.LayersRefuse`, `RunNow.Next` |
| **The feature**: its tables, and for each type its check, its change and its `updatedAt` rule | `prproj/apply_<thing>.go`, in `internal/projection`, with a line in `features()` |
| **Checks** | Beside the change if short. If long, or if several types ask it, in `check_<subject>.go` |
| **What a write brings on** | A `followX` or `xDue` function beside its rule, with a line in `module.go` |
| **Reads** for the APIs | `prproj/read_<thing>.go`, methods of `Reader` |

The same holds for `orgdomain` with `orgproj` and `pkgdomain` with `pkgproj`. The old domains of organisations and packages (`orgdomain.Domain` and `pkgdomain.Domain`, Go maps) still track writes for packages' tests and decide nothing. They go with [408](../tasks/ready/408-delete-the-log.md).

## An example: cancelling a workflow run

**The feature** says, for each type of write, what checks it and what it changes ([`apply_actions.go`](../internal/projection/prproj/apply_actions.go)):

```go
Writes: map[eventlog.Type]projection.Write{
	prdomain.TypeWorkflowRunCancelRequested: projection.Checked(checkWorkflowRunCancelRequested, applyWorkflowRunCancelRequested),
	prdomain.TypeWorkflowRunRerequested:     projection.Unchecked(applyWorkflowRunRerequested), // still to be ported
```

**The check** asks who writes, then what there is, then the rule, in the order in which GitHub refuses ([`check_runs.go`](../internal/projection/prproj/check_runs.go), shortened):

```go
func checkWorkflowRunCancelRequested(db projection.DB, ev eventlog.Event, p prdomain.WorkflowRunCancelRequested) error {
	a, err := actionsWriter(db, ev, p.Repo) // who may
	if err != nil {
		return err
	}
	var suite int64
	db.Get(`SELECT r.suite_id FROM workflow_runs r JOIN workflows w ON w.id = r.workflow_id WHERE r.run_id = ? AND w.repo_id = ?`, []any{p.Run, a.ID}, &suite)
	run, ok := runNow(db, suite) // the facts, from rows
	switch {
	case !ok:
		return fmt.Errorf("%w: workflow run %d in %s", eventlog.ErrReference, p.Run, a.FullName)
	case run.Over(): // the rule, which is pure
		return fmt.Errorf("%w: %w: %d", eventlog.ErrInvalid, prdomain.ErrWorkflowRunOver, p.Run)
	}
	return nil
}
```

**The change** marks the attempt as asked to stop, and no more. **A system** (`run_steps`) sees that the run changed and keeps whether it has something to do now, and when time next brings something on. **The follow-up** (`followRuns`) then offers what that is, one write at a time: a queued job cancelled, then the next. **The deadline** (`runsDue`) offers the end of the job that never answers, at the time it runs out.

All of them, and the check of what a runner reports, ask one function, `runNow`, and one pure rule on it, `RunNow.Next` or `RunNow.Due`. That is the point of the pattern: **one function for each question**, whoever asks.

## Writing a check

- **Same refusals, same order, same words** as the old one's. Which error comes first is what a consumer sees.
- **Ask rows that are already derived** before you write a query: `repo_permissions` (through [`InRepo`](#who-may-do-what)), a branch's rules (`layersIn`), what reports say of a commit (`layerChecks`), `pulls.conflicting`. If a read answers the question, make it a function of a `projection.Querier` that both call.
- **`db.Get`, `db.Has` and `projection.All`** have no error to look at: a query that fails is a mistake of ours, and the engine makes the panic a fault of that request. In a change, `tx.Exec` must change one row, and `tx.ExecAll` may change any number.
- **Git** comes from `loadStore(ctx, db, repo)`, which gives a copy of the repository's store that is yours to change. It is cheap: commits and objects are kept between writes.
- **A rule about a later module's rows** is that module's, in its `Module.Objects`, which is asked once the write's own check took it. `prproj` so refuses settings, a visibility or a plan that a repository's rules can't live under ([`check_repo.go`](../internal/projection/prproj/check_repo.go)).
- **No query that reads everything.** A check runs on every write of its type, and a follow-up on every write there is.
- **The change trusts the check.** It refuses nothing. If it finds the world otherwise, that is a fault (`projection.ErrFault`).

## Who may do what

[`orgproj/may.go`](../internal/projection/orgproj/may.go) is the one answer for a person, an App's bot, an installation's token and a job's token.

| To ask | Write |
| --- | --- |
| Who, on which repository | `a, err := orgproj.InRepo(db, ev, p.Repo)`: `a.By`, `a.Role`, and the repository's facts (`a.ID`, `a.Archived`, `a.Settings`, …) |
| At least a role | `a.Require(orgdomain.Write)`. Who can't see the repository hears that there is none, and an archived one is refused |
| At least a role, of a setting | `a.RequireAdmin()`, which lets an archived one be |
| An App's own permission | `a.RequireGrant(db, "issues", "pull_requests")`, any of them at write. People pass. `a.Grant` is the level |
| Who, in which organisation | `orgproj.InOrg(db, ev, p.Org)`, then `a.RequireOwner()` or `a.Grant` |
| Only a person, whichever | `orgproj.UserOf(db, ev)` |

`prproj` has the common pairs: `repoAccess(db, ev, repo, role)`, and `pushAccess` for what moves a branch. That the installation or the job may act at all is asked of every write, before its check (`CheckActing`).

## What a write brings on

**A follow-up is asked of the rows after every write, and isn't told which write it was.** It offers writes by the twin itself. The engine makes the first, then asks again from the start. So:

- **If the rows say it, ask them.** A job is queued because its needs are over. Auto-merge merges because nothing holds the pull request. This is nearly every case.
- **If only the write can say it, a system owes it**, as a row of `owed` ([`owed.go`](../internal/projection/prproj/owed.go)): the runs that a write starts, and the deletion of a head that auto-merge or a merge queue landed. A row goes once its write is made. Don't add a kind if a row says it already.
- **Offer only what your check takes.** One that is refused is our fault: a test fails, and a command logs it and goes on.
- **Make "nothing to do" one indexed query.** It is asked on every write of any type. Ours cost 2 to 3 µs each.
- **Order matters**, and is the list in `module.go`: what is owed (runs, then deletions), jobs, merges, the queue, then the deployments that a later one makes inactive.

A **deadline** offers what time alone brings on, with when, soonest first: an indexed `due` column and `LIMIT 1`. It is asked on every write too, so it offers the time and a function that makes the write, which is called only once the write is due. It is told until when to look, for one that has to work out what it offers: past that nothing is made. One that would bring on too much says so first, as [schedules](actions.md#schedules) do. Of two at one second, the first in `module.go` is first: what a [runner rule](runners.md) has a runner report is in time, and so comes before the end of a job that nobody reports on ([`run_rules.go`](../internal/projection/prproj/run_rules.go)).

## Systems

After the change, every module's systems run in the order listed in `module.go`, each reading what those before it wrote. They derive what is asked often: permissions, a branch's rules in force, `reviewDecision`, mergeability, the checks gate, counts, `updated_at`. Most work it all out again. What a change must tell a system is a row, not an argument, and so is what a system asks of the rows as they were (`was_before`, [`run_before.go`](../internal/projection/prproj/run_before.go)).

### Systems that look narrowly

One that a large repository made slow does less, in two ways:

1. **`System.Runs`** lists every type with whether it runs after it. `projection.New` refuses a type that isn't there. GitHub's come from the [event type table](event-log.md#adding-an-event-type) (`gate`, `size`, `rules`).
2. **[`scope.go`](../internal/projection/prproj/scope.go)** says what it needn't look at. A write that it doesn't know has it look at everything.

`TestNarrowSystemsMissNothing` runs a second twin that skips nothing beside the first, and compares. Tell a new type in `scope_stories_test.go`, and what a system newly reads or writes in `watch_test.go`.

### updatedAt bump rules

Each type has a rule in its feature's `Bumps`: what it bumps, how sure we are, and the source. The `updated_at` system applies it, and nothing else sets `updated_at`, but for the row's creation and an approval that a push makes stale. A type without a rule fails when the module is made ([the rules](domain-pull-requests.md#updatedat)).

## Reads

### Reads see only what is visible

The database is reached only through `Projection.Read`, at the clock's now. A value that GitHub shows late ([consistency](consistency.md)) is written with the time from which it shows, and SQL compares it with `projection.ReadNow`. Only reads use that. A check, a change and a system use the write's own time, `ev.At`.

- **Who reads** is a key bound in SQL (`orgproj.AccessKey`): a login, or a token's own. A repository is visible if it is public or the key has a `repo_permissions` row. Hidden and missing are the same `ErrNotFound`.
- **Lists** go through one engine, `projection.Paginate`: keyset cursors in GitHub's own format (`cursor:v2:` and a MessagePack `[key, id]`), and REST's `page` as an offset over the same order. Files, commits and labels page by position (`PaginatePositions`).

### Pinned reads

Inside a write, `Projection.Read` reads at the write's own time and sees the rows as they are so far. The [webhook outbox](webhooks.md#the-decision) reads so before and after each write.

### Search

There is no index. A search reads every row that the viewer can see, and `internal/github/search` filters and sorts in Go.

### What is kept in memory

`projection.KeptBy` keeps a value for one database, dropped if a write rolls back. Keep only what no later write changes: a repository's commits and objects (`store.go`), and workflow files by their text. `TestKeptStoresAreAsLoaded` checks the first.

### Read traces

For [the agreement tests](api-agreement.md#read-traces), `Projection.Trace` records every statement a request reads, with a hash of its rows. A traced request gets nothing that is kept.

## Deleting a repository

`repo_deleted` deletes the `repos` row, and the database does the rest: a table that references a repository, or anything under one, declares `ON DELETE CASCADE`, or `SET NULL` for an optional reference.

`orgproj` owns `repos`. `prproj` writes three of its columns, as their content is in its tables: `pushed_at` with `is_empty` (`orgproj.RecordPush`), `open_issues` and `size`.

## Porting a type of write

1. **Find it**: `grep -rn "projection.Unchecked" internal/projection`. Comments that begin with your card's number (`// 405:`) are what a card before you left for you.
2. **Read the old check** in `internal/eventlog/<domain>`. If it is gone from there, it is in main.
3. **Write the check** in `prproj` or `orgproj` and wire it with `projection.Checked`. What needs no facts from the state moves out of the old check as an exported pure function, and what is left of the old check goes.
4. **Follow-ups and deadlines** the same way. Then take the twin's own lines out of [the example worlds](base-world.md): `go run ./internal/world/gen internal/world`. No other line may change.
5. **Tests ask the rows.** `domainstest.State` is a state with nobody asking it. `Replay` calls back after each write told, with all that it brought on, and `ReplayEach` after every single write. `domainstest.Old` has the old domains beside it, and `Old.Refusal` asks the rows first and the old check after.
6. **Compare with main.** Send one random stream of writes to main's binary and to yours over `/_twin/events`, and compare the answers, `seq` in the status, and the reads. It finds what no test asks.

## The tests in shards

The pull request module's tests are its longest, so they stand in packages that run side by side, each one test at a time on one P (`prtest.Main`), as SQLite's allocations take one lock of the process.

| Under [`internal/projection/prproj`](../internal/projection/prproj) | What is in it |
| --- | --- |
| `prproj` itself | Every test of a feature. **A new test goes here** |
| `shards/worlds` | What replays the largest worlds |
| `prtest` | What they share: a twin's state (`Twin`), and a story with every type (`WholeStory`; tell a new type there) |
