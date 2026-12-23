# 168: REST required checks, and the App they are pinned to

Depends on: 167

In parallel with: 170 (this is REST and a read of check runs; that is the domain's gate). Both touch `cmd/contracts`.

## Goal

A branch's required status checks are read and changed on their own over REST, and a check required without naming an App is pinned to the App that reports it, as GitHub does.

## Context

[`checks` and `contexts`](../../docs/domain-branch-protection.md#reading-and-writing-rules): the pinning rule and its refusals (B22), and the bodies `contexts` takes. The seven operations: `repos/get-status-checks-protection`, `update-status-check-protection` (`PATCH`), `remove-status-check-protection`, and `get-all-`, `add-`, `set-` and `remove-status-check-contexts`. An App reviewer hits this first: its own check `gate`, required before its first run (any source) or after it (that App only).

## In scope

- `pinChecks` in one place: given names, the repository's check runs of each (across commits, by the clock's now) settle the App; used by `PUT …/protection`, `PATCH …/required_status_checks` and the contexts writes, and later by GraphQL (177). It lifts 167's refusal. The event records the result, never "omitted".
- The seven operations with their rows, both versions. `checks` in an answer carries `app_id`, null for any source; `contexts` is the names; `contexts_url` and `url` as the spec has them. `DELETE …/contexts` answers 200 with what is left; adding one already there keeps its place and its App.
- A branch protected without required checks: 404 on every read and write of the part; removing the part leaves the rule.
- Adding or removing re-gates open pull requests in the tick (166's trigger).

## Out of scope

The past-week rule for the settings page. Reports from an unexpected App (`Required status check "x" was not set by the expected GitHub App.`): the twin says "is expected", and the doc says so.

## Done when

- [ ] Tests for `pinChecks`: no run, one App, two Apps, a run older than 7 days, a commit status of the same name; and for each operation's bodies, the bare array included.
- [ ] Workflow test `TestConsumerRequiresItsOwnCheck` in `internal/server` (an App reports `gate`; an admin adds `gate` to the contexts; another App's `gate` doesn't satisfy it; the first App's does), registered in `cmd/contracts`.
- [ ] Docs: [reading and writing rules](../../docs/domain-branch-protection.md#reading-and-writing-rules), the part on `checks` and `contexts`; the build state.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
