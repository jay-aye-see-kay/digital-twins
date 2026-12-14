package prproj

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// GitSnapshot is a repository's git state as a viewer may clone it: what the
// git cards write into a real repository (docs/git.md).
type GitSnapshot struct {
	Repo orgproj.Repo
	// Branches maps each branch to the commit it points at.
	Branches map[string]string
	// PullHeads maps each pull request's number to its head commit: the head
	// branch's tip while it is open and follows it, else the head it was
	// frozen at (closed, merged, or its head branch deleted). GitHub
	// advertises refs/pull/N/head for every pull request (observed
	// 2026-11-30 on github.com).
	PullHeads map[int]string
	// Refs maps every other ref made directly (tags, notes, any refs/*;
	// card 107), in full, to what it points at.
	Refs map[string]string
	// Commits are every commit the repository holds, sorted by SHA.
	Commits []*gitmodel.Commit
	// Objects are the blobs, trees and tags made directly that no commit
	// holds (card 108), sorted by SHA: a tag ref's tag object among them.
	Objects []gitmodel.Object
}

// GitSnapshot returns the repository "owner/name" for a clone by the viewer,
// or ErrNotFound if there is none or the viewer can't read it.
func (r *Reader) GitSnapshot(ctx context.Context, v Viewer, fullName string) (GitSnapshot, error) {
	repo, err := r.org.Repo(ctx, v, fullName)
	if err != nil {
		return GitSnapshot{}, fmt.Errorf("git snapshot: %w", err)
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return GitSnapshot{}, fmt.Errorf("git snapshot: %w", err)
	}
	store, err := loadStore(ctx, db, repo.ID)
	if err != nil {
		return GitSnapshot{}, err
	}
	snap := GitSnapshot{Repo: repo, Branches: map[string]string{}, PullHeads: map[int]string{}, Refs: map[string]string{}}
	for _, b := range store.Branches() {
		tip, _ := store.Tip(b)
		snap.Branches[b] = tip.SHA
	}
	for _, name := range store.Refs() {
		if !strings.HasPrefix(name, gitmodel.HeadsPrefix) {
			snap.Refs[name], _ = store.Ref(name)
		}
	}
	for _, sha := range store.Commits() {
		c, _ := store.Commit(sha)
		snap.Commits = append(snap.Commits, c)
	}
	snap.Objects = store.LooseObjects()
	heads, err := queryAll(ctx, db, func(rows *sql.Rows) (pullHead, error) {
		var h pullHead
		return h, scanErr(rows.Scan(&h.number, &h.sha))
	}, `SELECT number, COALESCE(frozen_head_sha, head_sha) FROM pulls
		WHERE repo_id = ? AND COALESCE(frozen_head_sha, head_sha) IS NOT NULL ORDER BY number`, repo.ID)
	if err != nil {
		return GitSnapshot{}, err
	}
	for _, h := range heads {
		snap.PullHeads[h.number] = h.sha
	}
	return snap, nil
}

type pullHead struct {
	number int
	sha    string
}
