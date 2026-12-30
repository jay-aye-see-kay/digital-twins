# 417: Names that say what is there

Depends on: 413, 416, with nobody working beside it

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

No package, type or doc is named for the event log or the projection, which are gone.

## Context

[408's proposal](../done/408-delete-the-log.md#proposal-names-at-the-end), with files and uses counted. Before the check (414) and the reviews (415), so that they read the code as it stays.

## In scope

- The proposal's table, by one script that is kept until the merge, so that it can be run again on a branch.
- The small domains (faults, consistency, hooks; Buildkite's and npm's pairs) as one package each.
- What the script can't do: comments that say 'the domain' for a check, 'appended' for written, the docs' names and links.
- What 408 found dead on main too, and `execOne`, `exec` and `one`, which are `Tx.Exec`, `ExecAll` and `Get`.

- `command.Seeded` and each command's `seed`, which choose the world to start from ([413](../done/413-no-more-events.md)).
- [395's red tests](../done/395-red-tests.md) are green: its links and `redcheck` words go, the file is history.

## Out of scope

- Anything that changes what the code does.

## Done when

- [x] `grep` finds 'projection' and 'event log' in history alone.
- [ ] `mise run verify` passes: by the main session.

## The names

Settled by a trial of the whole repository with the compiler, before the script ran. **The rule: `xdomain` is what can be said of a domain without its rows (its writes and pure rules), `xdb` its tables, checks, changes and reads.** A domain small enough is one package, `xdomain`.

| Was | Is | Why, and not the proposal's |
| --- | --- | --- |
| `eventlog`, `Event`, `EventType()` | `write`: `write.Write`, `write.Draft`, `write.By`, `write.ErrInvalid`, `WriteType()` | As proposed. 44 variables and functions are called so where it is imported, and 13 of them stood in its way: renamed |
| `projection`, `Projection`, `projection.Write` | `statedb`: `statedb.State`, `statedb.Tx`, `statedb.Module`, `statedb.Change` | `state` is a variable 81 times in 57 files, and is GitHub's word for open and closed. `db` is one 957 times |
| `eventlog/orgdomain`, `prdomain`, `pkgdomain` | The same, in `internal/github` | `org`, `pr` and `pkg` are variables 159, 296 and 23 times. 'Domain' is the docs' word, and never was the log's |
| `projection/orgproj`, `prproj`, `pkgproj` | `github/orgdb`, `prdb`, `pkgdb` | `prstate` reads as open or closed |
| `faultdomain`, `faultproj`, and `github/faults`, which answers them | `github/faults` | One package for three |
| `consistdomain`, `consistproj` | `github/consistency` |  |
| `hookdomain`, `hookproj` | `github/hooks` |  |
| `domains`, `typetable` | `github/domains`, `github/writetypes` |  |
| Buildkite's `buildproj`, `hookproj`, `orgproj`, `pipeproj`; npm's `countproj`, `orgproj`, `pkgproj` | In `builddomain` and so on, as `read*.go` |  |
| A module's `New()` | `Module()` | As the outbox's and the feed's |
| `Append`, `AppendAll`, `f.append`, `WantAppended`, `WantNothingAppended` | `Write`, `WriteAll`, `f.tell`, `WantWrites`, `WantNoWrite` |  |
| `webhook.Tick`; `World.Events()`; `prtest.Replay` | `webhook.Cause`; `World.Writes()`; `prtest.Redo` |  |
| A variable `ev` | `w`, or `wr` where a `w` is there | By its type: 955 and 114 |
| `events_<thing>.go` | `writes_<thing>.go` |  |
| `docs/projection.md`, `event-log.md`, `pull-request-events.md` | `docs/state.md`, `writes.md`, `pull-request-writes.md` |  |

**Words**: a write is made, or written; never appended. An event is the service's own (a webhook's, a timeline's, the feed's, what starts a workflow).

**What stays**: refusals' words, which are answers (`invalid event`, `unknown event type`, `tell another event first`).

## Outcome

No package, type, file or doc is named for the log or the projection, and nothing that a twin answers has changed. `grep` finds the two words in history, in decisions (`one-state.md`, `initial-brief.md`, `writes-now.md`), and where they mean something else.

**The shape**

- For every twin: `internal/write` is what a write is, `internal/statedb` the state that takes it.
- For GitHub, in `internal/github`: `orgdomain`, `prdomain`, `pkgdomain` without SQL; `orgdb`, `prdb`, `pkgdb` with it; `faults`, `consistency`, `hooks` as one package each.
- Buildkite's and npm's domains are one package each. **11 packages fewer** (185 to 174).

**How**: `/home/agent/one-state-compare/rename-417.py`, with a Go program beside it that renames variables by their types, and a file of rules for prose. It takes a tree with the old names and refuses any other. **For a branch from before**: run it there, commit, and merge that. 418 and 419 came in so, with no conflict.

**What shows that nothing changed**: every string literal of the code compared before and after. Only paths, tests' messages and our own faults' words differ (`pull request state: …`). Lint has no issue, the generators make what they made, and each of the 33 mutants is there once and builds.

**What went besides**: `ReleaseAnywhere`, `EnvironmentReviewerAccount` and `ListState` of `prdb`, which nothing called. `command.Seeded` is `command.From`.

**Not done**

- `execOne`, `exec` and `one` of `prdb` and `orgdb`, which are `Tx.Exec`, `ExecAll` and `Get` (433 calls when 408 counted). It is no rename: each caller loses an error.
- `scope.InScopeFields`, and the columns `reviews.dismissed_by_id` and `gone_issues.to_repo_id`, which nothing reads.
- `docs/state.md`, `writes.md` and `pull-request-writes.md` are right again and hardly shorter. `actions.md` still says 'event' for a write in places, beside the workflow's own.

**For later cards**

- **'Event' in a comment**: the script left a paragraph alone if it speaks of webhooks, timelines, the feed, triggers or reviews. Some there still mean a write.
- **`control.FailWith` and `controltest.Plain`** cut the old words out of refusals by a pattern. Whoever changes `write.ErrInvalid`'s text changes both.
- A variable `write` hides the package. The compiler says so only where both are used.
