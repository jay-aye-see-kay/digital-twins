package prdb

import (
	"database/sql"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// repoFeature is what a repository defines for its issues and pull requests:
// labels and milestones.
func repoFeature() feature {
	return feature{
		tables: slices.Concat(repoTables(), goneMilestoneTables()),
		// repoBumpRules are the rules for the repository's labels and milestones.
		writes: []change{
			{statedb.Checked(checkLabelCreated, applyLabelCreated), none(statedb.Believed, "creation sets it")},
			{statedb.Checked(checkLabelChanged, applyLabelChanged), rule{
				Bumps: "the label, not the pull requests that carry it", Status: statedb.Captured,
				Source: "domain-pull-requests.md updatedAt: a label renamed (no bump, 14 s); the label's own is believed",
				rows: rowsOf(func(_ statedb.Tx, p prdomain.LabelChanged) []bump {
					name := p.Label
					if p.Name != nil {
						name = *p.Name
					}
					return []bump{{query: bumpLabel, args: []any{key(name), key(p.Repo)}}}
				}),
			}},
			{statedb.Checked(checkLabelDeleted, applyLabelDeleted), rule{
				Bumps: "the issues and pull requests that carried it", Delayed: true, Status: statedb.Captured,
				Source: "domain-pull-requests.md updatedAt: a label on the PR deleted from the repository; a plain issue's is captured too (new-repos: #1's updated_at moved to the deletion's 04:04:49)",
				rows: rowsOf(func(tx statedb.Tx, d prdomain.LabelDeleted) []bump {
					// The label is still there, marked deleted, until the
					// deleted_labels system runs after this one.
					numbers := statedb.All(tx.DB, func(r *sql.Rows) (int, error) {
						var n int
						return n, r.Scan(&n)
					}, `SELECT i.number FROM issue_labels il JOIN issues i ON i.id = il.issue_id JOIN labels l ON l.id = il.label_id
					WHERE l.deleted = 1 AND l.name_key = ? AND l.repo_id = (SELECT id FROM repos WHERE full_name_key = ?)
					ORDER BY i.number`, key(d.Label), key(d.Repo))
					out := make([]bump, len(numbers))
					for i, n := range numbers {
						out[i] = pullBump(d.Repo, n)
					}
					return out
				}),
			}},
			{statedb.Checked(checkMilestoneCreated, applyMilestoneCreated), none(statedb.Believed, "creation sets it")},
			{statedb.Checked(checkMilestoneDeleted, applyMilestoneDeleted), milestoneDeletedRule()},
			{statedb.Checked(checkMilestoneChanged, applyMilestoneChanged), rule{
				Bumps: "the milestone, not its pull requests", Status: statedb.Believed,
				Source: "domain-pull-requests.md updatedAt: children (a milestone's own is its last change)",
				rows: rowsOf(func(_ statedb.Tx, p prdomain.MilestoneChanged) []bump {
					return []bump{{query: bumpMilestone, args: []any{p.Number, key(p.Repo)}}}
				}),
			}},
		},
	}
}

// milestoneDeletedRule is card 095's. Believed: GitHub gives each issue in a
// deleted milestone a demilestoned event (its timeline shows one), which
// bumps it as issue_demilestoned does; no capture read an issue after its
// milestone was deleted (issues-rest's milestones had none left in them by
// then).
func milestoneDeletedRule() rule {
	return rule{
		Bumps: "the issues and pull requests in it", Status: statedb.Believed,
		Source: "domain-issues.md updatedAt: milestone_deleted",
		rows: rowsOf(func(tx statedb.Tx, d prdomain.MilestoneDeleted) []bump {
			// The milestone is still there, marked deleted, until the
			// deleted_milestones system runs after this one.
			numbers := statedb.All(tx.DB, func(r *sql.Rows) (int, error) {
				var n int
				return n, r.Scan(&n)
			}, `SELECT i.number FROM issues i JOIN milestones m ON m.id = i.milestone_id
				WHERE m.deleted = 1 AND m.repo_id = (SELECT id FROM repos WHERE full_name_key = ?) AND m.number = ?
				ORDER BY i.number`, key(d.Repo), d.Number)
			out := make([]bump, len(numbers))
			for i, n := range numbers {
				out[i] = pullBump(d.Repo, n)
			}
			return out
		}),
	}
}

func checkLabelCreated(db statedb.DB, w write.Write, p prdomain.LabelCreated) error {
	a, err := repoAccess(db, w, p.Repo, orgdomain.Triage)
	if err != nil {
		return err
	}
	_, none := labelIn(db, a, p.Repo, p.Name)
	return p.Fits(none == nil)
}

func applyLabelCreated(tx statedb.Tx, w write.Write, p prdomain.LabelCreated) {
	repoID := repoIDOf(tx, p.Repo)
	tx.Exec(`INSERT INTO labels (id, repo_id, name, name_key, color, description, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, ids.Child(w.Seq, 1), repoID, p.Name, key(p.Name), p.ColorOrDefault(), null(p.Description), ts(w), ts(w))
}

func checkLabelDeleted(db statedb.DB, w write.Write, p prdomain.LabelDeleted) error {
	a, err := repoAccess(db, w, p.Repo, orgdomain.Triage)
	if err == nil {
		_, err = labelIn(db, a, p.Repo, p.Label)
	}
	return err
}

// applyLabelDeleted marks the label deleted. The updated_at system then bumps
// the pull requests that carry it, and the deleted_labels system removes it
// (and, by cascade, from those pull requests) in the same write.
func applyLabelDeleted(tx statedb.Tx, _ write.Write, p prdomain.LabelDeleted) {
	repoID := repoIDOf(tx, p.Repo)
	tx.Exec(`UPDATE labels SET deleted = 1 WHERE repo_id = ? AND name_key = ?`, repoID, key(p.Label))
}

func checkLabelChanged(db statedb.DB, w write.Write, p prdomain.LabelChanged) error {
	a, err := repoAccess(db, w, p.Repo, orgdomain.Triage)
	if err != nil {
		return err
	}
	id, err := labelIn(db, a, p.Repo, p.Label)
	if err != nil {
		return err
	}
	taken := p.Name != nil && db.Has(`SELECT 1 FROM labels WHERE repo_id = ? AND name_key = ? AND id <> ?`, a.ID, key(*p.Name), id)
	return p.Fits(taken)
}

// applyLabelChanged changes the label; its updated_at is its bump rule's.
func applyLabelChanged(tx statedb.Tx, _ write.Write, p prdomain.LabelChanged) {
	repoID := repoIDOf(tx, p.Repo)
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
	tx.Exec(`UPDATE labels SET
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
	return statedb.FormatTime(*t)
}

// milestoneTitled says that the repository has a milestone of that title, but for one by its number.
func milestoneTitled(db statedb.DB, a orgdb.RepoAccess, title string, but int) bool {
	return db.Has(`SELECT 1 FROM milestones WHERE repo_id = ? AND title = ? AND number <> ?`, a.ID, title, but)
}

func checkMilestoneCreated(db statedb.DB, w write.Write, p prdomain.MilestoneCreated) error {
	a, err := repoAccess(db, w, p.Repo, orgdomain.Triage)
	if err != nil {
		return err
	}
	return p.Fits(milestoneTitled(db, a, p.Title, 0))
}

func applyMilestoneCreated(tx statedb.Tx, w write.Write, p prdomain.MilestoneCreated) {
	repoID := repoIDOf(tx, p.Repo)
	creator := actorIDOf(tx, w.Actor)
	// The number only rises: a deleted milestone's is not used again.
	tx.Exec(`INSERT INTO milestones (id, repo_id, number, title, description, state, due_on, creator_id, created_at, updated_at)
		VALUES (?1, ?2, (SELECT COALESCE(MAX(number), 0) + 1 FROM (SELECT number FROM milestones WHERE repo_id = ?2
			UNION ALL SELECT number FROM gone_milestones WHERE repo_id = ?2)), ?3, ?4, 'open', ?5, ?6, ?7, ?7)`,
		w.Seq, repoID, p.Title, null(p.Description), dueText(p.DueOn), creator, ts(w))
}

func checkMilestoneChanged(db statedb.DB, w write.Write, p prdomain.MilestoneChanged) error {
	a, err := repoAccess(db, w, p.Repo, orgdomain.Triage)
	if err != nil {
		return err
	}
	if err := milestoneIn(db, a, p.Repo, p.Number); err != nil {
		return err
	}
	return p.Fits(p.Title != nil && milestoneTitled(db, a, *p.Title, p.Number))
}

// applyMilestoneChanged changes the milestone (closed_at is the write's time
// when it closes); its updated_at is its bump rule's.
func applyMilestoneChanged(tx statedb.Tx, w write.Write, p prdomain.MilestoneChanged) {
	repoID := repoIDOf(tx, p.Repo)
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
	tx.Exec(`UPDATE milestones SET
			title = COALESCE(?, title),
			description = CASE WHEN ? THEN ? ELSE description END,
			due_on = COALESCE(?, due_on),
			closed_at = CASE WHEN ? = 'closed' THEN ? WHEN ? = 'open' THEN NULL ELSE closed_at END,
			state = COALESCE(?, state)
		WHERE repo_id = ? AND number = ?`,
		title, p.Description != nil, desc, dueText(p.DueOn), state, ts(w), state, state, repoID, p.Number)
}

func checkMilestoneDeleted(db statedb.DB, w write.Write, p prdomain.MilestoneDeleted) error {
	a, err := repoAccess(db, w, p.Repo, orgdomain.Triage)
	if err != nil {
		return err
	}
	return milestoneIn(db, a, p.Repo, p.Number)
}

// applyMilestoneDeleted marks the milestone deleted. The updated_at system
// then bumps the issues and pull requests in it, and the deleted_milestones
// system removes it (taking it off them, as the milestone_id column's
// ON DELETE SET NULL does) in the same write.
func applyMilestoneDeleted(tx statedb.Tx, w write.Write, p prdomain.MilestoneDeleted) {
	repoID := repoIDOf(tx, p.Repo)
	tx.Exec(`INSERT INTO gone_milestones (repo_id, number, at) VALUES (?, ?, ?)`, repoID, p.Number, ts(w))
	tx.Exec(`UPDATE milestones SET deleted = 1 WHERE repo_id = ? AND number = ?`, repoID, p.Number)
}
