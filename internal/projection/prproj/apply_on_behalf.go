package prproj

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The teams a review was made on behalf of (card 130b,
// PullRequestReview.onBehalfOf): the teams asked to review the pull request
// when the review was submitted that the reviewer is in, directly or through
// a child team (GitHub's team membership). Recorded at submission, so a
// request removed or a membership changed later doesn't change it.
//
// believed: the schema's "A list of teams that this review was made on
// behalf of" and the review request rules; no capture submits a review while
// a team is asked.
//
// The review then ends the request of each of those teams its author is in
// directly (card 195, docs/domain-pull-requests.md#a-teams-request), with no
// event of its own. The cases whose effect isn't known (P24) leave the team
// asked: only a seed makes them, as the API refuses them
// (reviewwrite.TeamAsked).

// onBehalfFeature is card 130b's: the teams a review was made for.
func onBehalfFeature() feature {
	return feature{Name: "reviews on behalf of teams", Tables: onBehalfTables()}
}

// onBehalfTables are the teams of each submitted review.
func onBehalfTables() []string {
	return []string{
		`CREATE TABLE review_teams (
		review_id INTEGER NOT NULL REFERENCES reviews (id) ON DELETE CASCADE,
		team_id INTEGER NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
		PRIMARY KEY (review_id, team_id)
	) STRICT, WITHOUT ROWID`,
	}
}

// memberOfAsked is whether user, an SQL expression of an actor's ID, is a
// member of the team that tr, a row of pull_team_review_requests, asks, or of
// one of its descendants. Only users are in teams: an App's bot never is.
func memberOfAsked(user string) string {
	return `EXISTS (
			WITH RECURSIVE sub (id) AS (SELECT tr.team_id UNION ALL SELECT c.id FROM teams c JOIN sub ON c.parent_id = sub.id)
			SELECT 1 FROM team_members tm WHERE tm.team_id IN (SELECT id FROM sub) AND tm.user_id = ` + user + `)`
}

// runOnBehalf is the on_behalf_of system: a review_submitted records the
// asked teams the reviewer is in, and then ends their requests as the domain
// does (ReviewSubmitted.apply).
func runOnBehalf(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
	p, ok := ev.Payload.(prdomain.ReviewSubmitted)
	if !ok {
		return nil
	}
	if err := exec(ctx, tx, `INSERT OR IGNORE INTO review_teams (review_id, team_id)
		SELECT rv.id, tr.team_id FROM reviews rv JOIN pull_team_review_requests tr ON tr.pull_id = rv.pull_id
		WHERE rv.submitted_seq = ? AND `+memberOfAsked("rv.author_id"), ev.Seq); err != nil || p.Reply() {
		return err
	}
	return exec(ctx, tx, `DELETE FROM pull_team_review_requests AS tr WHERE EXISTS (
		SELECT 1 FROM reviews rv JOIN issues i ON i.pull_id = rv.pull_id
			JOIN team_members tm ON tm.user_id = rv.author_id JOIN teams t ON t.id = tm.team_id
		WHERE rv.submitted_seq = ? AND rv.pull_id = tr.pull_id AND tm.team_id = tr.team_id
			AND i.author_id IS NOT rv.author_id AND NOT t.review_enabled)`, ev.Seq)
}

// TeamReviewed says whether a review of the pull request was made on behalf of
// the team with the slug, where the viewer may see it.
func (r *Reader) TeamReviewed(ctx context.Context, v Viewer, pullID int64, slug string) (bool, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return false, err
	}
	if _, err := e.requirePull(ctx, pullID); err != nil {
		return false, err
	}
	args := append([]any{pullID, key(slug)}, orgproj.TeamVisibleArgs(ctx, v)...)
	var is bool
	if err := e.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM review_teams rt JOIN reviews rv ON rv.id = rt.review_id
		JOIN teams t ON t.id = rt.team_id WHERE rv.pull_id = ? AND t.slug_key = ? AND `+orgproj.TeamVisible+`)`, args...).Scan(&is); err != nil {
		return false, fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	return is, nil
}

// ReviewTeams lists the teams a review was made on behalf of that the viewer
// may see, by ID (believed, as a team's other lists).
func (r *Reader) ReviewTeams(ctx context.Context, v Viewer, reviewID int64, page projection.PageArgs) (projection.Paged[orgproj.Team], error) {
	rv, err := r.ReviewByID(ctx, v, reviewID) // the viewer must see it
	if err != nil {
		return projection.Paged[orgproj.Team]{}, err
	}
	e, err := r.env(ctx, v)
	if err != nil {
		return projection.Paged[orgproj.Team]{}, err
	}
	paged, err := projection.Paginate(ctx, e.db, projection.Spec[int64]{
		Select: `rt.team_id`, From: `FROM review_teams rt JOIN teams t ON t.id = rt.team_id`,
		Where: []string{`rt.review_id = ?`, orgproj.TeamVisible},
		Args:  append([]any{rv.ID}, orgproj.TeamVisibleArgs(ctx, v)...),
		ID:    `rt.team_id`, Page: page,
		Scan: func(scan func(dest ...any) error) (int64, error) {
			var id int64
			return id, scanErr(scan(&id))
		},
	})
	if err != nil {
		return projection.Paged[orgproj.Team]{}, fmt.Errorf("list review teams: %w", err)
	}
	return mapPaged(paged, func(id int64) (orgproj.Team, error) {
		t, err := r.org.TeamByID(ctx, v, id)
		if err != nil {
			return t, fmt.Errorf("review team: %w", err)
		}
		return t, nil
	})
}
