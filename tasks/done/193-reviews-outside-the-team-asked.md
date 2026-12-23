# 193: Reviews by someone outside the team asked

Depends on: 178

In parallel with: 179.

## Goal

A reviewer App, and anyone else who isn't in a team asked to review, can review a pull request that a team owns files of.

## Context

A team asked to review made every review, review comment and reply "not implemented" over both APIs, because whether a review ends the team's request isn't modelled. Since [178](178-codeowners-review-requests.md) a CODEOWNERS file asks teams by itself, so a reviewer App couldn't review a common setup at all.

## In scope

- A review, a review comment and a reply by someone in no team asked, child teams' members counted as in them, is served, and the teams stay asked. An App's bot is in no team.
- A member's stays refused by name, with wording that says it is the member's case.
- `viewerCanReply`, which says what the reply would do.

## Out of scope

Whether a member's review ends the request ([P24](../../docs/domain-pull-requests.md#open-questions)). `requestReviews` without `union`.

## Done when

- [x] Table tests over both APIs: an App's bot, a user in no team asked, a member, a member of a child team; each verdict, a review comment, a reply and a pending review's submission.
- [x] Workflow test `TestReviewerAppReviewsATeamsFiles` in `internal/server`, registered in `cmd/contracts`.
- [x] Docs: the rule in [a team's request](../../docs/domain-pull-requests.md#a-teams-request), with P24, and the narrower refusals in the API docs.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

**Evidence.** Nothing contradicts the rule, and nothing records it. Three captures have a team asked (`graphql-shape` 009, 012 and 068, one pull request), and it was closed without a review. The pinned descriptions say only that "once a requested reviewer submits a review, they are no longer considered a requested reviewer". So the rule is believed.

**Built**

- `prproj.Reader.InTeamAsked`: whether the viewer is a member of a team asked, or of a team under one. It shares its SQL (`memberOfAsked`) with the `on_behalf_of` system, which already answered this for `onBehalfOf`, so the refusal and that field can't differ.
- `reviewwrite.TeamAsked` takes that, not whether any team is asked. REST's `noTeamAsked`, GraphQL's `teamAsked` and `viewerCanReply` ask it, and so every caller of theirs does.
- The domain and the projection needed no change: neither refuses a review while a team is asked, and both leave the team asked. `TestCodeOwnersAgree` already compares them after such a review.

**Still refused by name**, and why

- A member's review, review comment, reply and submission: P24. Starting a pending review is served, as before.
- `requestReviews` and `requestReviewsByLogin` without `union` while a team is asked: the reason is another, whether a team the viewer can't see is taken off.
- `rerequest-reviewers` of a team: it needs a member's review first.
- `viewerSubscription` and `viewerLatestReviewRequest` while a team is asked: they are about who GitHub subscribes and whose request a team's is, not about a review.

**Tests that changed**, each because its request is now served

- `TestPullRequestCreateReviewRefusals`, `TestPullRequestCreateReviewCommentRefusals`, `TestPullRequestCreateReplyForReviewCommentRefusals`: the refusal is asserted of bob, in the team, and not of erin, who isn't.
- `TestAppReviewRefusals`, `TestAppThreadRefusals`: likewise bob, and not the Apps. The Apps' four writes are asserted served in `TestReviewsWhileATeamIsAsked`.
- `TestAppThreadViewerCan`, "a team asked": the App's `viewerCanReply` is yes, and the reply is made.

No recording, declaration, unsupported request baseline, seed or story changed.

**Fidelity**: 95.8% before and after: 562,749 values compared, 23,404 diverged, 0 unexplained.

**Agreement suite**: what it selects, samples or skips didn't change.

**Found, not fixed**: an App without Members: read gets "not implemented" for a pull request's whole list of events when one asks a team, which a CODEOWNERS file now does: [app-team-request-events](../backlog/app-team-request-events.md).
