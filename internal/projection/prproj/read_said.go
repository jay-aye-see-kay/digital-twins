package prproj

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// What the webhook rules read of what is said on issues and pull requests
// (internal/webhook, docs/webhooks.md): as the projection has it, for no
// viewer, as PullStates.

// SaidBody is the text of an issue comment, a review or a review comment: ""
// for a review without one.
func (r *Reader) SaidBody(ctx context.Context, on prdomain.Subject, id int64) (string, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return "", fmt.Errorf("read the text of %s %d: %w", on, id, err)
	}
	query, ok := map[prdomain.Subject]string{
		prdomain.OnIssueComment:  `SELECT body FROM issue_comments WHERE id = ?`,
		prdomain.OnReview:        `SELECT coalesce(body, '') FROM reviews WHERE id = ?`,
		prdomain.OnReviewComment: `SELECT body FROM review_comments WHERE id = ?`,
	}[on]
	if !ok {
		return "", fmt.Errorf("%w: a text on %q", ErrInconsistent, on)
	}
	bodies, err := queryAll(ctx, db, func(rows *sql.Rows) (string, error) {
		var body string
		return body, scanErr(rows.Scan(&body))
	}, query, id)
	if err != nil {
		return "", err
	}
	if len(bodies) == 0 {
		return "", fmt.Errorf("%w: %s %d", ErrNotFound, on, id)
	}
	return bodies[0], nil
}

// CommentsOfReview are the IDs of a review's comments, in the order they were
// made.
func (r *Reader) CommentsOfReview(ctx context.Context, review int64) ([]int64, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the comments of review %d: %w", review, err)
	}
	return queryAll(ctx, db, func(rows *sql.Rows) (int64, error) {
		var id int64
		return id, scanErr(rows.Scan(&id))
	}, `SELECT id FROM review_comments WHERE review_id = ? ORDER BY id`, review)
}

// StandingVerdict is an approval or a request for changes that isn't
// dismissed, and the repository it is in.
type StandingVerdict struct{ Review, Repo int64 }

// StandingVerdicts are every one, by review.
func (r *Reader) StandingVerdicts(ctx context.Context) ([]StandingVerdict, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read standing verdicts: %w", err)
	}
	return queryAll(ctx, db, func(rows *sql.Rows) (StandingVerdict, error) {
		var v StandingVerdict
		return v, scanErr(rows.Scan(&v.Review, &v.Repo))
	}, `SELECT v.id, p.repo_id FROM reviews v JOIN pulls p ON p.id = v.pull_id
		WHERE v.state IN ('approved', 'changes_requested') AND v.dismissed = 0 ORDER BY v.id`)
}
