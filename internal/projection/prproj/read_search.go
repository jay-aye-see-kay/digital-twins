package prproj

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The reads for issue search (card 098): every issue and pull request the
// search index holds and the viewer can read, with what the qualifiers and
// the text read of it. The search itself (the query, the match and the order)
// is internal/github/search's; the twin's world is small, so, as for
// repository search (orgproj.SearchableRepos), it reads every candidate and
// filters in Go.

// SearchIssue is an issue or a pull request's issue facet as search sees it:
// the issue as the viewer reads it, with the names the label:, assignee:,
// mentions: and in:comments qualifiers match.
type SearchIssue struct {
	Issue
	// Labels are the label names, Assignees and Mentions the logins, and
	// CommentBodies the issue comments' text, in the order they were added.
	Labels, Assignees, Mentions, CommentBodies []string
	// RequestedReviewers are the logins asked to review, directly or through
	// a team visible to the viewer. Populated only for review-requested: searches.
	RequestedReviewers []string
	// TypeName is the issue type's name, "" for none.
	TypeName string
}

// SearchAs is how a search reads its candidates.
type SearchAs struct {
	// Facets says that a pull request is found as an issue, as over REST, which
	// shows one to a token with issues:read alone.
	Facets bool
	// ReviewRequests says to read who is asked to review.
	ReviewRequests bool
}

// SearchableIssues is every issue and pull request in the repositories the
// viewer can read that the index has caught up with, by ID. An issue enters
// the index search_visible_at: the time it was opened plus the consistency
// setting search_delay as it was then (issueSearchVisibleAt), a rule of the
// read like the delayed updatedAt's, so a read before it doesn't find the
// issue and one after does. Edits are searchable at once: the twin keeps no
// earlier version of an issue to show instead.
//
// An App's token finds nothing in a private repository that its permissions don't show
// (docs/domain-issues.md#search): the search takes none itself.
func (r *Reader) SearchableIssues(ctx context.Context, v Viewer, as SearchAs) ([]SearchIssue, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return nil, err
	}
	shown := issuesShown(ctx, v)
	if as.Facets {
		shown = issueFacetsShown(ctx, v)
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (issueRow, error) { return scanIssue(rows.Scan) },
		`SELECT `+issueColumns+` `+issueFrom+` WHERE `+orgproj.RepoVisible+` AND `+shown+` AND i.search_visible_at <= `+projection.ReadNow+` ORDER BY i.id`,
		orgproj.AccessKey(ctx, v))
	if err != nil {
		return nil, err
	}
	labels, err := e.namesByIssue(ctx, `SELECT il.issue_id, l.name FROM issue_labels il JOIN labels l ON l.id = il.label_id ORDER BY il.seq, l.id`)
	if err != nil {
		return nil, err
	}
	assignees, err := e.namesByIssue(ctx, `SELECT ia.issue_id, a.login FROM issue_assignees ia JOIN actors a ON a.id = ia.user_id ORDER BY ia.pos, a.id`)
	if err != nil {
		return nil, err
	}
	mentions, err := e.namesByIssue(ctx, `SELECT im.issue_id, a.login FROM issue_mentions im JOIN actors a ON a.id = im.user_id ORDER BY im.seq, a.id`)
	if err != nil {
		return nil, err
	}
	comments, err := e.namesByIssue(ctx, `SELECT c.issue_id, c.body FROM issue_comments c ORDER BY c.id`)
	if err != nil {
		return nil, err
	}
	types, err := e.namesByIssue(ctx, `SELECT i.id, t.name FROM issues i JOIN issue_types t ON t.id = i.type_id`)
	if err != nil {
		return nil, err
	}
	var reviewers map[int64][]string
	if as.ReviewRequests {
		reviewers, err = e.requestedReviewersByPull(ctx, v)
		if err != nil {
			return nil, err
		}
	}
	out := make([]SearchIssue, len(rows))
	for i, row := range rows {
		is, err := e.issue(ctx, row)
		if err != nil {
			return nil, err
		}
		out[i] = SearchIssue{Issue: is, Labels: labels[is.ID], Assignees: assignees[is.ID], Mentions: mentions[is.ID], CommentBodies: comments[is.ID]}
		if is.Pull != nil {
			out[i].RequestedReviewers = reviewers[is.Pull.ID]
		}
		if t := types[is.ID]; len(t) > 0 {
			out[i].TypeName = t[0]
		}
	}
	return out, nil
}

// SearchIssueRollupState reads the current head's rollup in the base
// repository, as PullRequest.statusCheckRollup does (including for forks).
// A plain issue (nil pull) or a pull without checks or statuses has no state.
func (r *Reader) SearchIssueRollupState(ctx context.Context, v Viewer, pull *Pull) (RollupState, error) {
	if pull == nil {
		return "", nil
	}
	ru, err := r.Rollup(ctx, v, pull.RepoID, pull.HeadSHA)
	if err != nil || ru.Empty() {
		return "", err
	}
	return ru.State()
}

// requestedReviewersByPull indexes current direct and visible team requests
// (believed). A parent's membership includes its child teams, as on team reads,
// but an author cannot be asked to review their own pull request. A search never
// matches a hidden repository because its issues aren't candidates.
func (e *env) requestedReviewersByPull(ctx context.Context, v Viewer) (map[int64][]string, error) {
	return e.namesByIssue(ctx, `WITH RECURSIVE requested_teams(pull_id, team_id) AS (
		SELECT rr.pull_id, rr.team_id FROM pull_team_review_requests rr JOIN teams t ON t.id = rr.team_id
		WHERE `+orgproj.TeamVisible+`
		UNION
		SELECT rt.pull_id, t.id FROM requested_teams rt JOIN teams t ON t.parent_id = rt.team_id
	)
	SELECT rr.pull_id, a.login FROM pull_review_requests rr JOIN actors a ON a.id = rr.user_id
	UNION
	SELECT rt.pull_id, a.login FROM requested_teams rt JOIN team_members tm ON tm.team_id = rt.team_id
	JOIN actors a ON a.id = tm.user_id JOIN issues i ON i.pull_id = rt.pull_id
	WHERE tm.user_id <> i.author_id
	ORDER BY 1, 2`, orgproj.TeamVisibleArgs(ctx, v)...)
}

// namesByIssue runs a query of (issue ID, text) rows and groups the texts by
// issue, in the query's order.
func (e *env) namesByIssue(ctx context.Context, query string, args ...any) (map[int64][]string, error) {
	type pair struct {
		issue int64
		text  string
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (pair, error) {
		var p pair
		return p, scanErr(rows.Scan(&p.issue, &p.text))
	}, query, args...)
	if err != nil {
		return nil, err
	}
	out := map[int64][]string{}
	for _, p := range rows {
		out[p.issue] = append(out[p.issue], p.text)
	}
	return out, nil
}

// SearchableLabels is the labels of the repository with the database ID, by
// ID, as the viewer reads them, or ErrNotFound if there is no such
// repository or the viewer can't read it: what a label search covers.
func (r *Reader) SearchableLabels(ctx context.Context, v Viewer, repoID int64) ([]Label, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return nil, err
	}
	visible, err := queryAll(ctx, e.db, func(rows *sql.Rows) (int64, error) {
		var id int64
		return id, scanErr(rows.Scan(&id))
	}, `SELECT r.id FROM repos r JOIN actors o ON o.id = r.owner_id`+orgproj.ViewerJoin+` WHERE `+orgproj.RepoVisible+` AND r.id = ?`,
		orgproj.AccessKey(ctx, v), repoID)
	if err != nil {
		return nil, err
	}
	if len(visible) == 0 {
		return nil, fmt.Errorf("%w: repository %d", ErrNotFound, repoID)
	}
	rp, err := e.repo(ctx, repoID)
	if err != nil {
		return nil, err
	}
	all, err := e.labels(ctx, repoID, rp.FullName(), `FROM labels l WHERE l.repo_id = ? ORDER BY l.id`, repoID)
	if err != nil {
		return nil, err
	}
	return all, nil
}
