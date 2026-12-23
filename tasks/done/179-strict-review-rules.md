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

- [x] Table tests of `Decide`; the domain and the projection agree after every event with all three on.
- [x] Workflow test `TestConsumerNeedsAnOwner` in `internal/server` (a rule with code owners and last push approval set over REST: a member's approval isn't enough, the owner's is; the owner pushes a fix and someone else must approve; a writer's dismissal is refused and a listed App's is done), registered in `cmd/contracts`.
- [x] The refused list of 166 is empty, and says so, or names what is left.
- [x] Docs: the three bullets, the build state; `docs/app-writers.md`'s row on dismissing on a protected branch.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

**Built**

- [`prdomain.Decide`](../../internal/eventlog/prdomain/decide.go) takes what a rule asks (`ReviewAsks`: a number, the owners of each changed file, who pushed last) and gives a `Decision`: the value, the first thing missing, and what it turns on if that isn't known. The merge gate and the projection's reviews system both use it.
- [`heads.go`](../../internal/eventlog/prdomain/heads.go): who last moved each branch, and each open pull request's moves (head, merge base, whether the diff changed). The projection keeps the same in `pull_moves` and `git_branches` ([head_moves.go](../../internal/projection/prproj/head_moves.go)).
- [`prdomain.MayDismiss`](../../internal/eventlog/prdomain/dismissers.go), for the dismissal in both APIs and `viewerAllowedToDismissReviews`. An App with `contents:write` now dismisses under a rule that doesn't say who may, or that names it.
- `dismissal_restrictions` in REST's `PUT`, `PATCH` and answers. The refused list of [166](166-branch-rule-model.md) is empty, so it is gone: every setting of a rule is served.
- **Tests**: `TestConsumerNeedsAnOwner`, registered as a contract; tables in `decide_test.go` (one of them checks each answer against every way what isn't known might be) and `strict_test.go`; the oracle over all three settings in `review_asks_test.go`; `TestAppDismissalUnderARule` and `TestProtectionDismissers`.

**Refused by name**, where the answer turns on it

- Last push: an approval from before a move that leaves the diff alone, an update from the base included, or before a new merge base (B9); one sent after the push for an older commit (B50); a head nobody is known to have pushed, as a fork's copied branch (B51). `reviewDecision` and the merge are refused, and the merge state is `UNKNOWN`. An approval of the head by a third person settles the first two.
- An App's bot as the owner of a changed file (B18), when the base's CODEOWNERS file comes to name one.
- A dismissal by someone the rule doesn't let, by an admin it doesn't name with admins included (B24), and by an App with `administration:write` it doesn't name (B13).
- Naming someone who can't write among those who may dismiss, or more than 100 (B52).

**Decisions**, all believed: [the doc](../../docs/domain-branch-protection.md#what-a-rule-does-to-a-merge) has each with its source.

- Both approvals are asked for with 0 required. A GitHub changelog says so of the last push; for owners it is inferred.
- The card has a move that leaves the diff alone cleared by the next real push. A later approval by someone who made neither push clears it too, as every reading agrees on it.
- A refused merge names a team as `acme/web`. Those words are still a guess.

**Tests that changed, and why**

- `TestUnbuiltProtectionSettings` (prdomain) and `TestProtectionUnbuilt` (REST) asserted that the three settings are refused. They are `TestWholeProtectionRule`, which takes a rule with everything on and keeps the rows that name somebody missing, and `TestProtectionOff`, which keeps the rest; `TestProtectionDismissers` has the settings served.
- `TestRuleRefusals` lost its three rows for the settings, now in `TestCreateRuleInputs`, and gained two about whom the list names.
- `TestRuleSettingsNoRuleHasYet` and `TestRefUpdateRuleViewer`: `viewerAllowedToDismissReviews` is answered where it was refused.
- `TestAppVerdictRefusals`, `TestAppReviewGateRefusals` and `TestAppConversationReachGraphQL`: an App's dismissal was refused under any review rule. The first two now ask under a rule that names bob, and the third's is accepted. The contract of the second is renamed.
- `TestDecide` and `TestDecideUnknown` call `Decide` with its new argument; no expected value changed. The oracle compares two more things of a decision: whether the rule asks for an approval, and what it turns on.
- No seed, story, recording, declaration or event type changed.

**Fidelity**: 95.8% before and after: 562,749 values compared, 23,404 diverged, 0 unexplained.

**Agreement suite.** `TestProtectionRESTWritesReadBackAcrossAPIs` and `TestProtectionMutationsReadBackAcrossAPIs` compare four more columns (whether dismissals are restricted, and the users, teams and Apps let) and write the three settings, two steps over REST and one over GraphQL. `users_url` and `teams_url` are REST-only there, as `url` is. What the suite selects, samples or skips otherwise didn't change. Its own worlds have no rule with the settings on.

**Found, not fixed**

- A pull request opened before main had a CODEOWNERS file can't be pushed to if that would bring in an owner it never asked (B19, card 178): 501. Protecting a repository with code owners in a test goes before opening its pull requests.
- [milestones.md](../milestones.md) still links this card in `ready/`; cards don't edit it.
