# 396: One thin path of GitHub's, whole

Depends on: 395

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

A push starts a workflow, a runner's check passes, auto-merge merges and a webhook goes out, all on SQL. It proves the design on the hardest twin, and shows the areas how it is done.

## Context

npm's twin has no follow-ups, git, or permission from many sources, so this is the unproven part.

## In scope

- Who may do what, as every area will ask it: a person, a bot, an installation's token and a job's, on a repository or an organisation, from the rows (`repo_permissions` has most).
- The checks and follow-ups of: a push, a workflow run and its jobs by a runner rule, a check run, enabling auto-merge, and a merge as far as this path needs.
- Git's objects in a check: from `prproj`'s kept stores, not a second copy.
- The pattern, in `docs/projection.md` or its successor: where a feature's content, check, change, follow-up and reads live. One package for a domain, if that comes out simplest.
- Measured against main: a load of the example world, 3,000 issues and 3,000 comments over REST (main: 4.7 and 2.5 ms each on an 8-core machine).

- The example worlds without the twin's own lines that this path now makes by itself (runs, jobs, merges), in the same order, so that no ID moves.
- What asking every follow-up and deadline costs a write, measured, as the areas will add more. A follow-up gets no event ([394](../done/394-engine-and-npm.md#outcome)): if a push's runs come out clumsy as rows that are owed, say so here, before the areas copy it.

## Out of scope

- The rest of any area.

## Done when

- [ ] The path is a test over HTTP, with refusals along the way.
- [ ] The numbers are in the Outcome. **If it can't be about as fast as main, or the pattern is no simpler than two copies, stop and tell Jack.** Otherwise the areas start.

## Outcome

**In short.** The path runs on SQL alone, from a `git push` to the webhook, with its refusals: `TestPushToMerge` (`internal/server`) is it over HTTP, and the same file passes on main's code. It is as fast as main. The pattern is simpler to read than two copies, and not shorter yet.

**Not in it: runner rules**, which wait for [397](397-buildkite-on-the-engine.md). The runner of the path is a report over `/_twin/events`.

### Is it simpler than two copies?

Yes, but not by the lines of a check. A check over rows is about as long as the one over Go maps: merging, with auto-merge and the deletion after it, took about 600 lines and takes 750 with the rules that it asks. What goes is the other half: the maps, the code that keeps them true after each write, the callbacks between the domains, and the tests that two copies agree. A reader finds the check and the change of a type in one entry of the feature's `Writes`, and one function answers a question whoever asks it (`runNow` for the check, the follow-up and the deadline; `layersOf` for the check and the read).

**So far there is more code, not less**: 446 lines fewer in `internal/eventlog`, 2,600 more in `internal/projection`. The maps can't go while other areas' tests ask them, and about 1,000 lines of starting and stepping workflow runs are there twice until 406 has the other triggers.

- **Concepts gone** for what is ported: `Domain.Check`, `Follow` and `Wake`, what is owed kept in memory between two writes, `KnowNotStarted` with a second gate for the reads.
- **Concepts new**: `Checked` and `Unchecked` for a type; `InRepo` and `InOrg`, who may do what; one table, `owed`.

### Speed

Against main's binary at the same moment, load average 1.3 to 2.3, on 8 cores:

|  | Runs | main | now |
| --- | --- | --- | --- |
| A comment over REST, 3,000 | 3 | 2.27 to 2.35 ms | 2.25 to 2.27 ms |
| An issue over REST, 3,000 | 3 | 4.51 to 4.68 ms | 4.39 to 4.65 ms |
| A push, 500 | 4 | 2.11 to 2.20 ms | 2.12 to 2.14 ms |
| A push that starts a run, and its job's two reports, 300 | 4 | 2.89 to 2.99 ms | 3.37 to 3.39 ms |
| A branch, a pull request, auto-merge and its check, 100 | 4 | 11.9 to 12.1 ms | 12.2 to 12.3 ms |
| A comment while 30 pull requests wait to merge, 1,000 | 4 | 2.64 to 2.67 ms | 1.56 to 1.57 ms |

The checks of a comment and an issue are 400's, so those two rows have the cost of asking, and not of a check.

**What a write pays for the engine's questions**, in µs, in process:

|  | A comment | A push | A comment, 300 runs queued |
| --- | --- | --- | --- |
| Its check | none yet | 135 | none yet |
| The three follow-ups | 7 | 8 | 7 |
| The deadline | 3 | 4 | 36 |
| The systems that owe and step (`owed`, `run_starts`, `landed_heads`, `run_steps`) | 5 | 184 | 9 |
| The whole write | 251 | 1,020 | 511 |

None grows with the world. `run_starts` reads the repository's store and files to see whether anything listens.

### Follow-ups without an event

Not clumsy, with one small table. Jobs, their ends and auto-merges are asked of rows that are there anyway. Only the runs that a push starts and the deletion of a head that auto-merge landed can't be told from the rows afterwards, so a system puts them in `owed`, in order, and the follow-up offers what is there. No change to the engine.

### How we know

- **Beside main.** A script sent the same random writes of the path (pushes, refs, runs, jobs, App's checks, protection, rulesets, merges, auto-merge, job tokens, by people who may and who may not) to main's binary and to this one, and compared every answer, every number and the reads. 199 runs of 150 writes, then 60 of 600, with about 14,000 taken and 19,000 refused. It found three mistakes of mine that no test had (two of words, and the switch that forgets runs that weren't started). After those, one difference: main names a pull request at random where several would do, and this the lowest.
- **The example worlds**: `base.jsonl` lost its four lines of the twin's own, and no other line of it or of a story changed.
