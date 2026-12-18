# Auto-merge

> Model a pull request's auto-merge: enabling it, the merge GitHub makes once the requirements are met, and disabling it.

Card 124 answers `enablePullRequestAutoMerge` only where it refuses (not allowed, already clean) and `NOT_IMPLEMENTED` otherwise; `autoMergeRequest` is always null and `disablePullRequestAutoMerge` is outside the field gate. To model it:

- Events `auto_merge_enabled{repo, number, method, commit_title, commit_message}` and `auto_merge_disabled`, with who enabled it and when; `autoMergeRequest` (`enabledAt`, `enabledBy`, `mergeMethod`, `commitHeadline`, `commitBody`) and REST's `auto_merge` read from the projection.
- A system that, in the tick a review, push or setting makes the pull request mergeable (`mergeStateStatus` `CLEAN`), appends the merge as the enabler: the first event caused by the twin rather than a caller, so its actor and the event log's rules need a decision.
- What disables it: a push by someone without write, the pull request closed, the base changed, `allow_auto_merge` turned off; the timeline items `auto_merge_enabled` and `auto_merge_disabled`.
- REST has no operation for it; webhooks would carry `auto_merge_enabled`.

Captures needed first: see capture-graphql-merge-mutations.md.
