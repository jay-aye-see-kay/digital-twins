# 156: Model when bot reviews affect mergeability

Depends on: 155

## Goal

Separate a submitted bot review from whether it satisfies a required review or blocks a merge.

## Context

Start at P21 in [PR rules](../../docs/domain-pull-requests.md), `prdomain/standing.go`, `prdomain/merge.go`, the projection and [145](../done/145-checks-merge-gate.md). There is anecdotal evidence that some App approvals count, not a general rule.

No test org needed. Follow the [App writer evidence boundaries](../backlog/app-writer-live-evidence.md); use synthetic fixtures, not private data. Keep documented or inferred rules distinct from recordings.

## In scope

- Compare `pull_requests:write` with contents read versus write, human controls, repeat reviews from one bot, two Apps, dismissal and changes requested. Exercise pushes with stale dismissal on and off, and independent required checks.
- Use a common eligibility rule for projected review decisions and merge attempts. Distinguish current installation grants from the submitting token. Document what evidence justifies each supported case and keep ungrounded outcomes explicitly unsupported before mutation.

## Out of scope

New protection configuration APIs, bypass, auto-merge and merge queues.

## Done when

- [ ] Tests compare visible reviews, `reviewDecision`, merge eligibility and actual merge attempts on equivalent worlds. No blanket assumption that bots always or never count.
- [ ] Stale versus explicit dismissal, mixed human and bot reviews, and replay agree across surfaces. Document unresolved combinations and how to settle them.
