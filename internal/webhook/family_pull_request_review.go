package webhook

import (
	"context"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

const reviewStale = "whether a push that dismisses a stale approval sends dismissed isn't documented (open question W5)"

// pullRequestReview is the pull_request_review event: a review's own events,
// and what an event that moves a head does to approvals. A reply in a thread
// and a comment made alone are reviews too, as they are over both APIs.
func pullRequestReview() Family {
	causes := map[eventlog.Type]Rule{
		prdomain.TypeReviewSubmitted: after(func(ctx context.Context, t *Tick, p prdomain.ReviewSubmitted) error {
			return t.oweIn(ctx, p.Repo, Notice{Action: "submitted", About: AboutSaid{ID: submittedReview(t, p)}})
		}),
		prdomain.TypeReviewEdited: resaid(prdomain.OnReview, func(p prdomain.ReviewEdited) (string, int64, string) {
			return p.Repo, p.Review, p.Body
		}),
		prdomain.TypeReviewDismissed:  said("dismissed", func(p prdomain.ReviewDismissed) (string, int64) { return p.Repo, p.Review }),
		prdomain.TypePRMerged:         verdictsLost(), // its base may be another's head
		prdomain.TypeMergeGroupMerged: verdictsLost(),
	}
	for _, p := range new(prdomain.Domain).Payloads() {
		if _, moves := p.(prdomain.BranchMove); moves {
			causes[p.EventType()] = verdictsLost()
		}
	}
	return Family{Event: "pull_request_review", Causes: causes}
}

// submittedReview is the review an event submits: a pending one, or the one it
// makes.
func submittedReview(t *Tick, p prdomain.ReviewSubmitted) int64 {
	if p.Review != 0 {
		return p.Review
	}
	return t.Event.Seq
}

// verdictsLost withholds dismissed for every approval or request for changes
// that stood before the event and doesn't after it: what a branch rule
// dismisses as the head moves.
func verdictsLost() Rule {
	return before(func(ctx context.Context, t *Tick, _ eventlog.Payload) (After, error) {
		stood, err := t.Pulls.StandingVerdicts(ctx)
		if err != nil {
			return nil, fmt.Errorf("verdicts lost: %w", err)
		}
		if len(stood) == 0 {
			return nil, nil
		}
		return func(ctx context.Context) error {
			stand, err := t.Pulls.StandingVerdicts(ctx)
			if err != nil {
				return fmt.Errorf("verdicts lost: %w", err)
			}
			for _, v := range slices.DeleteFunc(stood, func(v prproj.StandingVerdict) bool { return slices.Contains(stand, v) }) {
				if err := t.Owe(ctx, Notice{Action: "dismissed", To: Repository(v.Repo), Withheld: reviewStale}); err != nil {
					return err
				}
			}
			return nil
		}, nil
	})
}
