# 158: Exercise an automated review gate without an overlay

Depends on: 154, 156, 157

## Goal

Prove the supported App workflow through the public server using synthetic fixtures, and publish exactly what remains unsupported.

## Context

Register the example in [offline contracts](../../docs/contracts.md). Use the workflow, not any private consumer implementation, data or policy.

No test org needed. Follow the [App writer evidence boundaries](../backlog/app-writer-live-evidence.md); use synthetic fixtures, not private data. Keep documented or inferred rules distinct from recordings.

## In scope

- Obtain an installation token, read a human PR and diff, create a check, maintain one marker comment, submit a review and complete the check. Read back across APIs with a fresh token. Push a new commit, update the marker, revisit the approval and create a new check for the new SHA.
- Exercise a base retarget without a head change, a blocking thread and resolution, and member versus outsider controls. Test refusal paths separately. Keep consumer decisions in the test driver, never in the twin. Unsupported transitions must have explicit negative assertions, not fake success or skipped tests.
- Update `docs/app-writers.md`, contract coverage, milestone progress and any remaining capture questions. Report supported steps separately from live evidence and changes to agreement sampling.

## Out of scope

Auto-merge, webhooks, cloud emulation, external services or copying a commercial test harness.

## Done when

- [x] `mise run contracts`, `mise run fidelity` and `mise run verify` pass offline; the contract uses public interfaces, no overlay or direct projection edits.
- [x] A fresh checkout explains how to run the example, required grants, supported paths, known refusals and evidence level. No claim of live verification or milestone MET from offline passes.

## Outcome

`TestAppReviewGate` ([app_review_gate_workflow_test.go](../../internal/server/app_review_gate_workflow_test.go)) plays a review gate from its first read of alice's pull request to bob's merge, in ten steps on one world. `TestAppReviewGateRefusals` asks for what it can't do. Both are registered in the [offline contracts](../../docs/contracts.md), a subtest each: 71 examples, 20 of them new. No defect was found in the twin, and none of its code changed.

**Supported, offline.** JWT to token; reading the pull request, files and diff; a check run started, completed and left on its commit by a push; one marker comment kept; a `COMMENT` review with an inline comment; approvals, `gate`'s not counted and `mender`'s counted; both dismissed by a real `git push`; a blocking thread, answered and resolved; a new base and back; a person's merge, refused until the approval and the check are there. All of it reads the same over both REST versions and GraphQL, to fresh tokens, a member and a replay, and an outsider finds nothing.

**Refused, nothing appended.** A new base under a standing approval with a stale-dismissal rule (a person's); a new base, a merge or auto-merge by an App; a request for changes or a dismissal without `contents:write`; a dismissal under a review rule; resolving without `contents:write`, or another's thread; another App's check run. And one read: `statusCheckRollup` without `statuses:read`.

**Live evidence: none.** Every App rule is still believed or inferred, and no milestone's status changed.

- **The control plane** sets the two branch rules (branch protection isn't served) and lets two hours pass. Nothing else in the workflow uses it.
- **It can fail.** Breaking the marker's ownership, the check's commit, what `gate`'s approval counts for, thread ownership and the base change rule, one at a time, each failed the contracts. The steps share a world, so those after a failed one are reported missing.
- **[App writers](../../docs/app-writers.md)** now says how things work: the example first, how to run it from Go or by hand, then grants, answers and refusals. The plan for each card is gone. Its [open questions](../../docs/app-writers.md#open-questions) each name the note with the steps to capture; the five that had none are in a new one, [what is left to ask](../backlog/app-remaining-captures.md).
- **Time.** The `internal/server` tests took 73 and 78 s without these two tests and 75 and 79 s with them, run alternately.

Agreement selection, sampling and skipping are unchanged.

**Review fixes** (before v0.0.5):

- A bot among `participants` answers again as in v0.0.4, through `edges` as through `nodes`: `botAsUser`, and the App's avatar, are for a thread's `resolvedBy` alone.
- Deleting a thread's first comment under another actor's hidden pending reply is the named "not implemented" a visible reply gets, on both APIs, for people too. It was a false permission error.
- `TestAppReviewGateRefusals` tries another App's check run over GraphQL too.
- The by-hand recipe builds the binary, so it can be stopped.
- [Upgrading to v0.0.5](../../docs/releases/v0.0.5.md) says how to repair a seed that card 152's rule refuses, and the release workflow puts it above the generated notes.
- New backlog notes: [a bot among participants](../backlog/bot-participants.md), [deleting above a hidden reply](../backlog/hidden-reply-deletion.md).

`mise run verify`, `mise run contracts` (71 of 71) and offline `mise run fidelity` (0 unexplained) passed.
