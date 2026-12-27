# 350: Tests that check what they say

Depends on: 335, 339, 347

## Goal

A wrong cell of the event type table fails a test, a comparison that never ran fails, and a list that says "every" holds every one.

## Context

[The review of the tests](../ideas/tests-review-2026-12-27.md): ten that check less than their name or comment says, each with a fault that passes it and the smallest fix.

## Done when

- [ ] 1: each `gate`, `size` and `rules` cell that says a system runs is seen by a test to matter, or is made a no with the reason, or stands in a short list of those that cost time and change nothing; `no` cells likewise can't be wrong unseen. The review's four stories are in it, and each of the 48 cells turned to `no` fails a test or is in that list. The table is turned by a test or a script that stays, if it is cheap.
- [ ] 7: a replay whose callback wasn't called for every event fails.
- [ ] 2: every served field is compared or its type is left out by name with a reason; what the new lines find is fixed, or noted in the backlog with the field.
- [ ] 3, 4, 5, 6, 8, 9, 10: the smallest fix of each, shown to fail on its fault.
- [ ] `mise run verify`, `gen:check` and `contracts` pass; `mise run fidelity` 0 unexplained, no recording changed. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
