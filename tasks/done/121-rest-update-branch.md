# 121: Update a pull request's branch and merge asynchronously over REST

Depends on: 120

## Goal

`pulls/update-branch`, `pulls/merge-async` and `pulls/get-merge-async-result` work as GitHub documents them, on the same merge machinery as 120.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)). Since 2026-12-17 the approach is pragmatic ([contracts](../../docs/contracts.md), [milestones: evidence and readiness](../milestones.md#evidence-and-readiness)): implement from GitHub's pinned specs and docs plus existing captures, label unobserved rules **believed**, refuse unsupported cases with a named 501 / `NOT_IMPLEMENTED` before appending anything, and leave concrete capture tasks in `backlog/`. No live GitHub calls. Follow the pattern of the Dec 17 REST write cards in `done/` (e.g. [rest-create-review](../done/rest-create-review.md), [rest-create-reply-for-review-comment](../done/rest-create-reply-for-review-comment.md)): command handler, metadata lists, tests (handler, refusals, spec, contract against captures where they exist, agreement, an HTTP client workflow), registered offline contracts, docs.

`update-branch` merges the base into the head (a real merge commit pushed to the head branch, with `expected_head_sha`'s 422). `merge-async` is newer and may have no capture; check the pinned descriptions (it may exist only in one API version) and serve what they document, believed.

## Out of scope

GraphQL `updatePullRequestBranch` (card 124).

## Done when

- [x] The three operations implemented (or, where the spec leaves a state unknowable, refused with a named 501), tested, registered as contracts, documented; fidelity 0 unexplained; milestone 4 row updated.

## Outcome

All three are implemented, from GitHub's pinned description alone: no capture shows any of them, so every answer is **believed** ([REST pull requests: writes](../../docs/rest-pull-requests.md#writes)). Neither operation differs between the two API versions.

- **`pulls/update-branch`** (`service_pr_update_branch.go`) is a command handler on the domain's `branches_merged` (card 110, `repos/merge`'s event), with the base merged into the head. That gives a real merge commit (parents: the old head and the base's tip; authored by the caller, committed by GitHub) and the head branch moves to it as a push would. Every system follows: `head.sha`, commits, files, the head ref, GraphQL's `headRefOid` and `updated_at`.
  - `expected_head_sha` is checked under the single writer: a 422 if it isn't the head.
  - Success is the description's 202.
  - Named 501s: a non-writer, a pull request that isn't open, a fork's head, a head already up to date, a conflict, a missing branch, a head branch under a rule.
- **`pulls/merge-async`** and **`pulls/get-merge-async-result`** (`service_pr_merge_async.go`) are 120's `pr_merged`, carrying what was asked in the new `prdomain.AsyncMerge` (method, action, `bypass_rules`; checked by the domain).
  - The projection keeps each request in a new `merge_requests` table under a v4 UUID derived from the sequence (`ids.MergeRequestUUID`).
  - The merge happens in the request's tick (consistent by default), so the 202 says "pending" and the result reads "merged" at once. No 409 is reachable.
  - Answers: an already-merged pull request gets 200 "merged"; a closed one gets 400 "failed"; an unknown UUID gets 404, and so does a result read 24 hours or more after the request.
  - Named 501s: a merge queue, a non-writer, a draft, any merge the background run would fail (stale `sha`, a conflict, the review rule unmet), an admin past the rule without `bypass_rules`, another caller's result.
  - The response bodies are an anyOf ogen can't generate, so `gen/trim.go` cuts them to any JSON (`asyncMergeResponses`, keeping the request body) and the handler writes them.

Metadata changed: `operations.txt`, `accepted_scopes.txt` (`""`, believed), `accepted_permissions.txt`, `botWrites`, the 422 enum wording for `merge_method`/`merge_action`, `WriteEffects` (update-branch → `branches_merged`, merge-async → `pr_merged`), and `restUnmatched` for the result read (GraphQL has no merge requests). The fidelity writes test now uses `repos/update-branch-protection` as its stand-in for an unimplemented write.

Tests:

- REST, in `internal/github/rest`: `TestPullRequestUpdateBranch{,Refusals,Spec}`, `TestPullRequestMergeAsync{,Options,Refusals,Spec}`.
- Domain: `TestAsyncMergeChecks`.
- Agreement: `TestPullUpdateBranchReadsBackAcrossAPIs`, `TestPullMergeAsyncReadsBackAcrossAPIs`.
- HTTP workflows, registered in `cmd/contracts` (21 of 21 pass): `TestConsumerUpdatesPullRequestBranch`, `TestConsumerMergesPullRequestAsync`.

The agreement suite's selection, sampling and skipping are unchanged (new tests and one coverage declaration only), so there was no mutation run.

Fidelity (offline) is unchanged, as no recording sends these operations: total 95.7% (24,174 diverged), writes 97.9%, 0 unexplained.

Gaps: [update-branch-merge-async-captures](../backlog/update-branch-merge-async-captures.md) lists what to capture. Card 124's `updatePullRequestBranch` can reuse `branches_merged` for its MERGE method; its REBASE method is not modelled.
