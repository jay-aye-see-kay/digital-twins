package prproj

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// ConcurrencyGroup is a concurrency group of a repository that something is in, or that a
// workflow run says it is of (docs/actions.md#concurrency).
type ConcurrencyGroup struct {
	// Name is as what holds it spells it, or for one of a run's as the run does.
	Name string
	// AcquiredAt is since when that holds it.
	AcquiredAt time.Time
	// Members are what is in it, in order: the first holds it. Of a run's groups they are
	// the run's own.
	Members []ConcurrencyMember
}

// ConcurrencyMember is a workflow run in a group, or a job of it.
type ConcurrencyMember struct {
	RunID   int64
	RunName string // the run's name, as REST has it
	// JobID and JobName are 0 and "" for the run itself.
	JobID   int64
	JobName string
	// Position is its place in the group: 0 holds it, and the others wait.
	Position int
}

// ConcurrencyGroups are the groups of a repository that something is in, without what is, the
// one acquired last first (believed, by the description's example).
func (r *Reader) ConcurrencyGroups(ctx context.Context, v Viewer, repoID int64, page projection.PageArgs) (projection.Paged[ConcurrencyGroup], error) {
	none := projection.Paged[ConcurrencyGroup]{}
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return none, err
	}
	if err := e.checkNoneMissing(ctx, r, repoID, WorkflowRunFilter{}); err != nil {
		return none, err
	}
	out, err := projection.Paginate(ctx, e.db, projection.Spec[ConcurrencyGroup]{
		Select: `m.name, m.acquired_at`, From: `FROM concurrency_members m`, Where: []string{`m.repo_id = ?`, `m.acquired_at IS NOT NULL`}, Args: []any{repoID},
		Key: `m.acquired_at`, ID: `m.seq`, CheckKey: isTimestamp, Descending: true, Page: page,
		Scan: func(scan func(dest ...any) error) (ConcurrencyGroup, error) {
			var g ConcurrencyGroup
			var at string
			if err := scan(&g.Name, &at); err != nil {
				return g, scanErr(err)
			}
			g.AcquiredAt, err = parseTime(at, "concurrency group acquired_at", repoID)
			return g, err
		},
	})
	if err != nil {
		return none, fmt.Errorf("list concurrency groups: %w", err)
	}
	return out, nil
}

// ConcurrencyGroup is the repository's group of a name, in any case, or ErrNotFound if
// nothing is in it.
func (r *Reader) ConcurrencyGroup(ctx context.Context, v Viewer, repoID int64, name string) (ConcurrencyGroup, error) {
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return ConcurrencyGroup{}, err
	}
	if err := e.checkNoneMissing(ctx, r, repoID, WorkflowRunFilter{}); err != nil {
		return ConcurrencyGroup{}, err
	}
	g, err := e.concurrencyGroup(ctx, repoID, name)
	if err == nil && len(g.Members) == 0 {
		err = fmt.Errorf("%w: nothing is in the concurrency group %q", ErrNotFound, name)
	}
	return g, err
}

func (e *env) concurrencyGroup(ctx context.Context, repoID int64, name string) (ConcurrencyGroup, error) {
	g := ConcurrencyGroup{Name: name}
	_, err := queryAll(ctx, e.db, func(rows *sql.Rows) (struct{}, error) {
		m := ConcurrencyMember{Position: len(g.Members)}
		var spelled string
		var since sql.NullString
		if err := rows.Scan(&spelled, &since, &m.RunID, &m.RunName, &m.JobID, &m.JobName); err != nil {
			return struct{}{}, scanErr(err)
		}
		g.Members = append(g.Members, m)
		if !since.Valid {
			return struct{}{}, nil
		}
		g.Name = spelled
		var err error
		g.AcquiredAt, err = parseTime(since.String, "concurrency group acquired_at", repoID)
		return struct{}{}, err
	}, `SELECT m.name, m.acquired_at, wr.run_id, wr.workflow_name, COALESCE(c.id, 0), COALESCE(c.name, '')
		FROM concurrency_members m JOIN workflow_runs wr ON wr.suite_id = m.suite_id LEFT JOIN check_runs c ON c.id = m.run_id
		WHERE m.repo_id = ? AND m.group_key = ? ORDER BY m.seq`, repoID, key(name))
	return g, err
}

// ConcurrencyGroupsOfRun are the groups that a workflow run and the jobs it plans say they are
// of, in the order of their names, each with what of the run is in it now. ErrNotFound for no
// such run.
func (r *Reader) ConcurrencyGroupsOfRun(ctx context.Context, v Viewer, repoID, runID int64) ([]ConcurrencyGroup, error) {
	s, err := r.WorkflowRunSuite(ctx, v, repoID, runID)
	if err != nil {
		return nil, err
	}
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return nil, err
	}
	says := []*prdomain.Concurrency{s.WorkflowRun.Concurrency}
	for _, j := range s.WorkflowRun.Plan {
		says = append(says, j.Concurrency)
	}
	out := []ConcurrencyGroup{}
	for _, c := range says {
		if c == nil || slices.ContainsFunc(out, func(g ConcurrencyGroup) bool { return key(g.Name) == key(c.Group) }) {
			continue
		}
		g, err := e.concurrencyGroup(ctx, repoID, c.Group)
		if err != nil {
			return nil, err
		}
		g.Name = c.Group
		g.Members = slices.DeleteFunc(g.Members, func(m ConcurrencyMember) bool { return m.RunID != runID })
		out = append(out, g)
	}
	slices.SortFunc(out, func(a, b ConcurrencyGroup) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}
