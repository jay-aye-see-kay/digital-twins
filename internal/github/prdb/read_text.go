package prdb

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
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
	e := r.env(ctx, v)
	ref, err := e.requirePull(ctx, pullID)
	if err != nil {
		return PullGit{}, err
	}
	// As every read of it does, it shows a push on its way only once it
	// arrives (the push lag, lag.go).
	var mergeBase, head sql.NullString
	e.db.Row(`SELECT `+shownMergeBaseSHA+`, `+shownHeadSHA+` FROM pulls p WHERE p.id = ?`, []any{pullID}, &mergeBase, &head)
	if !head.Valid {
		panic(fmt.Sprintf("pull request %d has no head commit", pullID))
	}
	commits, _ := e.shownTables(ctx, pullID)
	shas := statedb.All(e.db, statedb.Column[string], `SELECT sha FROM `+commits+` WHERE pull_id = ? ORDER BY pos`, pullID)
	store := loadStore(e.db, ref.RepoID)
	return PullGit{Store: store, MergeBase: mergeBase.String, Head: head.String, Commits: shas}, nil
}
