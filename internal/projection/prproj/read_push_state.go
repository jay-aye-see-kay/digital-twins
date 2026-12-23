package prproj

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// PushState is a repository's git database as the push webhook's rule compares
// it, before an event and after (internal/webhook, docs/webhooks.md): for no
// viewer, as PullStates.
type PushState struct {
	// DefaultBranch is the name of its default branch, which need not exist.
	DefaultBranch string
	// Refs are its branches and other refs by full name, without the pull
	// requests' own (refs/pull/).
	Refs map[string]RefState
	// Commits are every commit it has, whether a ref reaches it or not. True is
	// one made over the Git Data API, which no push brought.
	Commits map[string]bool
}

// RefState is what a ref points at. Tag is an annotated tag's object.
type RefState struct {
	SHA string
	Tag bool
}

// Default is the default branch's commit, "" while there is none.
func (s PushState) Default() string { return s.Refs[gitmodel.HeadsPrefix+s.DefaultBranch].SHA }

// PushState is the state of the repository "owner/name", empty for one there
// isn't.
func (r *Reader) PushState(ctx context.Context, repo string) (PushState, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return PushState{}, fmt.Errorf("read push state: %w", err)
	}
	names, err := queryAll(ctx, db, func(rows *sql.Rows) (string, error) {
		var name string
		return name, scanErr(rows.Scan(&name))
	}, `SELECT default_branch FROM repos WHERE full_name_key = ?`, key(repo))
	if err != nil || len(names) == 0 {
		return PushState{}, err
	}
	type named struct {
		name string
		RefState
	}
	refs, err := queryAll(ctx, db, func(rows *sql.Rows) (named, error) {
		var n named
		return n, scanErr(rows.Scan(&n.name, &n.SHA, &n.Tag))
	}, `SELECT '`+gitmodel.HeadsPrefix+`' || b.name, b.tip_sha, 0 FROM git_branches b JOIN repos r ON r.id = b.repo_id WHERE r.full_name_key = ?1
		UNION ALL SELECT g.name, g.sha, g.kind = 'tag' FROM git_refs g JOIN repos r ON r.id = g.repo_id WHERE r.full_name_key = ?1`, key(repo))
	if err != nil {
		return PushState{}, err
	}
	type commit struct {
		sha  string
		made bool
	}
	commits, err := queryAll(ctx, db, func(rows *sql.Rows) (commit, error) {
		var c commit
		return c, scanErr(rows.Scan(&c.sha, &c.made))
	}, `SELECT c.sha, EXISTS (SELECT 1 FROM git_object_events o WHERE o.repo_id = c.repo_id AND o.sha = c.sha)
		FROM git_commits c JOIN repos r ON r.id = c.repo_id WHERE r.full_name_key = ?`, key(repo))
	if err != nil {
		return PushState{}, err
	}
	out := PushState{DefaultBranch: names[0], Refs: make(map[string]RefState, len(refs)), Commits: make(map[string]bool, len(commits))}
	for _, n := range refs {
		out.Refs[n.name] = n.RefState
	}
	for _, c := range commits {
		out.Commits[c.sha] = c.made
	}
	return out, nil
}
