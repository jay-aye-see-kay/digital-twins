# Capture GitHub Actions

Needs test org: yes, with **alpha** and its `workflow` scope, in a repository of its own with Actions on. No admin, but for the webhooks, which take someone who can make one. The questions are [A1 to A26](../../docs/actions.md#open-questions); [card 147's sitting C](../ready/147-capture-checks.md) has A1 to A4. [What public repositories show](../../docs/public-ci.md) answers some already, and isn't a recording.

A workflow of small jobs that sleep, on `workflow_dispatch`, read every few seconds over REST (`runs/{id}`, `runs/{id}/jobs`, `check-suites/{id}`, `commits/{ref}/check-runs`) and GraphQL (the suite and the rollup), whole answers kept:

1. **Status**: more jobs than run at once (`max-parallel: 1`), and a chain of three. What the run and its suite read with a job in progress beside a queued one, and between two jobs. (A22, A6, A20)
2. **Conclusions**: `continue-on-error` on a job that fails, with one that needs it; `timeout-minutes: 1` on one that sleeps longer; one job cancelled alone, if anything can; `if: always()`, `failure()` and `!cancelled()` after a failure, a skip and a cancelled job, and a job that needs one of those. (A2)
3. **Names**: two jobs of one name, one failing, with that name required on a branch (which takes an admin); a skipped matrix. (A10, A21)
4. **Identity**: a hosted runner's ID, name and group; `started_at` of a queued job; `path`; node IDs; the App's `client_id`. (A8, A13, A15, A17)
5. **Cancelling**: a run whose first job sleeps, with jobs waiting on it that have no `if:`, `always()`, `failure()`, `!cancelled()`, a condition on the event that is false, a matrix, and one that calls a reusable workflow, and, beside them, a job that has failed with one on `failure()` running for it and one still waiting on it and the first, cancelled twice and then by force: whether those two go on, which are `cancelled` and which `skipped`, when each is made, whether the run's `updated_at` moves with the request, and the 409 of a run that is over. (A6, A14, A16)
6. **Deleting and turning off**: a run deleted while it goes on, and one that is over with its name required on a branch: the answers, its check runs and suite after, the rollup, the next run's number. A workflow disabled twice, enabled when it is active, pushed to while off: the answers, its `updated_at`. (A11)
7. **Webhooks**: the deliveries of 1 and 2 to an App and to a repository's own webhook, whole, with their senders, order and times: of a skipped job and a skipped matrix, of a run with one job running beside a queued one, of a re-run, and of a run for a pull request from a private fork. (A5 to A7, A12, A23 to A25)

`go run ./cmd/scope queries 9` can't write the GraphQL reads yet: `internal/scope/queries_checks.go` needs the paths to milestone 9's types first.
