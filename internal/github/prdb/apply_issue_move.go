package prdb

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Card 092's issue rows: a plain issue's deletion and its transfer.

// leaveNumber records that the issue left its number.
func leaveNumber(ctx context.Context, tx statedb.Tx, w write.Write, repoID int64, number int, kind string, issueID int64, to any) error {
	return execOne(ctx, tx, `INSERT INTO gone_issues (repo_id, number, kind, issue_id, to_repo_id, at) VALUES (?, ?, ?, ?, ?, ?)`,
		repoID, number, kind, issueID, to, ts(w))
}

// applyIssueDeleted deletes the issue's row, and with it its labels,
// assignees, comments and reactions (the foreign keys cascade).
func applyIssueDeleted(ctx context.Context, tx statedb.Tx, w write.Write, p prdomain.IssueDeleted) error {
	id, err := issueIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	repoID, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	if err := leaveNumber(ctx, tx, w, repoID, p.Number, "deleted", id, nil); err != nil {
		return err
	}
	return execOne(ctx, tx, `DELETE FROM issues WHERE id = ?`, id)
}

// applyIssueTransferred moves the issue's row to the target with its next
// number: the labels the target has by name are its
// labels there, the milestone the target's first of the same title, and
// the rest are dropped.
func applyIssueTransferred(ctx context.Context, tx statedb.Tx, w write.Write, p prdomain.IssueTransferred) error {
	id, err := issueIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	from, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	to, err := repoIDOf(ctx, tx, p.To)
	if err != nil {
		return err
	}
	number, err := nextNumber(ctx, tx, to)
	if err != nil {
		return err
	}
	if err := leaveNumber(ctx, tx, w, from, p.Number, "transferred", id, to); err != nil {
		return err
	}
	if err := unlinkIssue(ctx, tx, id); err != nil {
		return err
	}
	if err := exec(ctx, tx, `DELETE FROM issue_labels WHERE issue_id = ?1 AND NOT EXISTS (SELECT 1 FROM labels s JOIN labels t
		ON t.repo_id = ?2 AND t.name_key = s.name_key WHERE s.id = issue_labels.label_id)`, id, to); err != nil {
		return err
	}
	if err := exec(ctx, tx, `UPDATE issue_labels SET label_id = (SELECT t.id FROM labels s JOIN labels t
		ON t.repo_id = ?2 AND t.name_key = s.name_key WHERE s.id = issue_labels.label_id) WHERE issue_id = ?1`, id, to); err != nil {
		return err
	}
	return execOne(ctx, tx, `UPDATE issues SET milestone_id = (SELECT t.id FROM milestones s JOIN milestones t ON t.repo_id = ?1 AND t.title = s.title
			WHERE s.id = issues.milestone_id ORDER BY t.number LIMIT 1), repo_id = ?1, number = ?2 WHERE id = ?3`, to, number, id)
}

// issueMoveFeature is card 092's: issues deleted and transferred.
func issueMoveFeature() feature {
	return feature{
		Name:   "issue moves",
		Tables: goneIssueTables(),
		Writes: map[write.Type]statedb.Change{
			prdomain.TypeIssueDeleted:     statedb.Checked(checkIssueDeleted, applyIssueDeleted),
			prdomain.TypeIssueTransferred: statedb.Checked(checkIssueTransferred, applyIssueTransferred),
		},
		Bumps: issueMoveBumpRules(),
	}
}

// issueMoveBumpRules are card 092's rules: a deleted issue
// has nothing left to bump; a transferred one is bumped where it went
// (believed).
func issueMoveBumpRules() map[write.Type]rule {
	return map[write.Type]rule{
		prdomain.TypeIssueDeleted: none(statedb.Believed, "domain-issues.md updatedAt: issue_deleted leaves nothing to bump"),
		prdomain.TypeIssueTransferred: {
			Bumps: "the issue, where it went", Status: statedb.Believed,
			Source: "domain-issues.md updatedAt: issue_transferred",
			rows: func(ctx context.Context, tx statedb.Tx, p write.Payload) ([]bump, error) {
				t, ok := p.(prdomain.IssueTransferred)
				if !ok {
					return nil, fmt.Errorf("%w: %T", ErrPayload, p)
				}
				number, err := one[int](ctx, tx, `SELECT i.number FROM gone_issues g JOIN issues i ON i.id = g.issue_id
					WHERE g.repo_id = (SELECT id FROM repos WHERE full_name_key = ?) AND g.number = ?`, key(t.Repo), t.Number)
				if err != nil {
					return nil, err
				}
				return []bump{pullBump(t.To, number)}, nil
			},
		},
	}
}
