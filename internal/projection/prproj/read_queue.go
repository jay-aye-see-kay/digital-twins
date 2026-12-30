package prproj

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The merge queue's reads (cards 255 and 257, docs/merge-queue.md#graphql). Whoever
// sees the repository sees its queues.

// Queue is a branch's merge queue.
type Queue struct {
	RepoID int64
	// Repo is "owner/name" as the repository spells it.
	Repo, Branch string
	Rule         prdomain.MergeQueueRule
}

// QueueEntry is an entry of a merge queue: a pull request, and the group it has.
type QueueEntry struct {
	prdomain.PlannedEntry

	PullID, RepoID int64
	Branch         string // the queue's
	EnqueuerID     int64
	Enqueuer       orgproj.Account
}

// queueColumns are whether a pull request's (p) base has a merge queue, and whether it
// is in it.
const queueColumns = `EXISTS (SELECT 1 FROM branch_layer_queues lq WHERE lq.repo_id = p.repo_id AND lq.branch = p.base_branch),
	EXISTS (SELECT 1 FROM merge_queue_entries mq WHERE mq.pull_id = p.id)`

// Queue is the merge queue of a branch of a repository the viewer can see, nil where
// the branch has none or isn't there.
func (r *Reader) Queue(ctx context.Context, v Viewer, repoID int64, branch string) (*Queue, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return nil, err
	}
	repo, err := e.repo(ctx, repoID)
	if err != nil {
		return nil, err
	}
	rule, err := queueRule(ctx, e.db, repoID, branch)
	if err != nil || rule == nil {
		return nil, err
	}
	return &Queue{RepoID: repoID, Repo: repo.FullName(), Branch: branch, Rule: *rule}, nil
}

// MergeQueue is every entry of the merge queue of a branch of a repository the viewer
// can see, in its order.
func (r *Reader) MergeQueue(ctx context.Context, v Viewer, repoID int64, branch string) ([]QueueEntry, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return nil, err
	}
	return e.queueEntries(ctx, repoID, `p.repo_id = ? AND p.base_branch = ?`, repoID, branch)
}

// queueOrderKey sorts entries as the queue does (prdomain's queueOrder), by what never
// changes of them: those that jumped by their sequence below zero, so the later first
// and all before the rest. The cast makes SQLite compare a cursor's key as a number.
const queueOrderKey = `CAST(iif(e.jumped, -e.seq, e.seq) AS INTEGER)`

// QueueEntries is a page of MergeQueue. Its cursors are of the entry and not of its
// position, which moves as those ahead leave, or another jumps in front.
func (r *Reader) QueueEntries(ctx context.Context, v Viewer, repoID int64, branch string, page projection.PageArgs) (projection.Paged[QueueEntry], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return projection.Paged[QueueEntry]{}, err
	}
	if _, err := e.repo(ctx, repoID); err != nil {
		return projection.Paged[QueueEntry]{}, err
	}
	paged, err := projection.Paginate(ctx, e.db, projection.Spec[QueueEntry]{
		Select: queueEntryColumns, From: queueEntryFrom, Where: []string{`p.repo_id = ? AND p.base_branch = ?`}, Args: []any{repoID, branch},
		Key: queueOrderKey, ID: `e.seq`, CheckKey: isSequence, Page: page, Scan: scanQueueEntry,
	})
	if err != nil {
		return projection.Paged[QueueEntry]{}, fmt.Errorf("list merge queue entries: %w", err)
	}
	return mapPaged(paged, func(x QueueEntry) (QueueEntry, error) { return e.queueEntry(ctx, x) })
}

// isSequence says a cursor's key is one of queueOrderKey's.
func isSequence(key string) bool {
	_, err := strconv.ParseInt(key, 10, 64)
	return err == nil
}

// QueueEntry is the entry that the event seq added to a queue of the repository, or
// ErrNotFound where it isn't there any more or the viewer can't see it.
func (r *Reader) QueueEntry(ctx context.Context, v Viewer, repoID, seq int64) (QueueEntry, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return QueueEntry{}, err
	}
	entries, err := e.queueEntries(ctx, repoID, `p.repo_id = ? AND e.seq = ?`, repoID, seq)
	if err == nil && len(entries) == 0 {
		err = fmt.Errorf("%w: merge queue entry %d", ErrNotFound, seq)
	}
	if err != nil {
		return QueueEntry{}, err
	}
	return entries[0], nil
}

// PullQueueEntry is the entry of a pull request, nil where it is in no queue.
func (r *Reader) PullQueueEntry(ctx context.Context, v Viewer, pullID int64) (*QueueEntry, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return nil, err
	}
	ref, err := e.requirePull(ctx, pullID)
	if err != nil {
		return nil, err
	}
	entries, err := e.queueEntries(ctx, ref.RepoID, `p.id = ?`, pullID)
	if err != nil || len(entries) == 0 {
		return nil, err
	}
	return &entries[0], nil
}

const (
	queueEntryColumns = `p.id, p.repo_id, p.base_branch, p.number, e.seq, e.jumped, e.enqueuer_id, e.enqueued_at, e.position, e.state, ` + groupSelect
	queueEntryFrom    = `FROM merge_queue_entries e JOIN pulls p ON p.id = e.pull_id`
)

func scanQueueEntry(scan func(dest ...any) error) (QueueEntry, error) {
	var (
		x        QueueEntry
		enqueued string
		group    groupColumns
	)
	if err := scanErr(scan(&x.PullID, &x.RepoID, &x.Branch, &x.Number, &x.Seq, &x.Jumped, &x.EnqueuerID, &enqueued, &x.Position, &x.State,
		&group.commit, &group.parent, &group.built, &group.timedOut)); err != nil {
		return x, err
	}
	return x, readQueued(&x.QueueEntry, enqueued, group)
}

// queueEntry fills in who enqueued an entry, and has one wait whose group lacks a workflow
// run that couldn't be started.
func (e *env) queueEntry(ctx context.Context, x QueueEntry) (_ QueueEntry, err error) {
	if x.Group != nil {
		e.r.NoteMissing(ctx, e.repos[x.RepoID], x.Group.Commit)
	}
	if x.State == prdomain.QueueMergeable && x.Group != nil {
		waits, err := e.groupWaits(ctx, x)
		if err != nil {
			return x, err
		}
		if waits {
			x.State = prdomain.QueueAwaiting
		}
	}
	x.Enqueuer, err = e.account(ctx, x.EnqueuerID)
	return x, err
}

// groupWaits says that an entry which is ready waits for a workflow run after all, one that
// couldn't be started on its group.
//
// 405: the merge_queue system runs before run_starts, whose runs are those of the groups it
// builds. An entry's state then has to be worked out once more after it, and this goes.
func (e *env) groupWaits(ctx context.Context, x QueueEntry) (bool, error) {
	missing, err := runsNotStarted(ctx, e.db, x.RepoID, x.Group.Commit)
	if err != nil || len(missing) == 0 {
		return false, err
	}
	now, err := one[string](ctx, e.db, `SELECT `+projection.ReadNow)
	if err != nil {
		return false, err
	}
	g, err := gateOf(ctx, e.db, x.RepoID, x.Branch, x.Group.Commit, now)
	return prdomain.QueueVerdict(g) == prdomain.GatePending, err
}

// queueEntries are the entries the condition selects, all of a repository that the
// viewer has to see, in the queue's order.
func (e *env) queueEntries(ctx context.Context, repoID int64, where string, args ...any) ([]QueueEntry, error) {
	if _, err := e.repo(ctx, repoID); err != nil {
		return nil, err
	}
	out, err := queryAll(ctx, e.db, func(rows *sql.Rows) (QueueEntry, error) { return scanQueueEntry(rows.Scan) },
		`SELECT `+queueEntryColumns+` `+queueEntryFrom+` WHERE `+where+` ORDER BY e.position`, args...)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if out[i], err = e.queueEntry(ctx, out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}
