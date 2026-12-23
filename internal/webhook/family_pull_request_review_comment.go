package webhook

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// pullRequestReviewComment is the pull_request_review_comment event, not built yet: a comment is announced when its review is submitted.
func pullRequestReviewComment() Family {
	const event = "pull_request_review_comment"
	return Family{Event: event, Causes: unbuilt(event,
		prdomain.TypeReviewSubmitted,
		prdomain.TypeReviewCommentEdited,
		prdomain.TypeReviewCommentDeleted,
	)}
}
