package rest

import (
	"context"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// The payloads of what is said on an issue or a pull request: reviews, review
// comments, threads and issue comments.

func aboutSaid(p webhook.Payload) (webhook.AboutSaid, error) {
	about, ok := p.About.(webhook.AboutSaid)
	if !ok {
		return about, fmt.Errorf("%w: %s about a %T", ErrRepresentation, p.Event, p.About)
	}
	return about, nil
}

// saidChanges is an edit's changes: the text it had.
func saidChanges(o *obj, p webhook.Payload, about webhook.AboutSaid) *obj {
	return o.setIf(p.Action == actionEdited, "changes", newObj().set("body", newObj().set("from", about.Was)))
}

// payloadPull sets the pull request something is said on, as REST's list has
// it: no counts and no merge state.
func (s *service) payloadPull(ctx context.Context, x *exchange, o *obj, ref prproj.PullRef) (*obj, error) {
	pr, err := s.pulls.PullByID(ctx, x.viewer, ref.ID)
	if err != nil {
		return nil, fmt.Errorf("payload pull request: %w", err)
	}
	pull, err := s.pullObj(ctx, x, x.viewer, pr, false)
	if err != nil {
		return nil, err
	}
	return o.set("pull_request", pull), nil
}

// pullRequestReviewPayload is a review as REST has it, but for what GitHub's
// schemas and published samples have otherwise: its state in lower case, a
// null body where there is none, and updated_at (docs/webhooks.md, open
// question W29).
func pullRequestReviewPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, err := aboutSaid(p)
	if err != nil {
		return nil, err
	}
	r, err := s.pulls.ReviewByID(ctx, x.viewer, about.ID)
	if err != nil {
		return nil, fmt.Errorf("payload review: %w", err)
	}
	review := x.review(r).set("state", strings.ToLower(string(r.State))).set("updated_at", timestamp(r.UpdatedAt))
	if r.Body == "" {
		review.set("body", nil)
	}
	return s.payloadPull(ctx, x, saidChanges(newObj(), p, about).set("review", review), r.PullRef)
}

func pullRequestReviewCommentPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, err := aboutSaid(p)
	if err != nil {
		return nil, err
	}
	c, err := s.pulls.ReviewCommentByID(ctx, x.viewer, about.ID)
	if err != nil {
		return nil, fmt.Errorf("payload review comment: %w", err)
	}
	comment, err := s.reviewComment(ctx, x, x.viewer, c, true)
	if err != nil {
		return nil, err
	}
	return s.payloadPull(ctx, x, saidChanges(newObj(), p, about).set("comment", comment), c.PullRef)
}

// pullRequestReviewThreadPayload is a thread: REST has none, so its own members
// are only the node ID GraphQL has, and its comments, oldest first.
func pullRequestReviewThreadPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, err := aboutSaid(p)
	if err != nil {
		return nil, err
	}
	t, err := s.pulls.ThreadByID(ctx, x.viewer, about.ID)
	if err != nil {
		return nil, fmt.Errorf("payload thread: %w", err)
	}
	o, err := s.payloadPull(ctx, x, newObj(), t.PullRef)
	if err != nil {
		return nil, err
	}
	comments := []*obj{}
	for page := childPage(); ; {
		got, err := s.pulls.ThreadComments(ctx, x.viewer, t.ID, page)
		if err != nil {
			return nil, fmt.Errorf("payload thread: %w", err)
		}
		for _, c := range got.Items {
			comment, err := s.reviewComment(ctx, x, x.viewer, c, true)
			if err != nil {
				return nil, err
			}
			comments = append(comments, comment)
		}
		if !got.HasNext {
			break
		}
		page.After = got.Cursors[len(got.Cursors)-1]
	}
	return o.set("thread", newObj().set("node_id", t.NodeID()).set("comments", comments)), nil
}

func issueCommentPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, err := aboutSaid(p)
	if err != nil {
		return nil, err
	}
	c, err := s.pulls.IssueCommentByID(ctx, x.viewer, about.ID)
	if err != nil {
		return nil, fmt.Errorf("payload comment: %w", err)
	}
	comment, err := s.issueComment(ctx, x, x.viewer, c)
	if err != nil {
		return nil, err
	}
	is, err := s.pulls.IssueByID(ctx, x.viewer, c.IssueRef.ID)
	if err != nil {
		return nil, fmt.Errorf("payload issue: %w", err)
	}
	issue, err := s.issueObj(ctx, x, x.viewer, is)
	if err != nil {
		return nil, err
	}
	return saidChanges(newObj(), p, about).set("issue", issue).set("comment", comment), nil
}

func commitCommentPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, err := aboutSaid(p)
	if err != nil {
		return nil, err
	}
	c, err := s.pulls.CommitCommentByID(ctx, x.viewer, about.ID)
	if err != nil {
		return nil, fmt.Errorf("payload commit comment: %w", err)
	}
	comment, err := s.commitComment(ctx, x, x.viewer, c)
	if err != nil {
		return nil, err
	}
	return newObj().set("comment", comment), nil
}
