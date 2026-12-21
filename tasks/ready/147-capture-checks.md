# 147: Capture checks and statuses

Depends on: 141, 146

Needs test org: yes. alpha and bravo write; charlie, the reader App and anonymous read or are refused. No calls as admin (flagged), no new account, no writer App.

## Goal

Recordings that settle milestone 5's believed rules where the current test org can, replayed by `mise run fidelity`, and a named list of what waits for the writer App or admin.

## Context

No capture holds a checks exchange ([checks domain](../../docs/domain-checks.md#how-to-read-this), its open questions C1 to C11). Check runs and suites can only be written by an App with `checks:write`: the reader App has read only, and the writer App can't be installed. GitHub Actions is an App that writes them, and the test org has Actions on with no workflows, so a workflow alpha pushes to `sandbox-a` makes real suites and runs (card 146 models it). Follow [raw captures](../../docs/raw-captures.md) and card 131's runbook style: few sittings, read-only probes first, one throwaway branch.

## In scope

- **Sitting A, read-only:** the commit status and check reads of existing commits with nothing reported (C3), both API versions; `scope queries 5`'s field-by-field reads. `cmd/scope queries` prints "no read reaches" most milestone 5 types today: give `internal/scope/queries.go` roots for them (`Commit.statusCheckRollup`, `Commit.checkSuites`, `Ref.branchProtectionRule`).
- **Sitting B, statuses:** alpha posts pending, success, failure and error on two contexts of a `sandbox-a` pull request's head and reads the list, the combined status, the rollup, counts and `mergeStateStatus` after each (C5, C9: the pull request's `updatedAt`, C10 orders, same-second ties); bravo supersedes one; charlie and the reader App are refused; an unknown and an abbreviated SHA (C8).
- **Sitting C, Actions:** alpha's token needs the `workflow` scope (refresh it by hand, Jack). A workflow on `pull_request` with a passing job, a failing one that writes an `::error` annotation, a skipped one, and one re-run: read the suites and runs over REST and GraphQL, the annotations, `workflowRun`, steps, and the suite's conclusion (C1, C4, C11).
- **Card 139's believed status rules** ([checks](../../docs/checks.md#commit-statuses-card-139), its capture list): the three bodies field by field, their accepted scopes, a read-only user's refusal on a public repository (a named 501 now), the 1001st status's error, a branch name or abbreviated SHA in `POST /statuses/{sha}`, `Link` on the combined status, the `SC_` and `S_` prefixes, `StatusContext.avatarUrl`'s default size.
- **Refusals:** `POST /check-runs` and `/check-suites` with alpha's token and with the reader App's (the messages), `createCheckRun` likewise.
- Re-record gh's differential (`pr view`, `pr checks`, `pr status`) against the lab pull request.
- **Waits, listed in [test org](../../docs/test-org.md)'s runbook:** an App's own runs and their updates, preferences, rerequests by an App, required checks and the merge gate (C2, C6, C7), all needing the writer App or admin's branch protection: sitting D with milestone 4's, and [github-app-auth](../backlog/github-app-auth.md)'s narrower App.

## Done when

- [ ] The scripts in `scripts/capture/` and their captures committed; recordings replayed with `Milestone: 5`; every contradicted believed rule fixed or carded.
- [ ] domain-checks.md's open questions marked settled or still open with the sitting that settles them.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained.

## Progress

The [runbook](../../docs/test-org.md#runbook-milestone-5s-captures) and scripts for A–C are prepared, including schema-validated field queries, the checks-only CLI differential and separate Actions driver traffic. Loopback dry runs exercise fixture setup, requests and cleanup, **not** GitHub scheduling or evidence. Include both `status:failure` and `-status:failure` on an error-only head in B.

Live capture and replay are outstanding. Jack coordinates lab access, alpha's workflow scope and the later writer App and admin sittings. No live writes or recordings were made in this batch.
