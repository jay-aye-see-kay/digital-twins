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

- [x] The path is a test over HTTP, with refusals along the way.
- [x] The numbers are in the Outcome. **If it can't be about as fast as main, or the pattern is no simpler than two copies, stop and tell Jack.** Otherwise the areas start.

## Outcome

**In short.** The path runs on SQL alone, from a `git push` to the webhook, with its refusals and a runner rule: `TestPushToMerge` (`internal/server`) is it over HTTP, and the same file passes on main's code. It is about as fast as main. The pattern is simpler to read than two copies, and not shorter yet. So the areas can start: [how](../../docs/projection.md).

249 of 395's 749 red tests are green. One that was green is red, `TestPullsOfOthers`: it now asks the rows, which 406 has yet to write. [What is left, by card](../done/395-red-tests.md).

14 types of write are checked: a push, a ref made, moved and deleted, a workflow run and its cancel, the switch of runs, a check run made and reported on, a job's token, auto-merge on and off, a merge, a head's deletion. Runner rules are checked by the engine's module. The other 230 or so are `projection.Unchecked`.

### Is it simpler than two copies?

**Yes, but not by the length of a check.** A check over rows is about as long as the one over Go maps: merging, with auto-merge and the head's deletion, took 616 lines and takes 626, counted by function and without what either reads. What goes is the other half: the maps, the code that keeps them true after each write, the callbacks between the domains, and the tests that two copies agree. The check and the change of a type are one entry of its feature's `Writes`, and one function answers a question whoever asks it: `runNow` for a check, a follow-up, a deadline and a rule, `layersOf` for a check and a read.

**So far there is more code**: 535 lines fewer in `internal/eventlog`, 2,713 more in `internal/projection`. The maps can't go while other areas' tests ask them. Starting and stepping workflow runs is there twice, about 1,000 lines, until 406 has the other triggers and environments.

- **Concepts gone** for what is ported: `Domain.Check`, `Follow` and `Wake`, what is owed kept in memory between two writes, a second gate for the reads (`KnowNotStarted`).
- **Concepts new**: `Checked` and `Unchecked` for a type; `InRepo` and `InOrg`, who may do what; one table, `owed`.
- **A check needs no `//nolint`**: `.golangci.yml` lets it pass on the refusal of a rule as it is.

### Follow-ups without an event

**Not clumsy, with one small table and no change to the engine.** Jobs, their ends, auto-merges and what a rule has due are asked of rows that are there anyway. Only the runs that a push starts and the deletion of a head that auto-merge landed can't be told from the rows afterwards. A system puts those in `owed`, in order, and the follow-up offers what is there.

### Speed

Against main's binary in turn, four runs each, on 8 cores at a load average of 1.3 to 3.4, in ms:

|                                                                 | main         | now          |
| --------------------------------------------------------------- | ------------ | ------------ |
| A comment over REST, 3,000                                      | 2.28 to 2.45 | 2.33 to 2.48 |
| An issue over REST, 3,000                                       | 4.30 to 4.95 | 4.42 to 4.95 |
| A push, 500                                                     | 2.21 to 2.41 | 2.20 to 2.40 |
| A branch, a pull request, auto-merge, its check, the merge, 100 | 12.2 to 13.2 | 12.6 to 13.5 |
| A push, its run, and its job by hand, 300                       | 3.54 to 3.67 | 4.20 to 4.59 |
| The same, its job by a rule                                     | 3.04 to 3.61 | 3.86 to 4.19 |
| A comment while 30 pull requests wait to merge, 1,000           | 2.73 to 3.05 | 1.60 to 1.77 |
| A comment while 300 jobs wait, no rule                          | 2.02 to 2.17 | 1.73 to 1.95 |
| The same, a rule due in days                                    | 2.04 to 2.30 | 1.87 to 2.07 |

The checks of a comment and an issue are 400's: those rows have the cost of the questions and not of a check.

**Where a write's time goes**, in process, in µs:

|  | A comment | A push | A push, its run, its job by a rule (5 writes) | A comment, 300 jobs wait | The same, a rule has them |
| --- | --- | --- | --- | --- | --- |
| Check | none yet | 143 | 326 | none yet | none yet |
| Change | 23 | 250 | 522 | 25 | 25 |
| Systems that were there | 131 | 432 | 647 | 211 | 273 |
| Systems that owe and step | 4 | 199 | 778 | 5 | 9 |
| The three follow-ups | 8 | 10 | 79 | 8 | 9 |
| Deadline: rules | 3 | 4 | 263 | 4 | 118 |
| Deadline: runs | 2 | 3 | 74 | 35 | 33 |
| All | 187 | 1,075 | 2,807 | 307 | 485 |

A question with nothing to say costs 2 to 4 µs. Once a job waits, the deadlines cost what the table says, and no more for 1,200 jobs than for one. **For 408, what is slow and the best idea for each**:

- **A rule that has a job costs every write 0.12 ms**, however far off it is: a deadline offers the write with its time, and so builds the report and checks it. Offer the time and a function that makes the write, which the engine calls once it is due. The runs' 35 µs go the same way.
- **`run_starts`, 0.19 ms a push** in a repository where nothing listens: it loads the git store and works out the push before it looks for workflow files. Ask `git_files` for one at the tip first.
- **A push loads the store three times** (check, change, `run_starts`), each reading every branch. Keep it for the transaction.
- **`run_steps`, 0.09 ms a report**: `runNow` reads the run's plan, which never changes. Keep it by run (`KeptBy`).

### How we know

- **Beside main.** A script sent the same random writes of the path (pushes, refs, runs, jobs, Apps' checks, protection, rulesets, merges, auto-merge, job tokens, runner rules, the clock, by people who may and who may not) to main's binary and to this one, and compared every answer, every number, `next_due` and the reads. With the final code, 298 runs of 150 writes, 15,280 taken and 13,429 refused, have no difference. Two batches of longer runs (60 of 600 writes, 150 of 250) had shown none after 37 minutes, and were stopped before their end, so they have no count. Earlier rounds found three mistakes that no test had, all mended: two of words, and that turning runs off forgets those that weren't started. They also showed that main names a pull request at random where several would do: this names the lowest.
- **The example worlds**: `base.jsonl` lost its four lines of the twin's own. No other line of it, and no story, changed.
- **The fidelity replay**: `merge-gate`, which stopped part way, has nothing unexplained. The total went from 94.4% to 94.9%.

### Tests changed

- **Four that count a world's writes by the lines of its seed** now go by the last one's number, as the twin's own aren't lines any more: `TestBaseLoadsIntoTheTwin`, `TestAStoryFileFollowsTheBaseWorldOrSaysItCant`, `TestRunServesTheBaseWorld`, `TestRunServesAStoryFromItsFile`. No answer of the API was changed in a test.
- **Tests that asked the Go maps** for what is ported ask the rows (`domainstest.Old.Refusal`), and those that look after each write use `ReplayEach`.
- **Mended**: `TestReviewerApp` (395 took out the step that freed its port), `TestREADMERelease` (it hung), and a panic that hid the rest of `internal/server`.

### Shared packages changed

- `internal/projection`: `Write`, `Checked`, `Unchecked` instead of `Handler` and `On`; `DB.LastWrite`.
- `internal/seedfile`: a story goes on from its base's last number, not from its count of lines. A story that has writes of the twin's own in it can't be a delta yet: none has.
- `internal/engine/runners`: an `ON DELETE` that a test asks of every table.
- `internal/domains/domainstest`: `ReplayEach`, `Old.Refusal`.

### What was hard, and what I am least sure of

- **Hard**: a workflow run's next step depends on the plan, every job and other runs' groups. It became one pure function of a value read from the rows (`prdomain.RunNow`), with triggers on the tables that mark a run as changed, so that no write can forget to.
- **`owed` finds a write by its content**, as JSON. A write by hand that says exactly what is owed is taken for it.
- **Merge groups' runs**: the queue's system runs before `run_starts`, and an entry's state is mended as it is read (`groupWaits`). 405 and 406 should settle the order between them.
- **A write of several refs at once** looks at the other branches as they are half way through it (401).

### For the later cards

- **401**: refs and pushes are done. Left: several refs in one write, contents, branches, commit comments, releases.
- **402**: Apps' check runs are done, and don't depend on it for 405 or 406.
- **403**: `checkNewBase` is there for `pr_edited`.
- **405**: merges, auto-merge without a queue, and the head's deletion are done, and there is one gate. It needs nothing of 401 or 402. Left: the checks of protection and rulesets, and the queue.
- **406**: rows of runs that weren't started are there for `/_twin/actions`. `RunNow` is where environments go.
- **405 and 406**: the example worlds have no line of the twin's own left to take out.
- **How to split**: 399 first, as most of the others' webhook tests wait for its App checks, with 401 and 403. Then 398, 400 and 402, then 404, 405 and 406. Areas of one module meet only in `module.go` (a line each), and 403 with 405 in `check_merge.go`.
