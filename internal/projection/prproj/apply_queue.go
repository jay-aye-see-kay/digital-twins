package prproj

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// The merge queues (card 255, docs/merge-queue.md#how-it-runs): GraphQL's MergeQueue
// and MergeQueueEntry. The events add a row and take it away; the merge_queue system
// keeps the rest, by prdomain.PlanQueue, as the domain's index does.

func mergeQueueFeature() feature {
	const source = "merge-queue.md graphql: updatedAt isn't moved by entering or leaving"
	return feature{
		Name: "merge queue",
		Tables: []string{
			// The queue is the one of the pull request's base branch.
			`CREATE TABLE merge_queue_entries (
		pull_id INTEGER PRIMARY KEY REFERENCES pulls (id) ON DELETE CASCADE,
		-- the sequence of the event that added it
		seq INTEGER NOT NULL,
		enqueuer_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		enqueued_at TEXT NOT NULL,
		jumped INTEGER NOT NULL,
		-- prdomain.PlannedEntry's; 0 only within the tick that adds it
		position INTEGER NOT NULL DEFAULT 0,
		state TEXT NOT NULL DEFAULT 'QUEUED',
		-- its group's commit, and that commit's parent; NULL without a group
		group_sha TEXT,
		parent_sha TEXT,
		built_at TEXT,
		CHECK ((group_sha IS NULL) = (parent_sha IS NULL) AND (group_sha IS NULL) = (built_at IS NULL))
	) STRICT`,
		},
		Handlers: map[eventlog.Type]handler{
			prdomain.TypePREnqueued: handle(applyPREnqueued),
			prdomain.TypePRDequeued: handle(applyPRDequeued),
		},
		Bumps: map[eventlog.Type]rule{
			prdomain.TypePREnqueued: none(projection.Believed, source),
			prdomain.TypePRDequeued: none(projection.Believed, source),
		},
	}
}

func applyPREnqueued(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p prdomain.PREnqueued) error {
	id, err := pullIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	by, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `INSERT INTO merge_queue_entries (pull_id, seq, enqueuer_id, enqueued_at, jumped) VALUES (?, ?, ?, ?, ?)`, id, ev.Seq, by, ts(ev), b2i(p.Jump))
}

func applyPRDequeued(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p prdomain.PRDequeued) error {
	id, err := pullIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	entries, err := queuedPulls(ctx, tx, `p.id = ?`, id)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := e.deleteBranch(ctx, tx); err != nil {
			return err
		}
	}
	return execOne(ctx, tx, `DELETE FROM merge_queue_entries WHERE pull_id = ?`, id)
}

// queuedPull is an entry of a merge queue, as the system reads it.
type queuedPull struct {
	prdomain.QueueEntry

	id, repo, enqueuer int64
	base, login        string // the queue's branch, and who enqueued it
}

func queuedPulls(ctx context.Context, q projection.Querier, where string, args ...any) ([]queuedPull, error) {
	return queryAll(ctx, q, func(rows *sql.Rows) (queuedPull, error) {
		var (
			x             queuedPull
			group, parent sql.NullString
		)
		err := rows.Scan(&x.id, &x.repo, &x.base, &x.Number, &x.Merged, &x.Seq, &x.Jumped, &x.enqueuer, &x.login, &group, &parent)
		if group.Valid {
			x.Group = &prdomain.QueueGroup{Parent: parent.String, Commit: group.String}
		}
		return x, scanErr(err)
	}, `SELECT p.id, p.repo_id, p.base_branch, p.number, i.state = 'merged', e.seq, e.jumped, a.id, a.login, e.group_sha, e.parent_sha
		FROM merge_queue_entries e JOIN pulls p ON p.id = e.pull_id JOIN issues i ON i.pull_id = p.id JOIN actors a ON a.id = e.enqueuer_id
		WHERE `+where+` ORDER BY p.repo_id, p.base_branch, e.seq`, args...)
}

// deleteBranch deletes the branch of the entry's group, if it has one.
func (x queuedPull) deleteBranch(ctx context.Context, tx *sql.Tx) error {
	if x.Group == nil {
		return nil
	}
	return execOne(ctx, tx, `DELETE FROM git_branches WHERE repo_id = ? AND name = ?`, x.repo, prdomain.QueueBranch(x.base, x.Number, x.Group.Parent))
}

// runMergeQueues is the merge_queue system: every queue brought to where the event
// leaves it. A group's branch is one like any other, so its layers are worked out
// again.
func runMergeQueues(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
	entries, err := queuedPulls(ctx, tx, `TRUE`)
	if err != nil {
		return err
	}
	_, dequeued := ev.Payload.(prdomain.PRDequeued)
	if len(entries) == 0 && !dequeued {
		return nil
	}
	for len(entries) > 0 {
		n := 1
		for n < len(entries) && entries[n].repo == entries[0].repo && entries[n].base == entries[0].base {
			n++
		}
		if err := runMergeQueue(ctx, tx, ev, entries[:n]); err != nil {
			return err
		}
		entries = entries[n:]
	}
	if err := runEffectiveRules(ctx, tx, ev); err != nil {
		return err
	}
	return runBranchLayers(ctx, tx, ev)
}

// runMergeQueue is runMergeQueues for one queue with these entries.
func runMergeQueue(ctx context.Context, tx *sql.Tx, ev eventlog.Event, entries []queuedPull) error {
	repo, base := entries[0].repo, entries[0].base
	rule, err := queueRule(ctx, tx, repo, base)
	if err != nil {
		return err
	}
	store, err := loadStore(ctx, tx, repo)
	if err != nil {
		return err
	}
	tip, ok := store.Tip(base)
	if !ok {
		return fmt.Errorf("%w: the merge queue's branch %q has no tip", projection.ErrSystem, base)
	}
	byNumber := map[int]queuedPull{}
	asked := make([]prdomain.QueueEntry, len(entries))
	for i, e := range entries {
		byNumber[e.Number], asked[i] = e, e.QueueEntry
	}
	plan, err := prdomain.PlanQueue(rule, tip.SHA, asked, prdomain.QueueWork{
		Build: func(e prdomain.QueueEntry, parent string) (string, error) {
			return byNumber[e.Number].build(ctx, tx, ev, store, rule.Method, parent)
		},
		Judge: func(commit string) (prdomain.GateState, error) {
			gate, err := gateOf(ctx, tx, repo, base, commit, "") // no run is read stale, as in the domain
			return prdomain.QueueVerdict(gate), err
		},
	})
	if err != nil {
		return fmt.Errorf("%w: the merge queue of %q: %w", projection.ErrSystem, base, err)
	}
	for _, e := range entries {
		if err := e.deleteBranch(ctx, tx); err != nil {
			return err
		}
	}
	for _, e := range plan.Removed {
		if err := execOne(ctx, tx, `DELETE FROM merge_queue_entries WHERE pull_id = ?`, byNumber[e.Number].id); err != nil {
			return err
		}
	}
	for _, e := range plan.Entries {
		if err := writeQueued(ctx, tx, ev, byNumber[e.Number], e); err != nil {
			return err
		}
	}
	return nil
}

// writeQueued writes an entry as the plan has it, and its group's branch.
func writeQueued(ctx context.Context, tx *sql.Tx, ev eventlog.Event, was queuedPull, e prdomain.PlannedEntry) error {
	if e.Group == nil {
		return execOne(ctx, tx, `UPDATE merge_queue_entries SET position = ?, state = ?, group_sha = NULL, parent_sha = NULL, built_at = NULL WHERE pull_id = ?`, e.Position, string(e.State), was.id)
	}
	var built any // NULL for one kept
	if was.Group == nil || *was.Group != *e.Group {
		built = ts(ev)
	}
	if err := execOne(ctx, tx, `UPDATE merge_queue_entries SET position = ?, state = ?, group_sha = ?, parent_sha = ?, built_at = COALESCE(?, built_at) WHERE pull_id = ?`,
		e.Position, string(e.State), e.Group.Commit, e.Group.Parent, built, was.id); err != nil {
		return err
	}
	return setBranch(ctx, tx, was.repo, prdomain.QueueBranch(was.base, e.Number, e.Group.Parent), e.Group.Commit)
}

// queueRule is the merge queue a branch's layers ask for, nil for none.
func queueRule(ctx context.Context, tx *sql.Tx, repo int64, branch string) (*prdomain.MergeQueueRule, error) {
	layers, err := queryAll(ctx, tx, func(rows *sql.Rows) (prdomain.Layer, error) {
		var q prdomain.MergeQueueRule
		err := rows.Scan(&q.Method, &q.Grouping, &q.MaxBuild, &q.MinMerge, &q.MinMergeWait, &q.MaxMerge, &q.CheckTimeout)
		return prdomain.Layer{Ruleset: &prdomain.RulesetExtras{MergeQueue: &q}}, scanErr(err)
	}, `SELECT s.queue_method, s.queue_grouping, s.queue_max_build, s.queue_min_merge, s.queue_min_merge_wait, s.queue_max_merge, s.queue_check_timeout
		FROM branch_layers l JOIN rulesets s ON s.id = l.ruleset_id WHERE l.repo_id = ? AND l.branch = ? AND s.queue_method IS NOT NULL ORDER BY s.id`, repo, branch)
	if err != nil {
		return nil, err
	}
	rule, err := prdomain.QueueOf(layers)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", projection.ErrSystem, err)
	}
	return rule, nil
}

// build makes the entry's commits on a parent (prdomain.BuildGroup), and is the
// last's SHA, "" where they can't be made there.
func (x queuedPull) build(ctx context.Context, tx *sql.Tx, ev eventlog.Event, store *gitmodel.Store, method gitmodel.MergeMethod, parent string) (string, error) {
	pr, err := mergingPullBy(ctx, tx, `p.id = ?`, x.id)
	if err != nil {
		return "", err
	}
	in := pr.input(prdomain.PRMerged{Method: method}, prdomain.ActorIdentity(x.login, x.enqueuer), ev)
	in.Base = parent
	commits, err := prdomain.BuildGroup(store, in)
	if err != nil || len(commits) == 0 {
		return "", err //nolint:wrapcheck // runMergeQueue wraps it
	}
	for _, c := range commits {
		if err := insertCommit(ctx, tx, x.repo, c); err != nil {
			return "", err
		}
		store.Add(c)
	}
	return commits[len(commits)-1].SHA, nil
}
