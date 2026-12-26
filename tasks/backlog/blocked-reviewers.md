# A review by someone the owner blocked

Found by card [288](../done/288-shared-review-submission.md). On a public repository, a user its owner has blocked submits a review over REST with a 200 (`pulls/create-review`, `pulls/submit-review`), and is `NOT_IMPLEMENTED`, by name, over GraphQL (`addPullRequestReview`, `submitPullRequestReview`). `TestReviewCreateAnswers` and `TestReviewSubmitAnswers` record both.

[What a blocked user's writes answer](../../docs/domain.md) is believed: they can't open or comment on issues and pull requests in the blocker's repositories. It says nothing of a review. In `prdomain` only opening an issue asks (`blockedFromOpening`), so the 200 is a silent guess. REST could refuse it by name as GraphQL does. See which other writes to a conversation over REST take one from a blocked user, and mend them together. To capture: a blocked user's `POST .../reviews`, and `addPullRequestReview`.
