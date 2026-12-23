# 120: Merge a pull request over REST

Depends on: none

## Goal

`PUT /repos/{o}/{r}/pulls/{n}/merge` (`pulls/merge`) merges through the domain's existing merge command, with GitHub's captured success body and refusals.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)). Since 2026-12-17 the approach is pragmatic ([contracts](../../docs/contracts.md), [milestones: evidence and readiness](../milestones.md#evidence-and-readiness)): implement from GitHub's pinned specs and docs plus existing captures, label unobserved rules **believed**, refuse unsupported cases with a named 501 / `NOT_IMPLEMENTED` before appending anything, and leave concrete capture tasks in `backlog/`. No live GitHub calls. Follow the pattern of the Dec 17 REST write cards in `done/` (e.g. [rest-create-review](../done/rest-create-review.md), [rest-create-reply-for-review-comment](../done/rest-create-reply-for-review-comment.md)): command handler, metadata lists, tests (handler, refusals, spec, contract against captures where they exist, agreement, an HTTP client workflow), registered offline contracts, docs.

Backlog [merge-endpoint](../backlog/merge-endpoint.md) has the details: card 031 made the merge a domain command with GitHub's refusals in order (`prdomain.PRMerged`, `prdomain.MergeRefusal`), captured in merge-gate; the success body is captured. Merge methods (merge, squash, rebase) and the repository's allowed-method settings: see backlog [merge-method-settings](../backlog/merge-method-settings.md) and [merge-oracle-against-git](../ready/245-merge-oracle-against-git.md); the resulting commits must be real git objects so clones agree with the API.

## In scope

- `pulls/merge` with `commit_title`, `commit_message`, `sha`, `merge_method`; the merged state, merge commit, base ref move and derived fields read back over REST, GraphQL and git.
- Already merged, viewer without write, archived repository, and the replay of merge-gate's recorded merges where they exist.

## Out of scope

`merge-async`, `update-branch` (card 121), GraphQL `mergePullRequest` (card 124), auto-merge, merge queue.

## Done when

- [x] `pulls/merge` implemented, tested, registered as an offline contract, documented in rest-pull-requests.md; fidelity 0 unexplained; milestone 4 row updated.

## Outcome

Implemented in `internal/github/rest/service_pr_merge.go` ([REST pull requests: writes](../../docs/rest-pull-requests.md#writes)) as a command handler on the domain's `pr_merged` (card 031): `writeGate`, the pull request (404), the archived 403, then named 501s for what no capture shows (a caller without write, a closed pull request, a draft, merging a merged one again with a `sha` or `merge_method`). A merged pull request merged again with nothing else answers the first merge's 200 and appends nothing (merge-ok 034). Otherwise one `pr_merged` with `merge_method` (default `merge`), `sha`, `commit_title` and `commit_message`; the domain's refusals answer as `prdomain.MergeRefusal` says (422 bad method, 409 head modified, 405 conflicts, 405 the review rule with the protected-branches docs URL, all captured in merge-gate), the rest a named 501. The 200 is `{sha, merged, message}` from the projection. `prproj.Reader.RequiredApprovals` reads the base branch's rule for the 405's wording.

Metadata: `operations.txt`, `accepted_scopes.txt` (`""`, captured), `accepted_permissions.txt` (`contents=write`, believed), `botWrites` (unmodelled), `fields.txt` (`pull-request-merge-result`), the write gate's enum message for `merge_method`, generated ogen code and routes.

Fidelity: `WriteEffects` claims `pr_merged` for `pulls/merge`. GitHub signs its merge commits, so the lab's SHAs are the twin's, and later lab acts name them; the SHA depends on the second, so the lab's four merges (merge-ok #3 to #5, pr-bumps' squash) moved a second later, to the responses' `Date`s where the replay sends the PUTs. `testdata/unsupported.txt` lost merge-gate 37, 39, 41, 43, 109, 117, 119 and 152, merge-ok 21, 34, 46 and 64 and pr-bumps 388. No recording or declaration changed. Offline `mise run fidelity`: total 95.7% (24,271 → 24,174 diverged values), writes 97.8% → 97.9%, `merge-gate` 98.4% → 98.6%, `merge-ok` 96.5% → 97.1%, `pr-bumps` 98.9% (525 → 514), 0 unexplained; whole requests exact 4,034 → 4,047; the `not implemented: pulls/merge` root cause (97 values) is gone.

Tests: `TestPullRequestMerge` (the event, the 200, pulls/get for several viewers, check-if-merged, main's ref and the merge commit's message and parents, merging again), `TestPullRequestMergeByAdmin` (bypassing the rule, a one-parent squash), `TestPullRequestMergeRefusals` (401, 404s, 405, 409, 422, the 501s, archived; nothing appended), `TestPullRequestMergeSpec`, `TestPullRequestMergeContract` (merge-ok 021, 046, 064; pr-bumps 388), the agreement suite's `TestPullMergeReadsBackAcrossAPIs` (the pull request, its issue facet, the repository's pull requests, refs, branches and commits, every kind of viewer), and the HTTP workflow `TestConsumerMergesPullRequest`, registered in `cmd/contracts`. The agreement suite's selection, sampling and skipping are unchanged (one new test), so no mutation run.

Gaps: [merge-endpoint](../backlog/merge-endpoint.md) now lists the captures still missing (non-writers, closed, draft, merging again with a `sha` or method, a deleted head, a disallowed method, two required approvals, archived, a rebase's message, an installation's merge). Card 124 (GraphQL `mergePullRequest`) can reuse the handler's pre-checks and `RequiredApprovals`.
