# 179: Code owner approval, last push approval and dismissal lists

Depends on: 169, 178

In parallel with: 175. Not with 170 or 171.

## Goal

The rest of a rule's review part works: a code owner must approve, somebody but the last pusher must approve the last push, and only named people and Apps may dismiss a review.

## Context

[What a rule does to a merge](../../docs/domain-branch-protection.md#what-a-rule-does-to-a-merge): the bullets on last push and dismissing a review; [CODEOWNERS](../../docs/domain-branch-protection.md#codeowners) for "require review". The decision is `prdomain.Decide` in [merge.go](../../internal/eventlog/prdomain/merge.go), shared by the merge and the projection's reviews system, with values for "not modelled" that an App's unknown verdict already uses ([App writers](../../docs/app-writers.md#who-a-verdict-counts-for)).

## In scope

- `code_owners`, `last_push` and `dismissers` off the refused list, in `PUT`, `PATCH` and the rendered rule (`dismissal_restrictions` with its URLs and lists; an empty object turns it off; left out of a `PUT` over a rule that has one: by name).
- **`Decide`** learns both requirements, given the owners each changed file has, who approved, when, and who pushed last. Unmet, `reviewDecision` is `REVIEW_REQUIRED` (I). The merge names the first unmet: number, code owner, last push, each in the doc's words. Whether they apply with 0 approvals: they do (I: they are part of the same requirement); say so in the doc.
- **Last push**: the actor and time of the head's latest move, of any kind, kept by the domain and the projection. A move that leaves the diff alone: "not modelled" in the decision (B9), cleared by the next real push.
- **Code owners**: recomputed when the files, the base's CODEOWNERS file (a push to the base), a team's members or access, or a review changes. An owner's approval counts only if it counts at all.
- **Dismissers**: a dismissal by someone neither admin nor listed is refused by name (B24), over both APIs; an App listed may. `reviewwrite.AppDismissal` refuses an App under any review rule today: with this model it allows one with `contents:write` where the rule names no dismissers. `refUpdateRule.viewerAllowedToDismissReviews` follows if 176 is done.
- A bypasser (169) skips both approvals.

## Out of scope

Another open pull request with the same head (B8 stays refused by name).

## Done when

- [ ] Table tests of `Decide`; the domain and the projection agree after every event with all three on.
- [ ] Workflow test `TestConsumerNeedsAnOwner` in `internal/server` (a rule with code owners and last push approval set over REST: a member's approval isn't enough, the owner's is; the owner pushes a fix and someone else must approve; a writer's dismissal is refused and a listed App's is done), registered in `cmd/contracts`.
- [ ] The refused list of 166 is empty, and says so, or names what is left.
- [ ] Docs: the three bullets, the build state; `docs/app-writers.md`'s row on dismissing on a protected branch.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
