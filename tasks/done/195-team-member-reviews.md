# 195: A member's review while their team is asked

Depends on: 193

In parallel with: 194. Not with 196.

## Goal

Someone in a team that was asked to review can review: their review, review comment, reply and submission are served, and the team's request ends or stays as GitHub has it.

## Context

[A team's request](../../docs/domain-pull-requests.md#a-teams-request) refuses these by name (`reviewwrite.TeamAsked`) under P24. Since 178 a CODEOWNERS file asks teams by itself, so the people most likely to review are the ones refused. Card 193 narrowed the refusal to members of the team asked. No capture can be made, so the rule is believed: GitHub's docs on team reviews and review assignment, and third parties' reports.

## In scope

- **Evidence first**, for each part of P24: does a member's review end the team's request, for each verdict, for a review comment alone and for a reply; a member of a child team; two teams asked that share a member; and whether a `review_request_removed` event shows it. A part no source settles keeps its refusal.
- The rule in the domain and the projection, as an effect of the review's event (never a stored effect), with `reviewRequests`, `requested_teams`, `onBehalfOf`, the timeline and the webhooks following.
- What 193 left refused for the same reason: `rerequest-reviewers` of a team (it needs a member's review first), `requestReviews` without `union`, `viewerLatestReviewRequest` and `viewerSubscription` while a team is asked: serve each that the rule now settles.
- "Require review from code owners" (179) with a team as the owner: a member's approval counts, end to end.

## Out of scope

A team with review assignment on, which picks members: stays refused by name.

## Done when

- [x] A workflow test in `internal/server`, registered in `cmd/contracts`: a CODEOWNERS file names a team, a pull request is opened, a member approves over REST and another comments over GraphQL, and the merge under "require review from code owners" goes through.
- [x] The refusal tests 193 changed assert the served answers.
- [x] Docs: [a team's request](../../docs/domain-pull-requests.md#a-teams-request) and P24, and the App writers' row on it.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

**Evidence.** No capture and no GitHub page settles it alone; third parties' reports do for the common case, cited in [a team's request](../../docs/domain-pull-requests.md#a-teams-request). All of it is believed.

| Part of P24 | Result |
| --- | --- |
| Each verdict, a submission | Served: ends the team's request. No report separates the verdicts; one says "any member submits a review" |
| A review comment alone | Served: ends it (community discussion 37994) |
| Two teams asked that share a member | Served: ends both (discussion 143012 has the review made for both; the end of each is inferred) |
| A `review_request_removed` event | Served as none (two tools' reports, one with a timeline). One report has such an event, by an unnamed actor |
| A reply on its own | Refused: two reports disagree, and neither shows a pull request |
| A member of a child team only | Refused: nothing found |
| The author, in a team asked | Refused: nothing found. Not in P24 before, now added |
| A team with review assignment on | Refused, as the card says |

**Built**

- The end is an effect of `review_submitted`, in the domain (`ReviewSubmitted.apply`, `orgdomain.ReviewsFor`) and in the projection's `on_behalf_of` system, after it records `onBehalfOf`. The four refused kinds, if seeded, leave the team asked, as before.
- `prproj.Reader.InTeamsAsked` replaces `InTeamAsked`, and `reviewwrite.TeamAsked` names which case is refused.
- `rerequest-reviewers` and `rerequestReviews` of a team, once a review was made for it.
- Code owner approval (179) needed no change: it reads the review, not the request.

**Still refused, for another reason than the rule**

- `requestReviews` without `union` while a team is asked: a team the viewer can't see.
- `viewerLatestReviewRequest` while a team is asked: null once the request has ended.
- `viewerSubscription` with none of one's own: now refused on any pull request that ever asked a team, not only while it is asked, since one report has the members stay subscribed after.

Whether a webhook says a request ended stays open (W28): nothing is sent.

**Tests that changed**, each because its request is now served

- The REST refusal tests for a review and a review comment assert the refusal of mia, in the child team, not bob. The submission's was removed, as was the App review test's; `TestReviewsWhileATeamIsAsked` has both served. The reply's tests still refuse bob, in new words.
- `TestReviewsWhileATeamIsAsked`: a member's writes end the request; a reply, and the child team's member, are refused.
- `TestReviewerAppReviewsATeamsFiles`: bob's approval ends the request.
- The rerequest tests: a team is refused only where no review was made for it or it is already asked.

New: `TestTeamOwnsTheCode` (the workflow, in `cmd/contracts`), `TestTeamReviewsNotKnown`, `TestTeamReviewsAgree` (domain against projection after every event).

No recording, declaration, unsupported request baseline or seed changed.

**Fidelity**: 95.8% before and after: 562,749 values compared, 23,404 diverged, 0 unexplained.

**Agreement suite**: what it selects, samples or skips didn't change.

**For later cards**

- 194: a team whose request a member's review ended is no longer asked but was asked before, so marking a draft ready is refused for it (B40), as for a user who reviewed. A push isn't.
- 196: the story's approving member must be in the team itself, not in a child team.
- 197: a member's review for a team with review assignment on is refused here too.
