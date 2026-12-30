package fidelity

// Card 034 modelled pending reviews, file-level comments and deleting a
// pending review. What is left of review-extras is GitHub's, not a gap in the
// model: a counter, a late bump and an order no rule explains, and a node ID
// inside an error message, which the normaliser doesn't replace.

const (
	causeReviewCount = "GitHub's review_comments counter lags, and once counted a pending comment"
	causeNodeMessage = "the normaliser leaves a node ID inside an error message as GitHub's"
)

func reviewExtrasDeclarations() []Declared {
	const (
		count   = "REST's review_comments read 1 for alpha a second after bravo's pending comment was made, then 0 for bravo (its author) at 5 s, and never counted admin's pending comment; and it read 1 a second after admin's file-level comment where the next reads gave 2. The twin counts published comments at once (docs/domain-pull-requests.md \"Reviews\")"
		late    = "admin's file-level comment (04:09:25) bumps the pull request on the delayed path; GraphQL still read 04:09:11 at 04:09:35, past the lab's 10 s updated_at_delay, and REST read 04:09:25 at 04:09:39 (docs/consistency.md)"
		order   = "after bravo's change request (04:10:13) latestReviews listed admin's comment (04:09:38) first, oldest first, where its reads before it were newest first; the twin orders newest first by submission (prdb.LatestReviews)"
		message = "alpha's 404 for bravo's pending review names it in a GraphQL error, \"Could not resolve to a node with the global id of '<node ID>'\", which the twin gives with its own node ID; the normaliser replaces node IDs under id keys, not inside messages (backlog: normalise-ids-in-messages)"
	)
	return []Declared{
		{Cause: causeReviewCount, Reason: count, Scenario: scReviewExtras, Steps: []int{8, 39}, Where: "body.review_comments", Kind: DivValue},
		{Cause: causeAsync, Reason: late, Scenario: scReviewExtras, Steps: []int{50}, Where: "body.data.repository.pullRequest.updatedAt", Kind: DivOrder},
		{Cause: causeLatestOrder, Reason: order, Scenario: scReviewExtras, Steps: []int{99, 105, 112, 118}, Where: "body.data.repository.pullRequest.latestReviews.nodes*"},
		{Cause: causeNodeMessage, Reason: message, Scenario: scReviewExtras, Steps: []int{21}, Where: whereFirstMessage, Kind: DivValue},
	}
}
