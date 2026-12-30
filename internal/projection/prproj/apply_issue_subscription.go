package prproj

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Card 101: the applies of an issue's thread subscriptions.
// issue_subscription_set is a viewer's own change (updateSubscription); the
// causes' implicit subscriptions (the author, commenters, assignees,
// mentioned users, and a pull request's reviewers and requested reviewers) are written with their causes' applies, in this file's
// subscribeIssue (none of them bumps: no capture shows one moving an
// updated_at, and a repository's watch doesn't bump the repository).

// subscribeIssue records that the user is subscribed to the issue's
// conversation, when the cause that made them subscribe happened. A user
// ignoring the thread keeps their ignore (the causes don't override it:
// believed, as GitHub's ignore is the user's own setting).
func subscribeIssue(ctx context.Context, tx projection.Tx, issueID, user int64, ev eventlog.Event) error {
	return exec(ctx, tx, `INSERT INTO issue_subscriptions (issue_id, user_id, state, created_at)
		VALUES (?, ?, 'subscribed', ?)
		ON CONFLICT (issue_id, user_id) DO NOTHING`, issueID, user, ts(ev))
}

// subscribeLogin is subscribeIssue for a pull request's causes (card 129):
// a submitted review (a reply in a thread is one) subscribes its author, and
// a review request subscribes the user asked (believed, from GitHub's docs
// on subscriptions: reviewing a pull request and having your review
// requested subscribe you). A team's request subscribes no one here: which
// members GitHub subscribes isn't known.
func subscribeLogin(ctx context.Context, tx projection.Tx, ev eventlog.Event, repo string, number int, login string) error {
	issue, err := issueIDOf(ctx, tx, repo, number)
	if err != nil {
		return err
	}
	user, err := actorIDOf(ctx, tx, login)
	if err != nil {
		return err
	}
	return subscribeIssue(ctx, tx, issue, user, ev)
}

// applyIssueSubscriptionSet watches, ignores or unsubscribes the viewer to
// the issue's thread (prdomain.IssueSubscriptionSet).
func applyIssueSubscriptionSet(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.IssueSubscriptionSet) error {
	id, err := issueIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	user, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	if p.State == orgdomain.Unsubscribed {
		// Idempotent: the domain keeps no subscriptions, so can't say the
		// row is there (a mention may have made it).
		return exec(ctx, tx, `DELETE FROM issue_subscriptions WHERE issue_id = ? AND user_id = ?`, id, user)
	}
	return execOne(ctx, tx, `INSERT INTO issue_subscriptions (issue_id, user_id, state, created_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (issue_id, user_id) DO UPDATE SET state = excluded.state, created_at = excluded.created_at`,
		id, user, string(p.State), ts(ev))
}

// subscriptionFeature is card 101's: a viewer's subscription to a thread.
func subscriptionFeature() feature {
	return feature{
		Name:   "thread subscriptions",
		Tables: subscriptionTables(),
		Writes: map[eventlog.Type]projection.Write{
			prdomain.TypeIssueSubscriptionSet: projection.Checked(checkIssueSubscriptionSet, applyIssueSubscriptionSet),
		},
		Bumps: subscriptionBumpRules(),
	}
}

// subscriptionBumpRules are card 101's rules: a thread
// subscription moves nothing (believed: no capture shows one moving an
// updated_at, and a repository's watch doesn't bump the repository's).
func subscriptionBumpRules() map[eventlog.Type]rule {
	const why = "domain-issues.md updatedAt: a thread subscription"
	return map[eventlog.Type]rule{
		prdomain.TypeIssueSubscriptionSet: none(projection.Believed, why),
	}
}

// Subscription is a user's thread subscription to an issue.
type Subscription struct {
	State     orgdomain.Subscription
	CreatedAt time.Time
}

// IssueSubscription is the viewer's thread subscription to the issue: nil
// if they neither watch nor ignore it (the issue must be one the viewer can
// read; bind the viewer first, as every read does).
func (r *Reader) IssueSubscription(ctx context.Context, v Viewer, issueID int64) (*Subscription, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return nil, err
	}
	if _, err := e.requireIssue(ctx, issueID); err != nil {
		return nil, err
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (Subscription, error) {
		var state, at string
		if err := rows.Scan(&state, &at); err != nil {
			return Subscription{}, scanErr(err)
		}
		t, err := parseTime(at, "issue subscription created_at", issueID)
		return Subscription{State: orgdomain.Subscription(state), CreatedAt: t}, err
	}, `SELECT s.state, s.created_at FROM issue_subscriptions s
		JOIN actors a ON a.id = s.user_id WHERE s.issue_id = ? AND a.login_key = ?`, issueID, key(string(v)))
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0], nil
}

// IssueParticipants lists the issue's participants: its author, its
// commenters, its assignees and who closed, reopened or merged it, and for
// a pull request whoever submitted a review (card 130: a review's comments
// are its author's), once each, in the order they first took part (the
// author first; believed, from the GitHub web page's order). Captured: the
// totals for an author alone (1), with an assignee (2) and after another
// user closed it (2); a pull request's reviewers are believed.
func (r *Reader) IssueParticipants(ctx context.Context, v Viewer, issueID int64, page projection.PageArgs) (projection.Paged[orgproj.Account], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return projection.Paged[orgproj.Account]{}, err
	}
	if _, err := e.requireIssue(ctx, issueID); err != nil {
		return projection.Paged[orgproj.Account]{}, err
	}
	ids, err := queryAll(ctx, e.db, func(rows *sql.Rows) (int64, error) {
		var id int64
		return id, scanErr(rows.Scan(&id))
	}, `SELECT user_id FROM (
			SELECT author_id AS user_id, 0 AS at FROM issues WHERE id = ?1
			UNION ALL SELECT user_id, seq AS at FROM issue_assignees WHERE issue_id = ?1
			UNION ALL SELECT author_id AS user_id, id AS at FROM issue_comments WHERE issue_id = ?1
			UNION ALL SELECT actor_id AS user_id, seq AS at FROM issue_events WHERE issue_id = ?1 AND kind IN ('closed', 'reopened', 'merged')
			UNION ALL SELECT author_id AS user_id, submitted_seq AS at FROM reviews
				WHERE pull_id = (SELECT pull_id FROM issues WHERE id = ?1) AND submitted_seq IS NOT NULL
		) GROUP BY user_id ORDER BY MIN(at), user_id`, issueID)
	if err != nil {
		return projection.Paged[orgproj.Account]{}, fmt.Errorf("issue participants: %w", err)
	}
	accounts := make([]orgproj.Account, len(ids))
	for i, id := range ids {
		if accounts[i], err = e.account(ctx, id); err != nil {
			return projection.Paged[orgproj.Account]{}, err
		}
	}
	return paginatePositions(accounts, page)
}
