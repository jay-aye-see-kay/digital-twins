# 127: The rest of milestone 4's REST operations

Depends on: 123

## Goal

Milestone 4's last REST operations: `pulls/rerequest-reviewers`, `reactions/list-for-pull-request-review-comment`, `reactions/create-for-pull-request-review-comment`, `reactions/delete-for-pull-request-comment`, and `repos/list-pull-requests-associated-with-commit`. After this, REST is 34 of 34 implemented.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)). Since 2026-12-17 the approach is pragmatic ([contracts](../../docs/contracts.md), [milestones: evidence and readiness](../milestones.md#evidence-and-readiness)): implement from GitHub's pinned specs and docs plus existing captures, label unobserved rules **believed**, refuse unsupported cases with a named 501 / `NOT_IMPLEMENTED` before appending anything, and leave concrete capture tasks in `backlog/`. No live GitHub calls. Follow the pattern of the Dec 17 REST write cards in `done/` (e.g. [rest-create-review](../done/rest-create-review.md), [rest-create-reply-for-review-comment](../done/rest-create-reply-for-review-comment.md)): command handler, metadata lists, tests (handler, refusals, spec, contract against captures where they exist, agreement, an HTTP client workflow), registered offline contracts, docs.

Reactions on other reactables are milestone 2's (card 096): reuse them. `list-pull-requests-associated-with-commit` has GitHub-specific rules (a commit on the default branch lists the merged PR that introduced it, otherwise open PRs containing it): implement what the docs say, believed, and note any capture task.

## Done when

- [ ] Every milestone 4 REST operation implemented (check with `go run ./cmd/scope summary` and `mise run fidelity`), tested, contracts registered, docs updated; fidelity 0 unexplained; milestone 4 row updated.
