# 262: Protection's own queue

## Goal

Merge queue card 9 of [the list](../backlog/merge-queue-cards.md), as [the design](../../docs/merge-queue.md) has it: branch protection's own "require merge queue" gives the same queue a ruleset does. The twin is an emulator of GitHub, not built for a fixed set of consumers, so this is ordinary work; remove wording in the docs that defers it "until a consumer needs it".

## Context

Cards 254 to 261 built the queue for a ruleset. Everything is believed, not captured.

## In scope

Depends on: 3.

`merge_queue` in a protection rule's event, from a seed or `/_twin/events` only; who gets past (Q5); an API's write of such a rule refused by name (Q4); `merge_queue_enforcement_level` in the webhook.

## Done when

- [x] What "In scope" says is served or refused by name, with a workflow test as a consumer and a [contract](../../docs/contracts.md) row.
- [x] The home doc says what is built, how sure we are, and the open questions.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

Protection's own "Require merge queue" gives the queue a ruleset does: all believed, nothing captured.

- **Built**: `merge_queue` in a protection rule's event, with a ruleset's shape and checks. The queue is found through the branch's [layers](../../docs/rulesets.md#what-the-decision-functions-need), so entries, groups, landing, GraphQL and webhooks are the code cards 255 to 261 made. It holds a merge and an update in protection's words, by `WhoPasses`: an admin gets past unless included; the reviews bypass list doesn't lift it. `merge_queue_enforcement_level` is `non_admins` or `everyone`.
- **Tests**: `TestConsumerLandsThroughProtectionsQueue` (a [contract](../../docs/contracts.md)) over REST, GraphQL and git; `TestProtectionQueueWebhooks`; the domain's and the projection's own.
- **Decision**: deleting the rule over either API is served, since the setting goes with it whatever else is true; its entries leave as `QUEUE_CLEARED`.
- **Refused by name**: any other write over an API of a rule with a queue, one that changes nothing included (Q4); a ruleset's queue beside it with other parameters (Q3), also by a branch's rename or another default branch; making the branch, for whom the rule holds (Q110); an App with `administration:write` past it (B13). Withheld: the webhook of an edit of the parameters alone (W62).
- **New questions**: Q110 (creation), Q111 (the webhook's level), Q112 (which violations are named). The [capture plan](../backlog/capture-merge-queue.md) asks them.
- **Changed for rulesets too**: Q52 is refused only when the edit gives the branch a queue it hadn't, so a rule can be edited while auto-merge waits beside its queue; another default branch is refused where it would have two queues that differ.
- **Docs**: the wording that deferred this, or a queue's delay, until a consumer needs it is gone.
- **The agreement suite** selects, samples and skips what it did. No new concurrent code; the new server tests passed once with `-race`.
