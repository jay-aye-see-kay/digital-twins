# 317: Actions: a runner end to end, and logs

Depends on: 304, 305, 308

## Goal and scope

Handed in through the control plane, kept as blobs; the five operations with links that expire; `enable_debug_logging`.

With it, card 5 of the list: a small program in a test that hears `workflow_job` `queued`, takes the jobs with its labels, and reports steps and outcomes, here with their logs; a pull request with required checks merges on them. Links expire as the registries' do.

## Context

Card 15 of [Actions cards](../backlog/actions-cards.md); the design is [GitHub Actions](../../docs/actions.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] A runner hands in a job's log in the report it makes anyway, in one call: as text, or as a blob named by its digest; for each step, or for the whole job. A log told in a seed, at `/_twin/events` and after a load of the saved log is the same bytes.
- [ ] A job's and a step's log as text, and a run's and an attempt's as an archive, each through a 302 to a link that needs no credential, is refused a minute later on the twin's clock, and can't be altered. The test follows links with nothing outside the twin within reach.
- [ ] Each of these has an answer that is documented or labelled: who may read (the page read again), a job in progress, one that was skipped or never had a runner, a deleted log, one past its 90 days, and a job whose runner told no log, which is refused by name and never empty.
- [ ] The archive has GitHub's files and folders, as `gh` looks for them: a table test has odd, long and clashing names. Its bytes are the same each time, and after a replay.
- [ ] A log of 1 GiB is read, stamped and archived in bounded memory, and the twin answers others meanwhile.
- [ ] `gh run view --log` and `--log-failed`, for a run, a job and an attempt, print each line under its job and step.
- [ ] A program that knows only GitHub's API, its webhooks and the control plane hears `workflow_job` `queued`, takes the jobs with its labels, and reports steps, outcomes and logs. A pull request with a required check merges on them.
- [ ] `enable_debug_logging`: the design says what a run read shows of it.
- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
