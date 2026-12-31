package prdb

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Card 092's issue rows: a plain issue's deletion and its transfer.

// leaveNumber records that the issue left its number.
func leaveNumber(tx statedb.Tx, w write.Write, repoID int64, number int, kind string, issueID int64) {
	tx.Exec(`INSERT INTO gone_issues (repo_id, number, kind, issue_id, at) VALUES (?, ?, ?, ?, ?)`, repoID, number, kind, issueID, ts(w))
}

// applyIssueDeleted deletes the issue's row, and with it its labels,
// assignees, comments and reactions (the foreign keys cascade).
func applyIssueDeleted(tx statedb.Tx, w write.Write, p prdomain.IssueDeleted) {
	id := issueIDOf(tx, p.Repo, p.Number)
	repoID := repoIDOf(tx, p.Repo)
	leaveNumber(tx, w, repoID, p.Number, "deleted", id)
	tx.Exec(`DELETE FROM issues WHERE id = ?`, id)
}

// applyIssueTransferred moves the issue's row to the target with its next
// number: the labels the target has by name are its
// labels there, the milestone the target's first of the same title, and
// the rest are dropped.
func applyIssueTransferred(tx statedb.Tx, w write.Write, p prdomain.IssueTransferred) {
	id := issueIDOf(tx, p.Repo, p.Number)
	from := repoIDOf(tx, p.Repo)
	to := repoIDOf(tx, p.To)
	number := nextNumber(tx, to)
	leaveNumber(tx, w, from, p.Number, "transferred", id)
	unlinkIssue(tx, id)
	tx.ExecAll(`DELETE FROM issue_labels WHERE issue_id = ?1 AND NOT EXISTS (SELECT 1 FROM labels s JOIN labels t
		ON t.repo_id = ?2 AND t.name_key = s.name_key WHERE s.id = issue_labels.label_id)`, id, to)
	tx.ExecAll(`UPDATE issue_labels SET label_id = (SELECT t.id FROM labels s JOIN labels t
		ON t.repo_id = ?2 AND t.name_key = s.name_key WHERE s.id = issue_labels.label_id) WHERE issue_id = ?1`, id, to)
	tx.Exec(`UPDATE issues SET milestone_id = (SELECT t.id FROM milestones s JOIN milestones t ON t.repo_id = ?1 AND t.title = s.title
			WHERE s.id = issues.milestone_id ORDER BY t.number LIMIT 1), repo_id = ?1, number = ?2 WHERE id = ?3`, to, number, id)
}

// issueMoveFeature is card 092's: issues deleted and transferred.
func issueMoveFeature() feature {
	return feature{
		tables: goneIssueTables(),
		// What they bump (card 092): a deleted issue has nothing left to bump; a transferred one is
		// bumped where it went (believed).
		writes: []change{
			{statedb.Checked(checkIssueDeleted, applyIssueDeleted), none(orgdb.Believed, "domain-issues.md updatedAt: issue_deleted leaves nothing to bump")},
			{statedb.Checked(checkIssueTransferred, applyIssueTransferred), rule{
				Bumps: "the issue, where it went", Status: orgdb.Believed,
				Source: "domain-issues.md updatedAt: issue_transferred",
				rows: rowsOf(func(tx statedb.Tx, t prdomain.IssueTransferred) []bump {
					number := statedb.One[int](tx.DB, `SELECT i.number FROM gone_issues g JOIN issues i ON i.id = g.issue_id
					WHERE g.repo_id = (SELECT id FROM repos WHERE full_name_key = ?) AND g.number = ?`, key(t.Repo), t.Number)
					return []bump{pullBump(t.To, number)}
				}),
			}},
		},
	}
}
