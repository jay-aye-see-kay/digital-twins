# 126: Edit and delete review comments and reviews over REST

Depends on: 125

## Goal

`pulls/update-review-comment`, `pulls/delete-review-comment` and `pulls/update-review` over REST, on the domain commands card 125 and the review cards built.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)). Since 2026-12-17 the approach is pragmatic ([contracts](../../docs/contracts.md), [milestones: evidence and readiness](../milestones.md#evidence-and-readiness)): implement from GitHub's pinned specs and docs plus existing captures, label unobserved rules **believed**, refuse unsupported cases with a named 501 / `NOT_IMPLEMENTED` before appending anything, and leave concrete capture tasks in `backlog/`. No live GitHub calls. Follow the pattern of the Dec 17 REST write cards in `done/` (e.g. [rest-create-review](../done/rest-create-review.md), [rest-create-reply-for-review-comment](../done/rest-create-reply-for-review-comment.md)): command handler, metadata lists, tests (handler, refusals, spec, contract against captures where they exist, agreement, an HTTP client workflow), registered offline contracts, docs.

Captured where pr-bumps and review-extras recorded edits and deletions; the replay's write ownership (`WriteEffects`, source-aware) should claim them.

## Done when

- [ ] The three operations implemented, tested, contracts registered, docs updated; fidelity 0 unexplained; milestone 4 row updated.
