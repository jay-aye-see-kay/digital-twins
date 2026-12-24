package prproj

import (
	"context"
	"database/sql"
	"fmt"
)

// IssueLinkKind is a way two plain issues are tied.
type IssueLinkKind int

// The two kinds of link.
const (
	SubIssueLink IssueLinkKind = iota
	DependencyLink
)

// IssueEnd is one of the two issues of a link, and its repository.
type IssueEnd struct{ ID, RepoID int64 }

// IssueLinkState is a link between two plain issues as the webhook rules read
// it, for no viewer. Over is the parent, or the issue that blocks; Under is the
// sub-issue, or the issue that is blocked.
type IssueLinkState struct{ Over, Under IssueEnd }

// IssueLinkStates are the links of the kind that the repository's issue of that
// number has, either way, or with number 0 those that any of its issues has, in
// the order they were made.
func (r *Reader) IssueLinkStates(ctx context.Context, kind IssueLinkKind, repo string, number int) ([]IssueLinkState, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read issue links: %w", err)
	}
	links := `SELECT parent_id AS over, issue_id AS under, seq FROM sub_issues`
	if kind == DependencyLink {
		links = `SELECT blocking_id AS over, issue_id AS under, seq FROM issue_blocks`
	}
	return queryAll(ctx, db, func(rows *sql.Rows) (IssueLinkState, error) {
		var s IssueLinkState
		return s, scanErr(rows.Scan(&s.Over.ID, &s.Over.RepoID, &s.Under.ID, &s.Under.RepoID))
	}, `WITH named AS (
			SELECT i.id FROM issues i JOIN repos r ON r.id = i.repo_id WHERE r.full_name_key = ?1 AND (?2 = 0 OR i.number = ?2)
		)
		SELECT o.id, o.repo_id, u.id, u.repo_id
		FROM (`+links+`) l JOIN issues o ON o.id = l.over JOIN issues u ON u.id = l.under
		WHERE l.over IN named OR l.under IN named
		ORDER BY l.seq`, key(repo), number)
}
