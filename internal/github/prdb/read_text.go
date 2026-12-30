package prdb

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// PullGit is a pull request's changes as git holds them: what its whole diff
// and patch (REST's diff and patch media types) are written from. They are
// the same range as its changed files and commits: the merge base and head
// the pull_git system last computed, kept once it is closed or merged, and
// while a push is on its way, the ones from before it (lag.go).
type PullGit struct {
	// Store holds the repository's commits.
	Store *gitmodel.Store
	// MergeBase is "" when the head and base share no commit.
	MergeBase, Head string
	// Commits are the pull request's commits, oldest first, as its commit
	// list has them.
	Commits []string
}

// Diff is `git diff` from the merge base to the head (gitmodel.Diff).
func (g PullGit) Diff() string { return g.Store.Diff(g.MergeBase, g.Head) }

// Patch is `git format-patch` of the commits (gitmodel.Store.FormatPatch),
// or gitmodel.ErrBinaryPatch.
func (g PullGit) Patch() (string, error) {
	p, err := g.Store.FormatPatch(g.Commits)
	if err != nil {
		return "", fmt.Errorf("patch: %w", err)
	}
	return p, nil
}

// PullGit returns a pull request's git range, or ErrNotFound if the viewer
// can't see it.
func (r *Reader) PullGit(ctx context.Context, v Viewer, pullID int64) (PullGit, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return PullGit{}, err
	}
	ref, err := e.requirePull(ctx, pullID)
	if err != nil {
		return PullGit{}, err
	}
	// As every read of it does, it shows a push on its way only once it
	// arrives (the push lag, lag.go).
	var mergeBase, head sql.NullString
	if err := e.db.QueryRowContext(ctx, `SELECT `+shownMergeBaseSHA+`, `+shownHeadSHA+` FROM pulls p WHERE p.id = ?`, pullID).Scan(&mergeBase, &head); err != nil {
		return PullGit{}, fmt.Errorf("%w: pull request %d: %w", ErrInconsistent, pullID, err)
	}
	if !head.Valid {
		return PullGit{}, fmt.Errorf("%w: pull request %d has no head commit", ErrInconsistent, pullID)
	}
	commits, _, err := e.shownTables(ctx, pullID)
	if err != nil {
		return PullGit{}, err
	}
	shas, err := queryAll(ctx, e.db, func(rows *sql.Rows) (string, error) {
		var s string
		return s, scanErr(rows.Scan(&s))
	}, `SELECT sha FROM `+commits+` WHERE pull_id = ? ORDER BY pos`, pullID)
	if err != nil {
		return PullGit{}, err
	}
	store, err := loadStore(ctx, e.db, ref.RepoID)
	if err != nil {
		return PullGit{}, err
	}
	return PullGit{Store: store, MergeBase: mergeBase.String, Head: head.String, Commits: shas}, nil
}
