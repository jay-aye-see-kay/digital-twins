# 317: Actions: a runner end to end, and logs

Depends on: 304, 305, 308

## Goal and scope

Handed in through the control plane, kept as blobs; the five operations with links that expire; `enable_debug_logging`.

With it, card 5 of the list: a small program in a test that hears `workflow_job` `queued`, takes the jobs with its labels, and reports steps and outcomes, here with their logs; a pull request with required checks merges on them. Links expire as the registries' do.

## Context

Card 15 of [Actions cards](../backlog/actions-cards.md); the design is [GitHub Actions](../../docs/actions.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [x] A runner hands in a job's log in the report it makes anyway, in one call: as text, or as a blob named by its digest; for each step, or for the whole job. A log told in a seed, at `/_twin/events` and after a load of the saved log is the same bytes.
- [x] A job's and a step's log as text, and a run's and an attempt's as an archive, each through a 302 to a link that needs no credential, is refused a minute later on the twin's clock, and can't be altered. The test follows links with nothing outside the twin within reach.
- [x] Each of these has an answer that is documented or labelled: who may read (the page read again), a job in progress, one that was skipped or never had a runner, a deleted log, one past its 90 days, and a job whose runner told no log, which is refused by name and never empty.
- [x] The archive has GitHub's files and folders, as `gh` looks for them: a table test has odd, long and clashing names. Its bytes are the same each time, and after a replay.
- [x] A log of 1 GiB is read, stamped and archived in bounded memory, and the twin answers others meanwhile.
- [x] `gh run view --log` and `--log-failed`, for a run and a job, print each line under its job and step.
- [x] A program that knows only GitHub's API, its webhooks and the control plane hears `workflow_job` `queued`, takes the jobs with its labels, and reports steps, outcomes and logs. A pull request with a required check merges on them.
- [x] `enable_debug_logging`: the design says what a run read shows of it.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**Built.** The four downloads and `delete-workflow-run-logs`, in both versions. A runner tells a log in the report it makes anyway (`check_run_updated`), and whoever has a link reads it with the twin free. The rules and how sure each is: [logs](../../docs/actions.md#logs). In code: `joblog` (whether there is a log, its lines, the archive, the links), `events_actions_log.go`, `actions_logs.go` in `prproj`, `internal/server/logs.go`. Contracts: "Read why a run failed from its logs", "Run a pull request's required check" and "Read logs with gh".

**Decisions**

- **How a log is told**: `log` in each step, or one beside them, and never both. It is a text, or a blob's digest once it is over 64 KiB, as card 316 has it for Buildkite. A small log takes one call, a large one a `PUT` before it.
- **A runner that tells none gets a refusal by name**, never an empty log and never a 404: each would say something false of GitHub. One job without a log refuses its run's archive, as a gap there is seen by nobody. So telling some steps and not others is refused as the job ends.
- **Lines**: a log that has the runner's times is served to the byte; any other gets its step's start on each line, so that a harness can hand in plain output and a consumer still parses it. `::group::` isn't turned into `##[group]`, which is a runner's work.
- **Who may read**: the pages disagree on a caller without a credential for a public repository. The 403 is the page on logs read literally; its words are from memory (A36).
- **After 90 days a log is gone** (documented). The base world's are, on a twin whose clock is started a year later.
- **`system.txt` is left out**, which a page documents, and a header on the download names it.
- **The base world's jobs have logs** now. No ID moved.

**Pages.** Read again: the five operations, "Using workflow run logs", "Enabling debug logging", "Viewing job condition expression logs", the workflow commands, the runners' hosts, the retention. The description has an example of the link that the design hadn't used, and one operation nobody had listed: a step's log alone.

**Nothing saved stops loading**, so `v0.0.9.md` has no new entry.

**Assertions changed.** None of an answer. `gh_runs_test.go` and the tables of the agreement suite have more rows, REST's test fixture gives links, and the contracts of two backends no longer say "Not logs".

**The agreement suite**: nothing it selects, samples or skips changed. The four reads are listed as unmatched, since GraphQL has no logs; one write test and one bump case do more. No mutants were run.

**What 313 has to change when the two are merged**, or this has to: only the first would fail to compile or conflict.

- `events_actions.go`, `events_check.go`, `bump_test.go`, `capture-actions.md` and generated files conflict, each side adding its own.
- `copyJob` has to copy the job's rows of `job_logs` and `job_logs_deleted`, beside its runner and steps, so that a copy's own ID reads the log of the job it copies (believed). Following `copy_of` in `Reader.JobLog` would do too.
- `Reader.RunLogs` finds an attempt by `workflow_runs.run_attempt`, which will be the latest's, and takes every job of the suite. It has to ask `workflow_attempts`, that attempt's state, and its jobs that aren't copies: "the archive only includes the jobs that were re-run" (documented). A test of two attempts' archives should come with it.
- `enable_debug_logging: true` is refused in `service.rerun`, for want of logs. It can be taken then. No read shows it (documented by the schemas), so the event has to say it for a harness to know.
- `gh run view --log --attempt` needs 313's read of an attempt.

**For later cards**

- **Runner rules** (311) for Actions: an outcome wants `log` or the steps with theirs, as here. A rule that gives none leaves its jobs' logs refused by name.
- **Card 316's joblog**: its `Reader` joins a log's parts and forgets where one ends. Here each part has a time of its own for its lines, one mark at most and a line's end between two, so it didn't fit, and wasn't copied. Two things are the same in both and should move once both are merged: how an event tells a text or a blob, which is `blob.Content` now and can replace `builddomain.Content`; and the signed link that ends (`joblog.Links`, `buildkite/links`), to the engine, and its reader beside them if a third use comes.
- **Artifacts**: the links, and `logDownloads`' way of answering without the twin, are what they need.
- **Backlog**: [checks, runs and statuses are deleted after 90 days too](../backlog/checks-retention.md), say the same pages, since October.

**Checked.** `mise run verify` exit 0, `mise run contracts` exit 0, 221 of 221. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained), as before; no recording changed. A log of 1 GiB read as text and in an archive allocates under 4 MiB in the twin and its client together.

**Least sure**: what the logs answer for a job that goes on, a skipped one and a deleted log (all 404); the 403 without a credential; whether a file's name loses more than `/` and `:`.

**After a review**

- A report that ends a job with a step still queued beside logs, or that leaves out or skips a step whose log was told, is refused by name. The first left a log that was a 501 for good, the second dropped a text without a word. A cancel, the clock's or a runner's with no steps, still skips what is queued.
- A run past its 90 days none of whose jobs ran is a 410, not a 501. Deleted logs are a 404 however old, and so is a job that never ran.
- A signature is compared as its text: another last character could decode to the same bytes. The registries' tickets had it too, and are put right.
- Names in the archive keep `*`, `?` and the like, where gh finds them.
