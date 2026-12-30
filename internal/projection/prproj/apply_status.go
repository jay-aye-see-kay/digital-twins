package prproj

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Card 139: commit statuses. A row is one status_posted; which status is
// the latest for its context, and the commit's combined state, are derived
// when read (Combine), never stored.

func statusTables() []string {
	return []string{
		`CREATE TABLE commit_statuses (
		-- id is the sequence of the status_posted
		id INTEGER PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		sha TEXT NOT NULL,
		state TEXT NOT NULL CHECK (state IN ('error', 'failure', 'pending', 'success')),
		-- context as posted; contexts match case-insensitively (Combine), by their key
		context TEXT NOT NULL,
		context_key TEXT NOT NULL,
		description TEXT,
		target_url TEXT,
		creator_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		created_at TEXT NOT NULL
	) STRICT`,
		`CREATE INDEX commit_statuses_by_commit ON commit_statuses (repo_id, sha, id)`,
		`CREATE INDEX commit_statuses_by_context ON commit_statuses (repo_id, sha, context_key, id)`,
	}
}

// checkStatusPosted: a status is by someone with write, or by an App with statuses at write,
// whatever its role (believed from GitHub's docs: "Users with push access in a repository can create
// commit statuses").
func checkStatusPosted(db projection.DB, ev eventlog.Event, p prdomain.StatusPosted) error {
	if err := p.Valid(); err != nil {
		return err
	}
	a, err := grantAccess(db, ev, p.Repo, "statuses", fmt.Errorf("%w: %q has no statuses write permission on %s", eventlog.ErrNotAllowed, ev.Actor, p.Repo))
	if err != nil {
		return err
	}
	if err := hasCommit(db, a, p.SHA, p.Repo); err != nil {
		return err
	}
	var same int
	db.Get(`SELECT count(*) FROM commit_statuses WHERE repo_id = ? AND sha = ? AND context_key = ?`, []any{a.ID, p.SHA, key(p.Context)}, &same)
	if same >= prdomain.MaxStatusesPerContext {
		return fmt.Errorf("%w: %s on %s", prdomain.ErrStatusLimit, p.Context, p.SHA)
	}
	return nil
}

// applyStatusPosted records a status (prdomain.StatusPosted).
func applyStatusPosted(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.StatusPosted) error {
	repo, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	creator, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `INSERT INTO commit_statuses (id, repo_id, sha, state, context, context_key, description, target_url, creator_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, ev.Seq, repo, p.SHA, string(p.State), p.Context, key(p.Context), p.Description, p.TargetURL, creator, ts(ev))
}

// statusFeature is card 139's: commit statuses.
func statusFeature() feature {
	return feature{
		Name:   "commit statuses",
		Tables: statusTables(),
		Writes: map[eventlog.Type]projection.Write{
			prdomain.TypeStatusPosted: projection.Checked(checkStatusPosted, applyStatusPosted),
		},
		Bumps: statusBumpRules(),
	}
}

// statusBumpRules are card 139's rules: a status is on a commit, not on a pull
// request, and moves nothing (believed: docs/domain-checks.md C9).
func statusBumpRules() map[eventlog.Type]rule {
	return map[eventlog.Type]rule{
		prdomain.TypeStatusPosted: none(projection.Believed, "domain-checks.md statuses: a status is the commit's (C9)"),
	}
}

// Status is one commit status: GraphQL's StatusContext, REST's status.
type Status struct {
	ID      int64
	RepoID  int64
	SHA     string
	State   prdomain.StatusState
	Context string
	// Description and TargetURL are nil when the status was posted without
	// them.
	Description *string
	TargetURL   *string
	Creator     orgproj.Account
	// CreatedAt is also its updated_at: a status never changes.
	CreatedAt time.Time
}

// NodeID is the status's node ID (ids.StatusContext).
func (s Status) NodeID() string { return ids.NodeInRepo(ids.StatusContext, s.RepoID, s.ID) }

// CombinedStatus is a commit's statuses taken together: the latest status
// of each context, and the state they combine to.
type CombinedStatus struct {
	State prdomain.StatusState
	// Latest is each context's latest status, the context whose latest is
	// newest first (believed, docs/domain-checks.md C10).
	Latest []Status
}

// Combine combines a commit's statuses, newest first as Statuses lists
// them, by GitHub's documented rule: failure if any context's latest is
// error or failure, else pending if any is pending or there are none, else
// success. Contexts match case-insensitively.
func Combine(newestFirst []Status) CombinedStatus {
	seen := map[string]bool{}
	c := CombinedStatus{Latest: []Status{}}
	failed, pending := false, len(newestFirst) == 0
	for _, s := range newestFirst {
		k := strings.ToLower(s.Context)
		if seen[k] {
			continue
		}
		seen[k] = true
		c.Latest = append(c.Latest, s)
		switch s.State {
		case prdomain.StatusError, prdomain.StatusFailure:
			failed = true
		case prdomain.StatusPending:
			pending = true
		case prdomain.StatusSuccess:
		}
	}
	switch {
	case failed:
		c.State = prdomain.StatusFailure
	case pending:
		c.State = prdomain.StatusPending
	default:
		c.State = prdomain.StatusSuccess
	}
	return c
}

// Statuses lists the statuses posted on a commit of a repository the viewer
// can see, newest first (believed from GitHub's docs: "Statuses are returned
// in reverse chronological order"; the ID breaks a same-second tie).
func (r *Reader) Statuses(ctx context.Context, v Viewer, repoID int64, sha string) ([]Status, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return nil, err
	}
	if _, err := e.repo(ctx, repoID); err != nil {
		return nil, err
	}
	r.NoteMissing(ctx, e.repos[repoID], sha)
	type row struct {
		s       Status
		state   string
		creator int64
		at      string
		desc    sql.NullString
		target  sql.NullString
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (row, error) {
		var x row
		err := rows.Scan(&x.s.ID, &x.state, &x.s.Context, &x.desc, &x.target, &x.creator, &x.at)
		return x, scanErr(err)
	}, `SELECT id, state, context, description, target_url, creator_id, created_at
		FROM commit_statuses WHERE repo_id = ? AND sha = ? ORDER BY id DESC`, repoID, sha)
	if err != nil {
		return nil, err
	}
	out := make([]Status, len(rows))
	for i, x := range rows {
		s := x.s
		s.RepoID, s.SHA, s.State = repoID, sha, prdomain.StatusState(x.state)
		s.Description, s.TargetURL = optional(x.desc), optional(x.target)
		if s.CreatedAt, err = parseTime(x.at, "status created_at", s.ID); err != nil {
			return nil, err
		}
		if s.Creator, err = e.account(ctx, x.creator); err != nil {
			return nil, err
		}
		out[i] = s
	}
	return out, nil
}
