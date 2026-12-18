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

- [ ] The three operations implemented (or, where the spec leaves a state unknowable, refused with a named 501), tested, registered as contracts, documented; fidelity 0 unexplained; milestone 4 row updated.
