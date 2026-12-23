package webhook

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// pullRequestReviewThread is the pull_request_review_thread event, not built yet: a thread resolved or opened again.
func pullRequestReviewThread() Family {
	const event = "pull_request_review_thread"
	return Family{Event: event, Causes: unbuilt(event,
		prdomain.TypeReviewThreadResolved,
		prdomain.TypeReviewThreadUnresolved,
	)}
}
