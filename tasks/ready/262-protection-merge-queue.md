# 262: Protection's own queue

## Goal

Merge queue card 9 of [the list](../backlog/merge-queue-cards.md), as [the design](../../docs/merge-queue.md) has it: branch protection's own "require merge queue" gives the same queue a ruleset does. The twin is an emulator of GitHub, not built for a fixed set of consumers, so this is ordinary work; remove wording in the docs that defers it "until a consumer needs it".

## Context

Cards 254 to 261 built the queue for a ruleset. Everything is believed, not captured.

## In scope

Depends on: 3.

`merge_queue` in a protection rule's event, from a seed or `/_twin/events` only; who gets past (Q5); an API's write of such a rule refused by name (Q4); `merge_queue_enforcement_level` in the webhook.

## Done when

- [ ] What "In scope" says is served or refused by name, with a workflow test as a consumer and a [contract](../../docs/contracts.md) row.
- [ ] The home doc says what is built, how sure we are, and the open questions.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
