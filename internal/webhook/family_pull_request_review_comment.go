package webhook

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// pullRequestReviewComment is the pull_request_review_comment event. A comment
// is announced when its review is submitted: until then its author alone sees
// it.
func pullRequestReviewComment() Family {
	return Family{Event: "pull_request_review_comment", Causes: map[write.Type]Rule{
		prdomain.TypeReviewSubmitted: after(func(ctx context.Context, c *Cause, p prdomain.ReviewSubmitted) error {
			comments, err := c.Pulls.CommentsOfReview(ctx, submittedReview(c, p))
			if err != nil {
				return fmt.Errorf("%s: %w", c.event, err)
			}
			for _, id := range comments {
				if err := c.oweIn(ctx, p.Repo, Notice{Action: created, About: AboutSaid{ID: id}}); err != nil {
					return err
				}
			}
			return nil
		}),
		prdomain.TypeReviewCommentEdited: resaid(prdomain.OnReviewComment, func(p prdomain.ReviewCommentEdited) (string, int64, string) {
			return p.Repo, p.Comment, p.Body
		}),
		prdomain.TypeReviewCommentDeleted: unsaid(func(p prdomain.ReviewCommentDeleted) (string, int64) { return p.Repo, p.Comment }),
	}}
}
