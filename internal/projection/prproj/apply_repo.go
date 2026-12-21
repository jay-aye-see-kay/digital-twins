package prproj

import (
	"context"
	"database/sql"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

func applyLabelCreated(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p prdomain.LabelCreated) error {
	repoID, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `INSERT INTO labels (id, repo_id, name, name_key, color, description, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, ids.Child(ev.Seq, 1), repoID, p.Name, key(p.Name), p.ColorOrDefault(), null(p.Description), ts(ev), ts(ev))
}

// applyLabelDeleted marks the label deleted. The updated_at system then bumps
// the pull requests that carry it, and the deleted_labels system removes it
// (and, by cascade, from those pull requests) in the same tick.
func applyLabelDeleted(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p prdomain.LabelDeleted) error {
	repoID, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `UPDATE labels SET deleted = 1 WHERE repo_id = ? AND name_key = ?`, repoID, key(p.Label))
}

// applyLabelChanged changes the label; its updated_at is bumpRules'.
func applyLabelChanged(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p prdomain.LabelChanged) error {
	repoID, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	var name, nameKey any
	if p.Name != nil {
		name, nameKey = *p.Name, key(*p.Name)
	}
	var color, desc any
	if p.Color != nil {
		color = key(*p.Color)
	}
	if p.Description != nil {
		desc = null(*p.Description)
	}
	return execOne(ctx, tx, `UPDATE labels SET
			name = COALESCE(?, name),
			name_key = COALESCE(?, name_key),
			color = COALESCE(?, color),
			description = CASE WHEN ? THEN ? ELSE description END
		WHERE repo_id = ? AND name_key = ?`,
		name, nameKey, color, p.Description != nil, desc, repoID, key(p.Label))
}

func dueText(t *time.Time) any {
	if t == nil {
		return nil
	}
	return projection.FormatTime(*t)
}

func applyMilestoneCreated(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p prdomain.MilestoneCreated) error {
	repoID, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	creator, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	// The number only rises: a deleted milestone's is not used again.
	return execOne(ctx, tx, `INSERT INTO milestones (id, repo_id, number, title, description, state, due_on, creator_id, created_at, updated_at)
		VALUES (?1, ?2, (SELECT COALESCE(MAX(number), 0) + 1 FROM (SELECT number FROM milestones WHERE repo_id = ?2
			UNION ALL SELECT number FROM gone_milestones WHERE repo_id = ?2)), ?3, ?4, 'open', ?5, ?6, ?7, ?7)`,
		ev.Seq, repoID, p.Title, null(p.Description), dueText(p.DueOn), creator, ts(ev))
}

// applyMilestoneChanged changes the milestone (closed_at is the event's time
// when it closes); its updated_at is bumpRules'.
func applyMilestoneChanged(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p prdomain.MilestoneChanged) error {
	repoID, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	var title, state any
	if p.Title != nil {
		title = *p.Title
	}
	if p.State != nil {
		state = string(*p.State)
	}
	var desc any
	if p.Description != nil {
		desc = null(*p.Description)
	}
	return execOne(ctx, tx, `UPDATE milestones SET
			title = COALESCE(?, title),
			description = CASE WHEN ? THEN ? ELSE description END,
			due_on = COALESCE(?, due_on),
			closed_at = CASE WHEN ? = 'closed' THEN ? WHEN ? = 'open' THEN NULL ELSE closed_at END,
			state = COALESCE(?, state)
		WHERE repo_id = ? AND number = ?`,
		title, p.Description != nil, desc, dueText(p.DueOn), state, ts(ev), state, state, repoID, p.Number)
}

// applyMilestoneDeleted marks the milestone deleted. The updated_at system
// then bumps the issues and pull requests in it, and the deleted_milestones
// system removes it (taking it off them, as the milestone_id column's
// ON DELETE SET NULL does) in the same tick.
func applyMilestoneDeleted(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p prdomain.MilestoneDeleted) error {
	repoID, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	if err := execOne(ctx, tx, `INSERT INTO gone_milestones (repo_id, number, at) VALUES (?, ?, ?)`, repoID, p.Number, ts(ev)); err != nil {
		return err
	}
	return execOne(ctx, tx, `UPDATE milestones SET deleted = 1 WHERE repo_id = ? AND number = ?`, repoID, p.Number)
}

func applyReviewRuleSet(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p prdomain.ReviewRuleSet) error {
	repoID, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	if err := noteRule(ctx, tx, ev, repoID, p.Branch); err != nil {
		return err
	}
	return execOne(ctx, tx, `INSERT INTO review_rules (repo_id, branch, required_approvals, dismiss_stale) VALUES (?, ?, ?, ?)
		ON CONFLICT (repo_id, branch) DO UPDATE SET required_approvals = excluded.required_approvals, dismiss_stale = excluded.dismiss_stale`,
		repoID, p.Branch, p.RequiredApprovals, b2i(p.DismissStale))
}
