# 120: Merge a pull request over REST

Depends on: none

## Goal

`PUT /repos/{o}/{r}/pulls/{n}/merge` (`pulls/merge`) merges through the domain's existing merge command, with GitHub's captured success body and refusals.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)). Since 2026-12-17 the approach is pragmatic ([contracts](../../docs/contracts.md), [milestones: evidence and readiness](../milestones.md#evidence-and-readiness)): implement from GitHub's pinned specs and docs plus existing captures, label unobserved rules **believed**, refuse unsupported cases with a named 501 / `NOT_IMPLEMENTED` before appending anything, and leave concrete capture tasks in `backlog/`. No live GitHub calls. Follow the pattern of the Dec 17 REST write cards in `done/` (e.g. [rest-create-review](../done/rest-create-review.md), [rest-create-reply-for-review-comment](../done/rest-create-reply-for-review-comment.md)): command handler, metadata lists, tests (handler, refusals, spec, contract against captures where they exist, agreement, an HTTP client workflow), registered offline contracts, docs.

Backlog [merge-endpoint](../backlog/merge-endpoint.md) has the details: card 031 made the merge a domain command with GitHub's refusals in order (`prdomain.PRMerged`, `prdomain.MergeRefusal`), captured in merge-gate; the success body is captured. Merge methods (merge, squash, rebase) and the repository's allowed-method settings: see backlog [merge-method-settings](../backlog/merge-method-settings.md) and [merge-oracle-against-git](../backlog/merge-oracle-against-git.md); the resulting commits must be real git objects so clones agree with the API.

## In scope

- `pulls/merge` with `commit_title`, `commit_message`, `sha`, `merge_method`; the merged state, merge commit, base ref move and derived fields read back over REST, GraphQL and git.
- Already merged, viewer without write, archived repository, and the replay of merge-gate's recorded merges where they exist.

## Out of scope

`merge-async`, `update-branch` (card 121), GraphQL `mergePullRequest` (card 124), auto-merge, merge queue.

## Done when

- [ ] `pulls/merge` implemented, tested, registered as an offline contract, documented in rest-pull-requests.md; fidelity 0 unexplained; milestone 4 row updated.
