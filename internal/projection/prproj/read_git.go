package prproj

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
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
	// PullMerges maps each open pull request with a test merge readable now
	// to it: refs/pull/N/merge (card 137, read_testmerge.go). Its commit is
	// in TestMerges.
	PullMerges map[int]string
	// Refs maps every other ref made directly (tags, notes, any refs/*;
	// card 107), in full, to what it points at.
	Refs map[string]string
	// Commits are every commit the repository holds, sorted by SHA.
	Commits []*gitmodel.Commit
	// TestMerges are the commits PullMerges names, sorted by SHA. The projection
	// makes them: no event brought one, so the log doesn't have it, nor a tree or
	// blob that only it holds.
	TestMerges []*gitmodel.Commit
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
	snap := GitSnapshot{Repo: repo, Branches: map[string]string{}, Refs: map[string]string{}}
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
	if snap.PullHeads, err = pullHeads(ctx, db, repo.ID); err != nil {
		return GitSnapshot{}, err
	}
	if snap.PullMerges, err = pullMerges(ctx, db, repo.ID); err != nil {
		return GitSnapshot{}, err
	}
	if len(snap.PullMerges) == 0 {
		return snap, nil
	}
	shas, err := json.Marshal(slices.Sorted(maps.Values(snap.PullMerges)))
	if err != nil {
		return GitSnapshot{}, fmt.Errorf("git snapshot: %w", err)
	}
	snap.TestMerges, err = testMergeCommits(ctx, db, repo.ID, store, `sha IN (SELECT value FROM json_each(?2))`, string(shas)) // sorted by SHA, as store.Commits
	return snap, err
}
