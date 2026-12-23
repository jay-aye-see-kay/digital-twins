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

- [x] Tests for `pinChecks`: no run, one App, two Apps, a run older than 7 days, a commit status of the same name; and for each operation's bodies, the bare array included.
- [x] Workflow test `TestConsumerRequiresItsOwnCheck` in `internal/server` (an App reports `gate`; an admin adds `gate` to the contexts; another App's `gate` doesn't satisfy it; the first App's does), registered in `cmd/contracts`.
- [x] Docs: [reading and writing rules](../../docs/domain-branch-protection.md#reading-and-writing-rules), the part on `checks` and `contexts`; the build state.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

**Built.** A branch's required status checks are read and changed on their own over REST, in both versions, and a check required without an App is pinned to the App that ran it. Everything is believed: no recording has any of it.

- **Pinning**: `prproj.Reader.PinChecks` ([read_protection.go](../../internal/projection/prproj/read_protection.go)) is the one place, in the projection's reader so that GraphQL can call it too. It replaces `AppReported`. `pinChecks` in [service_protection_write.go](../../internal/github/rest/service_protection_write.go) answers `ErrPinUnsettled` as the named 501, and replaces `checkApp`. `checksFrom` now changes a part, as `reviewsFrom` does, so `PUT` and `PATCH` share it.
- **The seven operations**: [service_protection_checks.go](../../internal/github/rest/service_protection_checks.go), rows at the end of `pulls.txt`. The contexts bodies are read by hand (`anyBodies` in `trim.go`), and the part is written by `requiredChecksObj` past the encoder (`anyResponses`).
- **Re-gating** needed nothing: these writes are `branch_protection_rule_edited`, which already triggers it. The workflow test goes `clean`, `blocked`, `clean` as a context is removed and added. No new event type.
- **Tests**: `TestPinChecks`; `TestContextsWrites`, `TestContextsRefused`, `TestChecksPart`, `TestChecksPartBodies`; `TestConsumerRequiresItsOwnCheck`, registered as a contract.

**Decisions**, in [reading and writing rules](../../docs/domain-branch-protection.md#reading-and-writing-rules), all believed:

- **A name an App has only posted a commit status of is refused by name**, though the card reads the runs alone. GitHub's words are "if it was not set by a GitHub App", and such a status was. A status by a second App counts as a second App. A person's status changes nothing.
- Two Apps are refused however old one's run is, and "within 7 days" goes by when the run was created, 7 days to the second included.
- **`PUT …/contexts` pins every name afresh**, as the card and the doc have it. So a name that was pinned by hand to an App that never ran it becomes any source's. `POST` keeps what is there.
- Removing a context that isn't required is refused by name: new question B25. An empty list leaves the part on.
- A contexts body of the wrong shape is a 422 in guessed words. GitHub's words for a choice of shapes, captured for labels, are longer.

**Existing tests changed:**

- `TestProtectionRequiredChecks`: a name the CI App ran expected the 501 and now expects that App's ID, which is what this card is for. A name it only posted a status of still expects the 501, with new words.
- `protectionCalls` lists the seven operations too, so who may, the plan, the answers that aren't a rule and wildcards are tested for all thirteen. No expectation for the first six changed.

**Fidelity** is unchanged: 95.8% of 562,809 values, 23,694 diverged, 0 unexplained. No declaration, recording or fixture changed.

**Agreement suite.** `TestProtectionRESTWritesReadBackAcrossAPIs` makes five more writes, and compares the checks part and its contexts with the whole after each. Two more lines in `gitRESTUnmatched`, for the two reads only that test compares. No entity, sample or skip changed.

**Found to be wrong**: `docs/domain-checks.md` said rules are seeded only. Corrected.

**For later cards:**

- [172](../ready/172-app-gate-protection.md): an App that is to be pinned must have run its check in the repository before the admin adds it, within 7 days. Added before, it is any source's until a `PUT` or `PATCH` names it again, or gives `app_id`. `app_review_gate_workflow_test.go` still says branch protection isn't served.
- [177](../ready/177-graphql-protection-mutations.md): call `PinChecks` for a check without an `appId`, and answer `ErrPinUnsettled` as `NOT_IMPLEMENTED`; its text names the check and says why.
- [175](../ready/175-push-restriction-lists.md): `contextsFrom` reads the same two body shapes the `teams`, `users` and `apps` lists take, and `writeContexts` is the shape of their add, set and remove.
- [164](164-scope-branch-protection.md) and [167](167-rest-branch-protection.md) link this card in `ready/`.
- [The capture list](../backlog/capture-branch-protection.md) has the bot's status and B25 now.
