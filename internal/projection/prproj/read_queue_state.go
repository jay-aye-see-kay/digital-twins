package prproj

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// QueueState is an entry of a merge queue as the webhook rules compare it, before an
// event and after (internal/webhook, docs/merge-queue.md#webhooks): for no viewer, as
// PullStates.
type QueueState struct {
	PullID int64
	Number int
	// Base is the queue's branch.
	Base string
	// Group is the entry's, nil for none.
	Group *prdomain.QueueGroup
}

// QueueStates are the entries of the merge queues of the repository "owner/name", by
// branch and in each queue's order.
func (r *Reader) QueueStates(ctx context.Context, repo string) ([]QueueState, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read merge queue states: %w", err)
	}
	return queryAll(ctx, db, func(rows *sql.Rows) (QueueState, error) {
		var (
			x        QueueState
			entry    prdomain.QueueEntry
			enqueued string
			group    groupColumns
		)
		if err := scanErr(rows.Scan(&x.PullID, &x.Number, &x.Base, &enqueued, &group.commit, &group.parent, &group.built, &group.timedOut)); err != nil {
			return x, err
		}
		err := readQueued(&entry, enqueued, group)
		x.Group = entry.Group
		return x, err
	}, `SELECT p.id, p.number, p.base_branch, e.enqueued_at, `+groupSelect+`
		FROM merge_queue_entries e JOIN pulls p ON p.id = e.pull_id JOIN repos r ON r.id = p.repo_id
		WHERE r.full_name_key = ? ORDER BY p.base_branch, e.position`, key(repo))
}

// QueueRemoval is a pull request that left a merge queue, and why.
type QueueRemoval struct {
	PullID, RepoID int64
	Number         int
	Reason         prdomain.QueueExit
}

// QueueRemovals are the pull requests that the event with the sequence had leave a
// merge queue, in the order they went.
func (r *Reader) QueueRemovals(ctx context.Context, seq int64) ([]QueueRemoval, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read merge queue removals: %w", err)
	}
	return queryAll(ctx, db, func(rows *sql.Rows) (QueueRemoval, error) {
		var x QueueRemoval
		return x, scanErr(rows.Scan(&x.PullID, &x.RepoID, &x.Number, &x.Reason))
	}, `SELECT p.id, p.repo_id, p.number, e.state_reason
		FROM issue_events e JOIN issues i ON i.id = e.issue_id JOIN pulls p ON p.id = i.pull_id
		WHERE e.seq = ? AND e.kind = ? ORDER BY e.id`, seq, evRemovedFromQueue)
}
