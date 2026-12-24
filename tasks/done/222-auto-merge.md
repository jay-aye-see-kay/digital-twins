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
- **The merge the twin makes.** This is the first event caused by the twin and not by a caller, and the [merge queue](../backlog/merge-queue-cards.md) will be the second: decide it once and record the decision in [event log](../../docs/event-log.md). The constraints: it goes through the one append function, in the tick of the event that cleared the last block, as an ordinary merge event whose actor is the enabler and that says it was automatic; a replay of the log must not make it twice (the event is in the log, so the system must not append it again on replay); causes only, so nothing derived is stored; a seed may contain the enabling without the merge and the load makes it. If this needs a change to the engine larger than a hook where a system may ask for one follow-up event, stop and report before building it.
- The requirements are asked of the enabler, not of whoever caused the tick.
- The disabling as an effect of its cause, in the domain and the projection, which agree after every event.
- Webhooks: `pull_request` with `auto_merge_enabled` and `auto_merge_disabled`, for Apps, as the catalogue adds an action.
- The scope rules: `AutoMergeRequest` off the `later` list.

## Out of scope

The merge queue. Rulesets.

## Done when

- [x] A workflow test in `internal/server`, registered in `cmd/contracts`: under a rule that needs an approval and a check, auto-merge is enabled over GraphQL, the approval and the check arrive, and the pull request is merged by the enabler with the method asked, over both APIs; a push by someone without write disables it.
- [x] A saved log of that run loads to the same world, with one merge.
- [x] Each case is served with its source cited, or refused by name with an open question in the doc.
- [x] Docs: [pull requests](../../docs/domain-pull-requests.md), [event log](../../docs/event-log.md) for the decision, [webhooks](../../docs/webhooks.md) for the actions.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

**Built**

- The engine's hook: `eventlog.Follower`, one method, asked by `Log.settle` after each event admitted for the first time ([the decision](../../docs/event-log.md#an-event-the-twin-makes)). The merge is an ordinary `pr_merged` with `auto`, by the enabler, at its cause's time. Nothing else in the engine knows of it.
- `auto_merge_enabled` and `auto_merge_disabled` ([`auto_merge.go`](../../internal/eventlog/prdomain/auto_merge.go)); what ends it, derived in the domain and in the projection, which the oracle compares after every event.
- `enablePullRequestAutoMerge` and `disablePullRequestAutoMerge` ([`pullwrite`](../../internal/github/pullwrite/auto_merge.go)), `autoMergeRequest`, the viewer's two fields, the four timeline events, REST's `auto_merge` and its timeline, and the two webhook actions.
- A form in REST's `overlay.txt`, `nullable`: GitHub's description says `auto_merge`'s texts are never null, and an issue on it shows they are.

**Evidence.** GitHub's docs and changelog, and about 90 public pages (pull request timelines, issues, community discussions) read as anyone sees them: no API call and no credential. [The doc's Sources](../../docs/domain-pull-requests.md#auto-merge) has each. They are believed, not recordings.

| Case | Now |
| --- | --- |
| Enabling while something holds the merge | Served |
| Allow auto-merge off; clean; unstable; a base with no rule; who may push; merge commits off | Refused in GitHub's words |
| Enabling again | Served: changes nothing |
| Disabling by the author or by someone with write | Served |
| A push without write, a close, a draft | Served: each disables it. The `reasonCode` of a push and of a draft is not implemented (P26) |
| The merge, by the enabler, once every requirement is met | Served |
| A conflict that comes later | Served: it waits. One source disagrees (P27) |
| Enabling without write, on a closed pull request, a draft, a conflict, an unknown merge state; a squash or rebase that is off; a merge commit under a linear history; another `expectedHeadOid`; `authorEmail` | Refused by name (P25) |
| Disabling where there is none, or without write | Refused by name (P25) |
| Turning the setting or the method off under one that waits | Refused by name (P28) |
| A new base by someone without write | Refused by name (P29) |
| An App enabling or disabling it | Refused by name (P30) |
| A webhook for a disabling GitHub does itself | Withheld by name (W72); `reason` is inferred (W71) |

**Decisions**

- An admin's auto-merge waits for every requirement: it doesn't bypass one.
- A rule deleted under a waiting pull request merges it at once, and so does a new base without a rule (inferred, P29).
- A seed with the enabling and no merge gets the merge on load, and its later events are numbered one higher than their lines.

**Tests that changed, and why**

- `TestNoAutoMergeCause` and `TestAutoMergeRequestIsNull` are gone: they guarded that nothing enables it. `TestEnablePullRequestAutoMergeGraphQL` is rewritten, and `TestMergePullRequestOnChecks`'s auto-merge case for `UNSTABLE` moved to `TestAutoMergeRefusalsGraphQL`.
- `TestMovesRefs` reads what an event moves from an observer, as one append can now record two events.
- New: `follow_test.go` (the hook under each clock mode, saving, loading, batches, the schedule), the domain's and GraphQL's `auto_merge_test.go`, `TestAutoMergeReadsBackAcrossAPIs`, and the workflows `TestConsumerAutoMerges` and `TestAutoMergeWebhooks`, both registered as contracts.
- No seed, recording or declaration changed.

**Fidelity**: 95.8% before and after: 562,749 values compared, 23,404 diverged, 0 unexplained.

**Agreement suite.** What it compares grew: a pull request's `auto_merge` column became four (who, method, title, message), and the timeline takes in the four new event types. Nothing new is skipped. The mutation gate wasn't run.

**For later cards**

- The [merge queue](../backlog/merge-queue-cards.md) can implement its merges with the same `Follower`. A group's check timeout can't be: nothing in the log causes it.
- The merge queue's group should be decided with auto-merge in mind: on a branch with a queue, GitHub's auto-merge adds to the queue rather than merging.
- The [capture task](../backlog/capture-graphql-merge-mutations.md) lists what to ask GitHub once the lab's admin is back.
