# The merge queue

`enqueuePullRequest`, `dequeuePullRequest`, `Repository.mergeQueue`, `PullRequest.mergeQueueEntry` and the two timeline events. In milestone 6 but not carded: `later` in `internal/scope`. GitHub has it for public repositories of an organisation, and private ones on Enterprise Cloud (read 2026-12-23); it is turned on by a branch protection setting in the UI that neither API exposes, or by a ruleset's `merge_queue` rule, so [rulesets](repository-rulesets.md) come first.

What it needs, and what [branch protection](../../docs/domain-branch-protection.md) leaves open for it:

- "Ready to enqueue" is the merge's block list asked at another moment, a pure function already. A merge by `PUT /merge` is then refused, and `merge-async` answers with `merge_action: merge_queue`.
- A group: a temporary branch (`gh-readonly-queue/main/pr-1-<sha>`) with the base, the entries ahead and this one merged, on which the required checks must report; a `merge_group` webhook tells CI. The git model can make those merges; who removes a failed entry, and when, can follow from the event that decided it, as [auto-merge](../done/222-auto-merge.md)'s merge does ([how](../../docs/event-log.md#an-event-the-twin-makes)). A group whose checks never report times out, which nothing in the log causes: that needs deciding.
- `isInMergeQueue` and `isMergeQueueEnabled` are served as constants today, true to a world that can't have one.
