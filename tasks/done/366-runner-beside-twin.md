# 366: A runner beside the twin

Depends on: 364, 365

## Goal

A program started once beside a twin takes each queued job, really runs its steps on its machine with the job's token, and reports them, so that a run goes to its end with nothing told by hand.

## Context

[Who runs a job's steps](../../docs/actions-runner.md) decided on it. The twin [hands a job](../../docs/actions.md#handing-a-job-to-a-runner) its file and contexts (365).

## In scope

- `cmd/github-runner` and `internal/jobrunner`: finding work without polling, `run:` steps with GitHub's shells, variables, environment files, `if`, `env`, `continue-on-error`, outputs, logs; its own checkout for `actions/checkout`.
- Everything else of a step refused by name, in the job's log.
- The doc: what it runs, asks of the twin and refuses.

## Out of scope

- Releases and the example of one (367). Actions fetched from the twin: composite and node (backlog).

## Done when

- [x] A pushed tag's jobs run to their end by the runner alone, a job reading another's outputs.
- [x] An action it doesn't run, and a secret that isn't there, fail the step by name.
- [x] A job for other labels is left queued.

## Outcome

`github-runner` (`cmd/github-runner`, on `internal/jobrunner`) takes the twin's queued jobs that ask for its labels and really runs their steps: [what it runs, asks of the twin and refuses](../../docs/actions-runner.md#the-runner).

- **A command, and not `examples/runner`** as 364 said: an example may import nothing of `internal/`, and the runner uses the twin's expressions (`workflowplan.Scope`) so that there is one copy of GitHub's rules. It speaks to the twin over HTTP alone. 364's note is corrected.
- **A step knows the twin as `github.localhost`** through its HTTP proxy, so git, curl and gh reach it by a name, as they reach github.com, and gh finds the repository by the checkout's remote with no flag.
- **The one stand-in** is the checkout for `actions/checkout`; any other action, an unknown secret or variable, `hashFiles`, containers and the other shells fail the step by name.
- **Believed or remembered**, and labelled so in the doc: the names of the steps that GitHub's runner adds, a step's default name, and the words of a log.
- **Not done**: reporting steps while a job runs; noticing a cancel in the middle of a step; `Post` steps; `::add-mask::`. Each is in the doc under what differs.
- `scripts/suite/children.txt` has the package, which starts processes.
- **Backlog**: `runner-fetched-actions.md` (composite and node actions fetched from the twin), `runner-live-steps.md`.
- The agreement suite selects what it did.
