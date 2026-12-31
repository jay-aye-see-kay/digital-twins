package prdb

import (
	"context"
	"database/sql"
	"fmt"
)

// PullState is a pull request as the webhook rules compare it, before an
// event and after (internal/webhook, docs/webhooks.md): as the state has
// it, read for no viewer, so what a consistency setting hides from a read
// (lag.go) shows here.
type PullState struct {
	ID, RepoID          int64
	Number              int
	Title               string
	Body                *string
	BaseBranch, BaseSHA string
	HeadBranch, HeadSHA string
	HeadDeleted         bool
	// AutoMerge says auto-merge is enabled.
	AutoMerge bool
	// Milestone is the number of the milestone it is in, 0 for none.
	Milestone int
}

// PullStateFilter picks pull requests, open or not. Each field set narrows it.
type PullStateFilter struct {
	ID int64
	// Repo is "owner/name", and Number, Label and Milestone are the
	// repository's.
	Repo string
	// Owner keeps those in the repositories of the organisation or user, by login.
	Owner     string
	Number    int
	Label     string
	Milestone int
	// Assignee keeps those assigned to the user, by login.
	Assignee string
	// Open keeps the open ones.
	Open bool
	// MergedBy keeps those that the write of that sequence merged, whether it names them or
	// brought their commits into their base.
	MergedBy int64
}

// PullStates are the pull requests the filter picks, by repository and number.
func (r *Reader) PullStates(ctx context.Context, f PullStateFilter) ([]PullState, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read pull request states: %w", err)
	}
	where, args := "1", []any(nil)
	add := func(cond string, arg any) {
		where += " AND " + cond
		args = append(args, arg)
	}
	if f.ID != 0 {
		add(`p.id = ?`, f.ID)
	}
	if f.Repo != "" {
		add(`r.full_name_key = ?`, key(f.Repo))
	}
	if f.Owner != "" {
		add(`r.owner_id = (SELECT id FROM actors WHERE login_key = ?)`, key(f.Owner))
	}
	if f.Number != 0 {
		add(`p.number = ?`, f.Number)
	}
	if f.Label != "" {
		add(`EXISTS (SELECT 1 FROM issue_labels il JOIN labels l ON l.id = il.label_id WHERE il.issue_id = i.id AND l.name_key = ?)`, key(f.Label))
	}
	if f.Milestone != 0 {
		add(`i.milestone_id = (SELECT m.id FROM milestones m WHERE m.repo_id = p.repo_id AND m.number = ?)`, f.Milestone)
	}
	if f.Assignee != "" {
		add(`EXISTS (SELECT 1 FROM issue_assignees ia JOIN actors a ON a.id = ia.user_id WHERE ia.issue_id = i.id AND a.login_key = ?)`, key(f.Assignee))
	}
	if f.MergedBy != 0 {
		add(`i.id IN (SELECT issue_id FROM issue_events WHERE seq = ? AND kind = '`+evMerged+`')`, f.MergedBy)
	}
	if f.Open {
		add(`i.state = ?`, "open")
	}
	return queryAll(ctx, db, func(rows *sql.Rows) (PullState, error) {
		var (
			s               PullState
			body, base, sha sql.NullString
		)
		if err := rows.Scan(&s.ID, &s.RepoID, &s.Number, &s.Title, &body, &s.BaseBranch, &base, &s.HeadBranch, &sha, &s.HeadDeleted, &s.AutoMerge, &s.Milestone); err != nil {
			return s, err
		}
		if !base.Valid || !sha.Valid {
			return s, fmt.Errorf("%w: pull request %d has no head or base commit", ErrInconsistent, s.ID)
		}
		s.Body, s.BaseSHA, s.HeadSHA = optional(body), base.String, sha.String
		return s, nil
	}, `SELECT p.id, p.repo_id, p.number, i.title, i.body, p.base_branch, p.base_sha, p.head_branch, p.head_sha, p.head_deleted,
			EXISTS (SELECT 1 FROM auto_merges am WHERE am.pull_id = p.id),
			COALESCE((SELECT m.number FROM milestones m WHERE m.id = i.milestone_id), 0)
		FROM pulls p JOIN issues i ON i.pull_id = p.id JOIN repos r ON r.id = p.repo_id
		WHERE `+where+` ORDER BY p.repo_id, p.number`, args...)
}
