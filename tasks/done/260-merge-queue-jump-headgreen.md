# 260: Jumping, and HEADGREEN

## Goal

Merge queue card 7 of [the list](../backlog/merge-queue-cards.md), as [the design](../../docs/merge-queue.md) has it. Card N of that list is ready card 253 + N.

## Context

The design is what this card builds and updates. Cards [256](../done/256-merge-queue-landing.md) and [257](../done/257-merge-queue-graphql.md) say in their Outcomes what this card needs from them. Everything about the merge queue is believed, not captured.

## In scope

Depends on: 4.

`jump`, by admins, with every group built again. `HEADGREEN`, and with it a failed entry that lands with a passing one. Both refused by name until then.

Done when: the plan's table test has both, with a maximum smaller than what is built.

## Out of scope

What the list gives to another card.

## Done when

- [x] What "Done when" above says, and a [contract](../../docs/contracts.md) for the workflow.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

Parallel: 259 with 260.

## Outcome

- **Built.** `jump`, by an admin of the repository, over `enqueuePullRequest`, a seed or `/_twin/events`: the entry goes in front, the later of two first, and every group is built again. `HEADGREEN`, off the refused list: the entries land up to the last whose group passed, whatever became of those ahead of it. The plan is still the one pure function, `PlanQueue`, for the domain and the projection.
- **HEADGREEN's failure in front** stays, `UNMERGEABLE`, while one of the entries that could land with it has passed or may yet; when none can, it is removed as with `ALLGREEN`. Those are the first `max_entries_to_merge`, however many are built, and end at an entry without a group.
- **Refused by name**: a jump by a writer (Q7), and by an App (Q92).
- **Decided, where the design didn't say**, each an open question now: nothing lands past an entry that conflicts with those ahead (Q90); an entry whose requirements aren't met any more, and that a failure ahead can't land without, is thrown out at once, by a `merge_group_refused` that is then not of the front entry (Q91); the wait for a minimum counts from the enqueuing of the one that jumped in front (Q93). Also, one that hasn't reported lands with a passing one behind it, by the schema's words, and one that passed beyond the maximum counts for the minimum but lands nobody ahead.
- **Reads.** `entries` is paged by a key that follows the queue's order and never changes for an entry, so a cursor holds when another jumps in front. `enqueuePullRequest` answers a jump with `jump` true and position 1, even where it has landed already.
- **Contract**: "Jump a merge queue". No event's shape changed, and no seed file.
- **The agreement suite** selects, samples and skips what it did.
- No new concurrent code. The workflow test passed once with `-race`.
