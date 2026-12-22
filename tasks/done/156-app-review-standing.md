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

- [x] Tests compare visible reviews, `reviewDecision`, merge eligibility and actual merge attempts on equivalent worlds. No blanket assumption that bots always or never count.
- [x] Stale versus explicit dismissal, mixed human and bot reviews, and replay agree across surfaces. Document unresolved combinations and how to settle them.

## Outcome

An App's verdict now counts, shows without counting, or is refused, by one rule: its installation's `contents` now (`prdomain.Voter.Counts`). The projection's `reviewDecision`, the merge gate and what both APIs accept all ask it. [App writers](../../docs/app-writers.md#who-a-verdict-counts-for) has the tables. Every rule for a bot is **inferred**: GitHub's docs don't mention Apps here, and nothing is recorded.

- **Accepted.** With `contents:write`, any verdict on any base: it counts as a person's with write does. Without it, an approval where the base requires approvals: visible, not counted.
- **Refused by name, appending nothing.** Without `contents:write`: a request for changes, and an approval where none is required (a rule of zero is no rule here). Any verdict by a token narrowed below its installation, or by an App with `administration:write` and no `contents:write`. A dismissal under a review rule, still: nothing says who the policy admits of Apps.
- **Later changes.** Verdicts are judged as things are now, as people's are. A rule that comes after a verdict is no longer a gap: the same verdict is accepted under it. Where a change makes a verdict's effect unknown and the answer turns on it, `reviewDecision` alone is not implemented, and so is a person's merge if the rule's answer turns on it too. The merge state then reads `UNKNOWN`, because REST can't refuse one field.

Why refuse rather than serve the rule for people: a reduced grant would silently unblock a merge its App had blocked. It cost two decision values that are stored and never served, and no other read fails.

`TestAppVerdictCounts` plays each case with Apps and with people who stand as they do, and compares reviews, decision, merge states and a real merge, then replays with the tokens revoked. `TestAppVerdictLaterChanges` replaces `TestAppVerdictBeforeRule`. `TestDecideUnknown` checks the rule against every way unknown verdicts could count, and `TestBotVerdictsAgreeWithProjection` checks the gate against the projection after every change of installation. Breaking 13 key rules one at a time failed them each time.

A person's answers are unchanged. An App's merge, code owners, most-recent-push approval, dismissal restrictions and conversation resolution stay unmodelled.

For later cards: 158's `gate` can approve only where approvals are required, and that approval never counts; an approval that does, or a review that blocks, needs `mender`. 157 is unaffected.

New backlog idea: [what to capture](../backlog/app-verdict-captures.md) to settle the unknown cases. Agreement selection, sampling and skipping code is unchanged.

`mise run verify`, `mise run contracts` (51 of 51) and offline `mise run fidelity` (0 unexplained) passed.

### Review fixes

An independent review of 154 to 156 found these; all are closed.

- **Replay widened a narrowed token.** A token narrowed to nothing (`"permissions":{}`, `"repositories":[]` or `"repository_ids":[]`) lost that when the log was saved, and could do everything once reloaded. `TokenIssued` and `AppRegistered` now keep the empty value (`omitzero`). No other payload field had the fault: `TestPayloadsKeepEmptyValues` checks them all. A log saved before this has already lost it.
- **`checkReplay`** compares the events again, not their saved text, which hid this. A review without comments now holds none, as its saved event does. `TestAppNarrowedToNothing` tries a read, a comment and an approval, live and replayed.
- **`viewerCan*` in a list** still loses the nodes that aren't the App's: a decision, now [documented](../../docs/app-writers.md#who-wrote-it), with `viewerDidAuthor` as the way round it (`TestAppFindsItsOwn`).
- **Fewer server tests.** People play six of `TestAppVerdictCounts`' cases, not all 27, and ten verdict cases are replayed, not all. No case by an App was dropped.

`mise run verify`, `mise run contracts` (51 of 51) and offline `mise run fidelity` (0 unexplained) passed. Agreement selection, sampling and skipping are unchanged.
