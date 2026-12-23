package webhook

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// pullRequestReview is the pull_request_review event, not built yet: a review's own events, and what can dismiss one by moving a head (W5).
func pullRequestReview() Family {
	const event = "pull_request_review"
	return Family{Event: event, Causes: unbuilt(event,
		prdomain.TypeReviewSubmitted,
		prdomain.TypeReviewEdited,
		prdomain.TypeReviewDismissed,
		prdomain.TypeCommitsPushed,
		prdomain.TypeRefCreated,
		prdomain.TypeRefUpdated,
		prdomain.TypeRefDeleted,
		prdomain.TypeHeadRefDeleted,
		prdomain.TypeFileCommitted,
		prdomain.TypeFileDeleted,
		prdomain.TypeBranchCommitted,
		prdomain.TypeBranchesMerged,
		prdomain.TypeBranchRenamed,
		prdomain.TypeCommitReverted,
		prdomain.TypePRMerged,
	)}
}
