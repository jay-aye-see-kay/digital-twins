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

- [ ] A workflow test in `internal/server`, registered in `cmd/contracts`: a CODEOWNERS file names a team, a pull request is opened, a member approves over REST and another comments over GraphQL, and the merge under "require review from code owners" goes through.
- [ ] The refusal tests 193 changed assert the served answers.
- [ ] Docs: [a team's request](../../docs/domain-pull-requests.md#a-teams-request) and P24, and the App writers' row on it.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
