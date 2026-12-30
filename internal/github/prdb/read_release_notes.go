package prdb

import (
	"context"
	"database/sql"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// MergedPull is a merged pull request as a release's generated notes name it
// (card 361, docs/domain-releases.md#generated-notes).
type MergedPull struct {
	Number int
	Title  string
	Author orgdb.Account
	// MergeCommit is the commit its merge made on its base.
	MergeCommit string
	MergedAt    time.Time
	Labels      []string
	// First says it is the first of its author's that the repository merged.
	First bool
}

// MergedPulls are the merged pull requests of a repository the viewer can
// see, in the order they were merged, ties by number.
func (r *Reader) MergedPulls(ctx context.Context, v Viewer, repoID int64) ([]MergedPull, error) {
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return nil, err
	}
	type row struct {
		p      MergedPull
		id     int64
		author int64
		at     string
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (row, error) {
		var x row
		return x, rows.Scan(&x.id, &x.p.Number, &x.p.Title, &x.author, &x.p.MergeCommit, &x.at)
	}, `SELECT i.id, p.number, i.title, i.author_id, p.merge_commit_sha, p.merged_at FROM pulls p JOIN issues i ON i.pull_id = p.id
		WHERE p.repo_id = ? AND p.merged_at IS NOT NULL AND p.merge_commit_sha IS NOT NULL ORDER BY p.merged_at, p.number`, repoID)
	if err != nil {
		return nil, err
	}
	out, authors := make([]MergedPull, len(rows)), map[int64]bool{}
	for i, x := range rows {
		p := x.p
		if p.MergedAt, err = parseTime(x.at, "pull request merged_at", x.id); err != nil {
			return nil, err
		}
		if p.Author, err = e.account(ctx, x.author); err != nil {
			return nil, err
		}
		if p.Labels, err = queryAll(ctx, e.db, statedb.Column[string], `SELECT l.name FROM issue_labels il JOIN labels l ON l.id = il.label_id WHERE il.issue_id = ? ORDER BY il.seq, l.id`, x.id); err != nil {
			return nil, err
		}
		p.First, authors[x.author] = !authors[x.author], true
		out[i] = p
	}
	return out, nil
}
