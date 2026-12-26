package prproj

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// What the webhook rules read of plain issues, labels and milestones
// (internal/webhook, docs/webhooks.md): as the projection has it, for no
// viewer, as PullStates.

// IssueState is a plain issue as the webhook rules compare it, before an event
// and after.
type IssueState struct {
	ID, RepoID  int64
	Number      int
	Title       string
	Body        *string
	State       prdomain.State
	StateReason prdomain.StateReason
	Assignees   int
	// Milestone is its milestone's number and TypeID its type's database ID, 0
	// for none.
	Milestone int
	TypeID    int64
}

// Planning is the issue's planning status.
func (s IssueState) Planning() PlanningStatus {
	return PlanningOf(s.State, s.StateReason, s.Assignees)
}

// PlanningStatus is a planning status of an issue, one of an organisation's
// defaults.
type PlanningStatus struct {
	ID             int
	Name, Category string
}

// PlanningOf is a plain issue's planning status, the organisation's default
// statuses as the lab's Free-plan organisation has them (captured 2026-12-03,
// issues-rest and new-repos). Closed, it follows the state reason: Done,
// Not planned or Duplicate. Open, it is Todo with an assignee and Backlog
// without: every capture fits that, but which change moves it is believed,
// not known (GitHub may set Todo on the first assignment and leave it).
func PlanningOf(state prdomain.State, reason prdomain.StateReason, assignees int) PlanningStatus {
	switch {
	case state != prdomain.Open && reason == prdomain.NotPlanned:
		return PlanningStatus{6, "Not planned", "not_planned"}
	case state != prdomain.Open && reason == prdomain.Duplicate:
		return PlanningStatus{7, "Duplicate", "duplicate"}
	case state != prdomain.Open:
		return PlanningStatus{5, "Done", "completed"}
	case assignees > 0:
		return PlanningStatus{3, "Todo", "planned"}
	}
	return PlanningStatus{2, "Backlog", "backlog"}
}

// IssueStateFilter picks plain issues, open or not. Each field set narrows it.
type IssueStateFilter struct {
	ID int64
	// Repo is "owner/name", and Number, Label and Milestone are the
	// repository's.
	Repo string
	// Owner keeps those in the repositories of the organisation or user, by login.
	Owner     string
	Number    int
	Label     string
	Milestone int
	TypeID    int64
	// Assignee keeps those assigned to the user, by login.
	Assignee string
	// ClosedBy keeps the open ones that the body of the pull request of that
	// number of ClosedByRepo says it closes, once merged into the default branch.
	ClosedByRepo string
	ClosedBy     int
}

// IssueStates are the plain issues the filter picks, by repository and number.
func (r *Reader) IssueStates(ctx context.Context, f IssueStateFilter) ([]IssueState, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read issue states: %w", err)
	}
	where, args := "i.pull_id IS NULL", []any(nil)
	add := func(cond string, arg ...any) {
		where += " AND " + cond
		args = append(args, arg...)
	}
	if f.ID != 0 {
		add(`i.id = ?`, f.ID)
	}
	if f.Repo != "" {
		add(`r.full_name_key = ?`, key(f.Repo))
	}
	if f.Owner != "" {
		add(`r.owner_id = (SELECT id FROM actors WHERE login_key = ?)`, key(f.Owner))
	}
	if f.Number != 0 {
		add(`i.number = ?`, f.Number)
	}
	if f.Label != "" {
		add(`EXISTS (SELECT 1 FROM issue_labels il JOIN labels l ON l.id = il.label_id WHERE il.issue_id = i.id AND l.name_key = ?)`, key(f.Label))
	}
	if f.Milestone != 0 {
		add(`m.number = ?`, f.Milestone)
	}
	if f.TypeID != 0 {
		add(`i.type_id = ?`, f.TypeID)
	}
	if f.Assignee != "" {
		add(`EXISTS (SELECT 1 FROM issue_assignees ia JOIN actors a ON a.id = ia.user_id WHERE ia.issue_id = i.id AND a.login_key = ?)`, key(f.Assignee))
	}
	if f.ClosedBy != 0 {
		add(`i.state = 'open' AND EXISTS (SELECT 1 FROM closing_refs cr JOIN pulls p ON p.id = cr.pull_id JOIN repos pr ON pr.id = p.repo_id
			WHERE cr.issue_id = i.id AND pr.full_name_key = ? AND p.number = ? AND `+closingLinked+`)`, key(f.ClosedByRepo), f.ClosedBy)
	}
	return queryAll(ctx, db, func(rows *sql.Rows) (IssueState, error) {
		var (
			s             IssueState
			body          sql.NullString
			state, reason string
		)
		if err := rows.Scan(&s.ID, &s.RepoID, &s.Number, &s.Title, &body, &state, &reason, &s.Assignees, &s.Milestone, &s.TypeID); err != nil {
			return s, scanErr(err)
		}
		s.Body, s.State, s.StateReason = optional(body), prdomain.State(state), prdomain.StateReason(reason)
		return s, nil
	}, `SELECT i.id, i.repo_id, i.number, i.title, i.body, i.state, COALESCE(i.state_reason, ''),
			(SELECT COUNT(*) FROM issue_assignees ia WHERE ia.issue_id = i.id), COALESCE(m.number, 0), COALESCE(i.type_id, 0)
		FROM issues i JOIN repos r ON r.id = i.repo_id LEFT JOIN milestones m ON m.id = i.milestone_id
		WHERE `+where+` ORDER BY i.repo_id, i.number`, args...)
}

// LabelState is a repository's label by its name, or ErrNotFound.
func (r *Reader) LabelState(ctx context.Context, repo, name string) (Label, error) {
	e, err := r.env(ctx, "")
	if err != nil {
		return Label{}, err
	}
	repoID, err := one[int64](ctx, e.db, `SELECT id FROM repos WHERE full_name_key = ?`, key(repo))
	if err != nil {
		return Label{}, err
	}
	all, err := e.labels(ctx, repoID, repo, `FROM labels l WHERE l.repo_id = ? AND l.name_key = ?`, repoID, key(name))
	if err != nil {
		return Label{}, err
	}
	if len(all) == 0 {
		return Label{}, fmt.Errorf("%w: label %q in %s", ErrNotFound, name, repo)
	}
	return all[0], nil
}

// MilestoneState is a repository's milestone by its number, or ErrNotFound.
func (r *Reader) MilestoneState(ctx context.Context, repo string, number int) (Milestone, error) {
	e, err := r.env(ctx, "")
	if err != nil {
		return Milestone{}, err
	}
	type row struct{ repo, id int64 }
	found, err := queryAll(ctx, e.db, func(rows *sql.Rows) (row, error) {
		var x row
		return x, scanErr(rows.Scan(&x.repo, &x.id))
	}, `SELECT m.repo_id, m.id FROM milestones m JOIN repos r ON r.id = m.repo_id WHERE r.full_name_key = ? AND m.number = ?`, key(repo), number)
	if err != nil {
		return Milestone{}, err
	}
	if len(found) == 0 {
		return Milestone{}, fmt.Errorf("%w: milestone %d in %s", ErrNotFound, number, repo)
	}
	m, err := e.milestone(ctx, IssueRef{RepoID: found[0].repo, Repo: repo}, found[0].id)
	if err != nil {
		return Milestone{}, err
	}
	return *m, nil
}
