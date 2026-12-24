package prproj

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// LatestPush is the last event that moved, made or deleted a ref of a repository.
type LatestPush struct {
	Seq   int64
	Type  eventlog.Type
	Actor string
	// Together is the write of several refs the event came in, nil for one that
	// came alone.
	Together *prdomain.RefsTogether
	// Was and Now are the repository before the event and after it, as PushState
	// had them. Now's refs are still so, as nothing has moved one since; its
	// commits aren't given.
	Was, Now PushState
}

// LatestPush is the repository "owner/name"'s, for no viewer, as PushState; ok is
// false for a repository that never had a ref.
func (r *Reader) LatestPush(ctx context.Context, repo string) (p LatestPush, ok bool, err error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return p, false, fmt.Errorf("read latest push: %w", err)
	}
	type found struct {
		LatestPush
		repo     int64
		together prdomain.RefsTogether
		branch   string
	}
	rows, err := queryAll(ctx, db, func(rows *sql.Rows) (found, error) {
		var f found
		return f, scanErr(rows.Scan(&f.repo, &f.Seq, &f.Type, &f.Actor, &f.together.Branches, &f.together.Tags, &f.together.API, &f.branch))
	}, `SELECT p.repo_id, p.seq, p.type, p.actor, p.together_branches, p.together_tags, p.together_api, p.default_branch
		FROM latest_pushes p JOIN repos r ON r.id = p.repo_id WHERE r.full_name_key = ?`, key(repo))
	if err != nil || len(rows) == 0 {
		return p, false, err
	}
	f := rows[0]
	p = f.LatestPush
	if f.together != (prdomain.RefsTogether{}) {
		p.Together = &f.together
	}
	p.Was = PushState{DefaultBranch: f.branch, Refs: map[string]RefState{}}
	p.Now = PushState{DefaultBranch: f.branch, Refs: map[string]RefState{}}
	type move struct {
		name    string
		seq     int64
		is, was RefState
	}
	moves, err := queryAll(ctx, db, func(rows *sql.Rows) (move, error) {
		var m move
		return m, scanErr(rows.Scan(&m.name, &m.seq, &m.is.SHA, &m.is.Tag, &m.was.SHA, &m.was.Tag))
	}, `SELECT name, seq, COALESCE(sha, ''), tag, COALESCE(was_sha, ''), was_tag FROM ref_moves WHERE repo_id = ?`, f.repo)
	if err != nil {
		return p, false, err
	}
	for _, m := range moves {
		if m.is.SHA != "" {
			p.Now.Refs[m.name] = m.is
		}
		if m.seq != p.Seq {
			m.was = m.is
		}
		if m.was.SHA != "" {
			p.Was.Refs[m.name] = m.was
		}
	}
	p.Was.Commits, err = commitsBefore(ctx, db, f.repo, p.Seq)
	return p, err == nil, err
}

// commitsBefore are a repository's commits before an event, as PushState has them.
func commitsBefore(ctx context.Context, db projection.Querier, repo, seq int64) (map[string]bool, error) {
	type commit struct {
		sha  string
		made bool
	}
	commits, err := queryAll(ctx, db, func(rows *sql.Rows) (commit, error) {
		var c commit
		return c, scanErr(rows.Scan(&c.sha, &c.made))
	}, `SELECT c.sha, EXISTS (SELECT 1 FROM git_object_events o WHERE o.repo_id = c.repo_id AND o.sha = c.sha AND o.seq < ?2)
		FROM git_commits c WHERE c.repo_id = ?1 AND c.seq < ?2`, repo, seq)
	if err != nil {
		return nil, err
	}
	before := map[string]bool{}
	for _, c := range commits {
		before[c.sha] = c.made
	}
	return before, nil
}
