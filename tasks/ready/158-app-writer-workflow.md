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

- [ ] `mise run contracts`, `mise run fidelity` and `mise run verify` pass offline; the contract uses public interfaces, no overlay or direct projection edits.
- [ ] A fresh checkout explains how to run the example, required grants, supported paths, known refusals and evidence level. No claim of live verification or milestone MET from offline passes.
