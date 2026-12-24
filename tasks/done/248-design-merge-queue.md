# 248: Design the merge queue

Depends on: 232.

## Goal

A design for GitHub's merge queue in the twin, as [rulesets](../../docs/rulesets.md) and [packages](../../docs/packages.md) were designed before they were built: a doc, the scope move, and a list of cards.

## Context

The backlog note on the merge queue (now [the cards](../backlog/merge-queue-cards.md)) said what was known. It waited on rulesets, whose `merge_queue` rule is how an API turns a queue on, and which are now built (cards 224 to 238). [Auto-merge](../done/222-auto-merge.md) shows how the twin makes an event of its own.

## In scope

- `docs/merge-queue.md`: the model (causes, what is derived, what the twin does by itself and when on the simulated clock), the group's branch and its merges, required checks on a group, `merge_group` and the pull request's queue webhooks, how it reads over REST and GraphQL, refusals, open questions numbered Q1 on, sources.
- The `merge_queue` rule's parameters, and what turning the queue on by branch protection (UI only) means for a seed.
- The scope move for milestone 6 in `internal/scope` and the generated lists.
- `tasks/backlog/merge-queue-cards.md`: the cards in order, with dependencies and which can run in parallel. A capture idea.

## Out of scope

Building any of it.

## Done when

- [x] Every rule in the doc is labelled with its source, and nothing is called captured.
- [x] Decisions that are the human's are listed at the top of the report, not made silently.
- [x] `mise run verify` passes.

## Outcome

[The merge queue](../../docs/merge-queue.md) is the design, a doc of its own, and [9 cards](../backlog/merge-queue-cards.md) build it: 8 for the first slice, then protection's own queue. No behaviour changed; nothing is served, and nothing is captured. [capture-merge-queue](../backlog/capture-merge-queue.md) is what to ask GitHub. The backlog note this started from is folded into them and gone, with the links to it moved, in 164 and 222 too.

**Recommended, for Jack to confirm.** The design is written around these:

1. A group's checks are reported by the consumer or the harness, never simulated.
2. Time alone can bring on an event, at the deadline's own time: a second hook beside auto-merge's. A queue nobody reports on stands still until the clock passes the timeout.
3. The first slice is a ruleset's queue, over both APIs, with `ALLGREEN` first. `HEADGREEN` and `jump` are its seventh card; the web page's setting, which neither API can read or write, waits for a consumer.
4. What no source settles for a queued pull request (closing it, a draft, a new base, a fork's push) is refused by name.

**Decided in the design**

- Causes are four: enqueued, dequeued, a landing, a timeout. Groups, states and removals are derived by one pure function that the domain and the projection share.
- One event lands several pull requests, so the base has one push, as reported of GitHub.

**The note's premises, corrected.** Turning the queue on for a private repository needs Enterprise Cloud, as it said; a ruleset's queue also can't have a wildcard. A failed entry's removal does follow from an event, but only once the entry is in front.

**Scope, milestone 6**

|                 | Before (in, out, later) | After                                               |
| --------------- | ----------------------- | --------------------------------------------------- |
| REST operations | 42, 0, 11               | the same: REST has none for a queue                 |
| GraphQL fields  | 151, 3, 68              | 209, 3, 10: 58 move, the two estimated times stay   |
| Mutations       | 6, 0, 2                 | 8, 0, 0: `enqueuePullRequest`, `dequeuePullRequest` |

The fidelity report's milestone 6 block counts them as in scope and not implemented. It wasn't met before either.

**Evidence.** GitHub's docs, changelog and pinned specs, and some 30 public pages read as anyone sees them, through a reader that summarises: words in the doc are as those pages were quoted, to be checked against GitHub first. No API call and no credential. The best is one live run on a throwaway repository (_avoozl_). The weakest: when an entry that conflicts or fails behind the front leaves (Q9, Q11), and `base_sha` for a group behind another (Q21).
