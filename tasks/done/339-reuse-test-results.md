# 339: Tests that passed on this code aren't run again

Depends on: none

## Goal

`mise run verify` of code whose tests have passed, in any worktree on the machine, takes minutes less: only what a change can touch runs again.

## Context

Measured on 2026-12-27 with five agents at work on 8 cores (load average 30 to 40): most of the CPU is test binaries running, a few percent is compiling. A card's branch is verified in its own worktree, and the same code again when it lands on main. Go's test cache should give the second for nothing, but a worktree's path is in its binaries and perhaps in what the cache asks. What is known of the suite's time: [test time](../backlog/test-time-after-webhooks.md), [294](../done/294-shared-test-databases.md) and finding 13 of [the tech health review](../ideas/tech-health-2026-12-27.md).

## In scope

- What of `verify` and `check` is cached today, within one worktree and across two at the same commit, and why each package that isn't isn't (`GODEBUG=gocachetest=1`, `gocachehash=1`): paths in binaries (`-trimpath`), environment, files read outside the module or with new times, `-count`.
- Making it so where it is right. A result may be reused only if everything the test read is in its key: a test that reads a file, a program (`git`, `gh`, `npm`) or a variable the cache doesn't see is found, and named.
- Lint and the generators' checks, by the same question.
- Then the suite itself, by profile: the longest packages, and tests that say what another says. The same for GitHub's machines (`gate.yml`, `release.yml`), whose cache begins empty.

## Out of scope

- Fewer assertions, fewer seeds, or a cell skipped that verify compares today, unless the Outcome shows what else catches it. The mutation run (card [340](340-reuse-mutation-results.md)).

## Done when

- [x] A table: CPU seconds and wall time of `check` and `verify`, first run and second, in the same worktree and in a second one at the same commit, before and after.
- [x] A change to a file a test reads (a recording, a spec, a script, a story) makes that test run again in both worktrees, held by a test or a script.
- [x] A way to run everything afresh, which the release gate uses.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

`check` and `verify` run only the test packages that haven't passed with the same code, files and environment, in any checkout of the machine's user. A verified branch costs its landing seconds, if main hasn't moved. What has to run costs about a quarter less than it did. How it works, what is in the key and what it can't see: [tools and shipping](../../docs/tools-and-shipping.md#tests-that-passed-arent-run-again).

### The table

CPU is user + system seconds of the whole task, on 8 cores shared with three to five other agents (load average 10 to 30), one run each.

| Task | Where | Before: CPU | Wall | After: CPU | Wall | Test packages run after |
| --- | --- | --- | --- | --- | --- | --- |
| `check` | first run | 1,440 | 504 s | 1,211 | 404 s | 129 of 129 |
| `check` | again, same worktree | 147 | 114 s | 10 | 8 s | 0 |
| `check` | second worktree | about 820 (a) | not run | 10 | 10 s | 0 |
| `verify` | first run | 2,185 (b) | 806 s | 1,623 | 512 s | 129 of 129 |
| `verify` | again, same worktree | not run | not run | 25 | 20 s | 0 |
| `verify` | second worktree, its first | not run | not run | 43 | 40 s | 0 |

- The two sides aren't the same suite: "before" is of commit 31d83fcf with 122 packages (124 for `verify`), "after" has five more cards merged from main and 129. So the saving in a first run is understated.
- "Before" for `check` is `scripts/test.sh -short` alone; lint and format add about 10 CPU seconds.
- (a) Worked out and not run, to spare the machine: the 50 of 122 packages that Go can't share between worktrees took 858 of the 1,499 seconds of package time.
- (b) Run by the first version of the new command, which found nothing kept and changed nothing in what a test costs.

### What was cached before, and why not the rest

By `GODEBUG=gocachetest=1` and the logs in Go's cache, of `check`'s 122 packages:

- **Compiling was shared already**, by `-trimpath`. So was lint: `golangci-lint` takes 4 CPU seconds in a new worktree.
- **In the same worktree** all but three were reused: the three that open the root or `scripts/` itself, whose time had changed.
- **Across worktrees** 72 could be. 31 open a file of the module, which Go keys by its **absolute path** and its time (`computeTestInputsID`, Go 1.27.4), 35 ask for `TMPDIR` or `PWD`, which differ, and 16 do both. So setting times from content, the card's first idea, would have brought back nothing.
- **`check` after `verify`** shared nothing, as `-short` is in Go's key.

### Decisions

- **A key of our own** (`scripts/suite`). The other way was to show each worktree at one path, by a mount namespace, and set every file's time from its content: it works on Linux alone, makes git and mise look at every file again, and still can't let a `verify` serve a `check`.
- **The environment is made, not only noted**: a list of variables, an empty home, no git settings of the user's. What isn't in the key doesn't reach a test, its child processes included.
- **A pass without `-short` serves `check`.** Every use of `testing.Short` in the repository was read: each skips, or compares fewer cells. A test that did something else under it would break this.
- **The names in a directory are its content**, and `testinput.Files` opens each file. Otherwise a change to any file ran again every test that walks the repository. `TestEveryTestsPayloadsAreChecked` moved from `internal/github/rest` to the root's package for the same reason, its assertion as it was.
- **The generators stay as they were**: a new worktree's first `gen` is about 20 CPU seconds more than a second.
- **GitHub's machines**: the gate runs everything (`-fresh`), so nothing changes in the workflows; it gains what the suite did.

### How it is held

- `TestReuse`, on two checkouts of a small module: a recording, a script, a specification it reads, a new file beside that, an embedded story and Go code each run again exactly what reads them, in both checkouts, with the file's time put back. So do a variable and a program on `PATH`. `TestNotKept`: failures, and a test whose files are written to while it runs.
- By hand on the real suite with `-why`, a line added to each of 15 files: a recording runs `cmd/fidelity` and `internal/fidelity`, `specs/npm/npm.json` four packages of npm's, `scripts/gh-differential.sh` `cmd/github-twin`, a story those that embed it, `docs/rulesets.md` `scripts/capture/plans`.
- **What the key can't see was looked for, not only thought of.** `-audit` ran all 129 packages one at a time, in full, with every file's access time reset: 17,316 readings, of which none was of a file that isn't in the key. `TestAudit` shows that it finds one. `scripts/suite/children.txt` names each package that starts a process, and what that reads.

### The suite itself

User seconds of one package's binary alone, before and after:

| Package | Before | After | What |
| --- | --- | --- | --- |
| `internal/fidelity` | 456 | 96 | 59% was the log trying itself again for each event told ahead of the clock, at the end of every replay. They are now told as the clock reaches them, so the projection takes them too, which it didn't before. The report is the same, line for line |
| `internal/server` | 229 | 167 | A route table and a field list made for each twin, now shared; a check of a payload's exceptions in the cheaper order; twins closed before the next is made. The live heap at its largest went from 3.3 to 1.3 GB |
| `internal/github/rest` | 71 | 56 | Garbage collected late (`GOGC=400`, up to 2.5 GB): of these three rows, the only change here |
| `internal/eventlog/prdomain` | 20 | 15 | The same |
| `internal/github/agreement` | 63 | 53 | The same |

What is left is in [test time](../backlog/test-time-after-webhooks.md#what-is-left-after-card-339). No assertion, seed or cell was taken out. Peak memory of `internal/github/agreement/shards/checks` rose from 1.9 to 2.6 GB.

**The agreement suite**: nothing it selects, samples or skips changed. Its twins share the two tables above.

### For later cards

- **340**: `go list -test -deps -export -overlay` gives the build IDs of a mutant's test binaries without linking or running, which is `testPackage.code` here: a mutant whose IDs are a kept run's has its result. `scripts/mutants` calls `go test` itself, so it neither uses these results nor has the late garbage collection; its cells are files a result here doesn't keep.
- A test that needs a new variable adds it to `scripts/suite/environ.go`; one that starts a process, a line in `children.txt`.
- A flaky test that passed once is a pass until its key changes, as with Go's cache. To look for one: `scripts/test.sh -fresh <package>`.

### Least sure of

- macOS: nothing here was run on it. The audit is for Linux only.
- Libraries of programs outside Nix's store aren't in the key (`/usr/bin/shasum` is Perl's, and docker is the machine's).
- Two changes of a file within one tick of the file system's clock, of the same size, while its test runs, would be missed.

`mise run verify` passes; the replay reads `total  96.3%  (5258 steps, 562699 values, 20959 diverged, 0 unexplained)`, and no recording changed.
