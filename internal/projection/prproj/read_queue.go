package prproj

import (
	"context"
	"database/sql"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// QueueEntry is an entry of a merge queue: a pull request, and the group it has.
type QueueEntry struct {
	prdomain.PlannedEntry

	PullID     int64
	EnqueuerID int64
	EnqueuedAt time.Time
	// BuiltAt is when its group was built, zero without one.
	BuiltAt time.Time
}

// MergeQueue is the merge queue of a branch of a repository the viewer can see, in
// its order.
func (r *Reader) MergeQueue(ctx context.Context, v Viewer, repoID int64, branch string) ([]QueueEntry, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return nil, err
	}
	if _, err := e.repo(ctx, repoID); err != nil {
		return nil, err
	}
	return queryAll(ctx, e.db, func(rows *sql.Rows) (QueueEntry, error) {
		var (
			x                    QueueEntry
			enqueued             string
			group, parent, built sql.NullString
		)
		if err := scanErr(rows.Scan(&x.PullID, &x.Number, &x.Seq, &x.Jumped, &x.EnqueuerID, &enqueued, &x.Position, &x.State, &group, &parent, &built)); err != nil {
			return x, err
		}
		var err error
		if x.EnqueuedAt, err = parseTime(enqueued, "merge queue entry enqueued_at", x.PullID); err != nil || !group.Valid {
			return x, err
		}
		x.Group = &prdomain.QueueGroup{Parent: parent.String, Commit: group.String}
		x.BuiltAt, err = parseTime(built.String, "merge queue entry built_at", x.PullID)
		return x, err
	}, `SELECT p.id, p.number, q.seq, q.jumped, q.enqueuer_id, q.enqueued_at, q.position, q.state, q.group_sha, q.parent_sha, q.built_at
		FROM merge_queue_entries q JOIN pulls p ON p.id = q.pull_id WHERE p.repo_id = ? AND p.base_branch = ? ORDER BY q.position`, repoID, branch)
}
