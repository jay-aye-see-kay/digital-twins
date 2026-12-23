# 222: Auto-merge

Depends on: 179

In parallel with: any package card (200 to 220).

## Goal

A pull request's auto-merge works: enabling it, the merge the twin makes once the requirements are met, and disabling it, over GraphQL, with REST's `auto_merge`, the timeline and the webhooks following.

## Context

Card 124 answers `enablePullRequestAutoMerge` only where it refuses (not allowed, already clean) and `NOT_IMPLEMENTED` otherwise; `autoMergeRequest` is always null and `disablePullRequestAutoMerge` is outside the field gate. [What a rule does to a merge](../../docs/domain-branch-protection.md#what-a-rule-does-to-a-merge) has "the requirements are met" as one pure function that the merge and `mergeStateStatus` share (`prdomain.Decide`). The shared merge command is `pullwrite.Merge` ([commands](../../docs/event-log.md#commands)). No capture can be made (the lab's admin is flagged): the rules are believed, from GitHub's docs, the pinned specs and public pull request timelines, as cards 194 and 197 sourced theirs.

## In scope

- **Evidence first**: what enabling requires (the repository's `allow_auto_merge`, a method that is allowed, a pull request that isn't already clean, who may), what disables it (GitHub's docs list a push by someone without write; find the rest: closing, a base change, the setting turned off, the enabler losing access), who the merge is by, its commit message, and what the timeline and `auto_merge` show. A case no source settles is refused by name.
- **Events**: `auto_merge_enabled{repo, number, method, commit_title, commit_message}` and `auto_merge_disabled`, with their actor. `autoMergeRequest` (`enabledAt`, `enabledBy`, `mergeMethod`, `commitHeadline`, `commitBody`), REST's `auto_merge`, `viewerCanEnableAutoMerge` and `viewerCanDisableAutoMerge`, and the timeline's `AutoMergeEnabledEvent` and `AutoMergeDisabledEvent` (with `AutoSquashEnabledEvent` and `AutoRebaseEnabledEvent` if the sources say which appears) read from the projection.
- **The merge the twin makes.** This is the first event caused by the twin and not by a caller, and the [merge queue](../backlog/merge-queue.md) will be the second: decide it once and record the decision in [event log](../../docs/event-log.md). The constraints: it goes through the one append function, in the tick of the event that cleared the last block, as an ordinary merge event whose actor is the enabler and that says it was automatic; a replay of the log must not make it twice (the event is in the log, so the system must not append it again on replay); causes only, so nothing derived is stored; a seed may contain the enabling without the merge and the load makes it. If this needs a change to the engine larger than a hook where a system may ask for one follow-up event, stop and report before building it.
- The requirements are asked of the enabler, not of whoever caused the tick.
- The disabling as an effect of its cause, in the domain and the projection, which agree after every event.
- Webhooks: `pull_request` with `auto_merge_enabled` and `auto_merge_disabled`, for Apps, as the catalogue adds an action.
- The scope rules: `AutoMergeRequest` off the `later` list.

## Out of scope

The merge queue. Rulesets.

## Done when

- [ ] A workflow test in `internal/server`, registered in `cmd/contracts`: under a rule that needs an approval and a check, auto-merge is enabled over GraphQL, the approval and the check arrive, and the pull request is merged by the enabler with the method asked, over both APIs; a push by someone without write disables it.
- [ ] A saved log of that run loads to the same world, with one merge.
- [ ] Each case is served with its source cited, or refused by name with an open question in the doc.
- [ ] Docs: [pull requests](../../docs/domain-pull-requests.md), [event log](../../docs/event-log.md) for the decision, [webhooks](../../docs/webhooks.md) for the actions.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
