# 261: The slice end to end

## Goal

Merge queue card 8 of [the list](../backlog/merge-queue-cards.md), as [the design](../../docs/merge-queue.md) has it. Card N of that list is ready card 253 + N.

## Context

The design is what this card checks and updates. Cards 256 to 260 say in their Outcomes what this card needs from them, and what none of them tested: the `enqueued` webhook's sender when auto-merge enqueues, whether `auto_merge_disabled` should be withheld by name then (Q83), and the `merge_group` deliveries after a jump and under `HEADGREEN`. Everything about the merge queue is believed, not captured.

## In scope

Depends on: 5, 6. After 7 if that is done.

A CI and a merge bot, both Apps, over both APIs, git and webhooks: five pull requests, one that conflicts, one that fails, one that never reports; the bot repairs and queues again. A consumer that reads the base's pushes sees one for each landing.

## Out of scope

Protection's own queue (card 9 of the list, only if a consumer needs it).

## Done when

- [x] What "Done when" above says, and a [contract](../../docs/contracts.md) for the workflow.
- [x] The gaps named in Context are tested or given a question.
- [x] `tasks/milestones.md` and the design's "built" statements agree with what is served.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

The merge queue works end to end, for a ruleset's queue: all believed, nothing captured.

- **`TestAppsRunAMergeQueue`** (`merge_queue_apps_workflow_test.go`), seven steps, each a [contract](../../docs/contracts.md): a CI App that tests heads and groups with git, and a merge bot App, each acting on its webhooks alone. Of five pull requests one lands; the next breaks on it and one conflicts, and the bot mends both by git; one's check never ends, and is out after its hour; then all four land together. A repository's webhook and the events feed both have two pushes of main. What an App has to get right is in [the design](../../docs/merge-queue.md#a-worked-example).
- **The gaps** (`webhook_merge_queue_order_workflow_test.go`): `enqueued` by auto-merge is sent by who enabled it, whoever reported; a jump destroys every group (`invalidated`) and asks for each again; under `HEADGREEN` a failure in front sends nothing while it may still land, and then lands in one push; and `BRANCH_PROTECTIONS`, the one way out no webhook test had.
- **Changed**: one thing. When auto-merge enqueues, the `auto_merge_disabled` that GitHub may send is now `withheld` by name (Q83), where nothing said it. One that is ready is queued as auto-merge is enabled, with nothing to end, so it has none.
- **No defect found** in cards 255 to 260, and no event type missing from `prdomain.MovesQueues`.
- **Refused or withheld on the way**: W36, W51 and Q70 (what a group's branch sends), W5 (a push that dismisses an approval), W13. None stops either App. No new question.
- **Docs**: milestone 6's row, the design's "built" statements and the sentences elsewhere that still had rulesets or the queue as not built. Left of the design: [protection's own queue](../backlog/merge-queue-cards.md#9-protections-own-queue).
- **The agreement suite** selects, samples and skips what it did. No new concurrent code; the new tests passed once with `-race`.
