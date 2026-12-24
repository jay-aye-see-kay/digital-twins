package prproj

import (
	"context"
	"database/sql"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// QueueEntry is an entry of a merge queue: a pull request, and the group it has.
type QueueEntry struct {
	prdomain.PlannedEntry

	PullID     int64
	EnqueuerID int64
}

// queueColumns are whether a pull request's (p) base has a merge queue, and whether it
// is in it.
const queueColumns = `EXISTS (SELECT 1 FROM branch_layers bl JOIN rulesets qs ON qs.id = bl.ruleset_id
		WHERE bl.repo_id = p.repo_id AND bl.branch = p.base_branch AND qs.queue_method IS NOT NULL),
	EXISTS (SELECT 1 FROM merge_queue_entries mq WHERE mq.pull_id = p.id)`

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
			x        QueueEntry
			enqueued string
			group    groupColumns
		)
		if err := scanErr(rows.Scan(&x.PullID, &x.Number, &x.Seq, &x.Jumped, &x.EnqueuerID, &enqueued, &x.Position, &x.State,
			&group.commit, &group.parent, &group.built, &group.timedOut)); err != nil {
			return x, err
		}
		return x, readQueued(&x.QueueEntry, enqueued, group)
	}, `SELECT p.id, p.number, e.seq, e.jumped, e.enqueuer_id, e.enqueued_at, e.position, e.state, `+groupSelect+`
		FROM merge_queue_entries e JOIN pulls p ON p.id = e.pull_id WHERE p.repo_id = ? AND p.base_branch = ? ORDER BY e.position`, repoID, branch)
}
