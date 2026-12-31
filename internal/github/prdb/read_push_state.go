package prdb

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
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
	// Seq is the last write it is after: which commits it has, whether a ref reaches them or
	// not, HadCommit says.
	Seq int64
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
	names, err := queryAll(ctx, db, statedb.Column[string], `SELECT default_branch FROM repos WHERE full_name_key = ?`, key(repo))
	if err != nil || len(names) == 0 {
		return PushState{}, err
	}
	type named struct {
		name string
		RefState
	}
	refs, err := queryAll(ctx, db, func(rows *sql.Rows) (named, error) {
		var n named
		return n, rows.Scan(&n.name, &n.SHA, &n.Tag)
	}, `SELECT '`+gitmodel.HeadsPrefix+`' || b.name, b.tip_sha, 0 FROM git_branches b JOIN repos r ON r.id = b.repo_id WHERE r.full_name_key = ?1
		UNION ALL SELECT g.name, g.sha, g.kind = 'tag' FROM git_refs g JOIN repos r ON r.id = g.repo_id WHERE r.full_name_key = ?1`, key(repo))
	if err != nil {
		return PushState{}, err
	}
	out := PushState{DefaultBranch: names[0], Refs: make(map[string]RefState, len(refs))}
	out.Seq = r.p.Applied()
	for _, n := range refs {
		out.Refs[n.name] = n.RefState
	}
	return out, nil
}

// RefsMoved are the refs that the write with this number, the last, made, moved or deleted in the
// repository "owner/name", for no viewer: as they were before it and as they are. Neither has
// another ref.
func (r *Reader) RefsMoved(ctx context.Context, repo string, seq int64) (was, now PushState, err error) {
	was, now = PushState{Refs: map[string]RefState{}, Seq: seq - 1}, PushState{Refs: map[string]RefState{}, Seq: seq}
	db, err := r.p.Read(ctx)
	if err != nil {
		return was, now, fmt.Errorf("read moved refs: %w", err)
	}
	_, err = queryAll(ctx, db, func(rows *sql.Rows) (none struct{}, err error) {
		var name string
		var is, before RefState
		if err := rows.Scan(&now.DefaultBranch, &name, &is.SHA, &is.Tag, &before.SHA, &before.Tag); err != nil {
			return none, err
		}
		if is.SHA != "" {
			now.Refs[name] = is
		}
		if before.SHA != "" {
			was.Refs[name] = before
		}
		return none, nil
	}, `SELECT r.default_branch, m.name, COALESCE(m.sha, ''), m.tag, COALESCE(m.was_sha, ''), m.was_tag
		FROM ref_moves m CROSS JOIN repos r ON r.id = m.repo_id WHERE m.seq = ? AND r.full_name_key = ?`, seq, key(repo))
	was.DefaultBranch = now.DefaultBranch
	return was, now, err
}

// HadCommit says whether a repository had a commit after a write, a ref reaching it or not,
// and whether it was made over the Git Data API by then, which no push brought. It is asked at
// that write or later, and no commit is ever taken away.
func (r *Reader) HadCommit(ctx context.Context, repo int64, sha string, seq int64) (had, made bool, err error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return false, false, fmt.Errorf("read a commit: %w", err)
	}
	rows, err := queryAll(ctx, db, statedb.Column[bool], `SELECT EXISTS (SELECT 1 FROM git_object_events o WHERE o.repo_id = c.repo_id AND o.sha = c.sha AND o.seq <= ?3)
		FROM git_commits c WHERE c.repo_id = ?1 AND c.sha = ?2 AND c.seq <= ?3`, repo, sha, seq)
	return len(rows) > 0, len(rows) > 0 && rows[0], err
}
