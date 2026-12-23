package webhook

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// pullRequestReviewThread is the pull_request_review_thread event: a thread
// resolved or opened again.
func pullRequestReviewThread() Family {
	return Family{Event: "pull_request_review_thread", Causes: map[eventlog.Type]Rule{
		prdomain.TypeReviewThreadResolved:   said("resolved", func(p prdomain.ReviewThreadResolved) (string, int64) { return p.Repo, p.Thread }),
		prdomain.TypeReviewThreadUnresolved: said("unresolved", func(p prdomain.ReviewThreadUnresolved) (string, int64) { return p.Repo, p.Thread }),
	}}
}
