# Everything of a deleted review in deletePullRequestReview's payload

> `deletePullRequestReview` answers the review as it was, but only its stored fields: `commit`, `comments` and others that a resolver looks up are `NOT_FOUND` beside it, though the review was deleted.

The payload is made before the deletion ([mutation_pr_review.go](../../internal/github/graphql/mutation_pr_review.go)), and its lazy fields are resolved after it. REST's answer has the commit, as it is written whole beforehand. It is so for people and Apps alike. Either resolve what is selected before appending, or refuse such a selection before anything is deleted, so that a client isn't told of an error for a write that happened. Found by card 155; no capture has the mutation ([captures wanted](capture-graphql-review-mutations.md)).
