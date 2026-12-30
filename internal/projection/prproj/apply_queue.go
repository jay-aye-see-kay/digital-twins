package prproj

import (
	"context"
	"database/sql"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// The merge queues (card 255, docs/merge-queue.md#how-it-runs): GraphQL's MergeQueue
// and MergeQueueEntry. The events add a row and take it away; the merge_queue system
// keeps the rest, by prdomain.PlanQueue. That an entry
// came and went, and why, is on its pull request's timeline.

// The timeline's events, each with the queue's branch as its name. The one of a removal has the reason (prdomain.QueueExit) as
// its reason, the commit of the last group, if there was one, and who enqueued it as
// its user; its actor is the queue's bot unless someone dequeued it themselves.
const (
	evAddedToQueue     = "added_to_merge_queue"
	evRemovedFromQueue = "removed_from_merge_queue"
)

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
		-- whether that group's checks ran out of time
		timed_out INTEGER NOT NULL DEFAULT 0,
		CHECK ((group_sha IS NULL) = (parent_sha IS NULL) AND (group_sha IS NULL) = (built_at IS NULL))
	) STRICT`,
		},
		Writes: map[eventlog.Type]projection.Write{
			prdomain.TypePREnqueued:         projection.Checked(checkPREnqueued, applyPREnqueued),
			prdomain.TypePRDequeued:         projection.Checked(checkPRDequeued, applyPRDequeued),
			prdomain.TypeMergeGroupMerged:   projection.Checked(checkMergeGroupMerged, applyMergeGroupMerged),
			prdomain.TypeMergeGroupRefused:  projection.Checked(checkMergeGroupRefused, applyMergeGroupRefused),
			prdomain.TypeMergeGroupTimedOut: projection.Checked(checkMergeGroupTimedOut, applyMergeGroupTimedOut),
		},
		Bumps: map[eventlog.Type]rule{
			prdomain.TypePREnqueued:         none(projection.Believed, source),
			prdomain.TypePRDequeued:         none(projection.Believed, source),
			prdomain.TypeMergeGroupRefused:  none(projection.Believed, source),
			prdomain.TypeMergeGroupTimedOut: none(projection.Believed, source),
			prdomain.TypeMergeGroupMerged: {
				Bumps: "each pull request it lands; and the open pull requests whose head is its branch, as for pr_merged", Status: projection.Believed,
				Source: "merge-queue.md graphql: updatedAt is moved by the merge",
				rows: rowsOf(func(p prdomain.MergeGroupMerged) []bump {
					out := make([]bump, 0, 1+len(p.Numbers))
					for _, n := range p.Numbers {
						out = append(out, pullBump(p.Repo, n))
					}
					return append(out, headPullsBump(p.Repo, p.Branch))
				}),
			},
		},
	}
}

func applyPREnqueued(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.PREnqueued) error {
	id, err := pullIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	by, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	if err := execOne(ctx, tx, `INSERT INTO merge_queue_entries (pull_id, seq, enqueuer_id, enqueued_at, jumped) VALUES (?, ?, ?, ?, ?)`, id, ev.Seq, by, ts(ev), b2i(p.Jump)); err != nil {
		return err
	}
	if err := exec(ctx, tx, `DELETE FROM auto_merges WHERE pull_id = ?`, id); err != nil { // its own, which is over (Auto)
		return err
	}
	if p.Async != nil {
		head, err := one[string](ctx, tx, `SELECT head_sha FROM pulls WHERE id = ?`, id)
		if err != nil {
			return err
		}
		if err := recordMergeRequest(ctx, tx, ev, p.Async, id, by, head, ""); err != nil {
			return err
		}
	}
	branch, err := one[string](ctx, tx, `SELECT base_branch FROM pulls WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return addPullEvent(ctx, tx, ev, id, issueEventRow{kind: evAddedToQueue, user: by, name: branch})
}

func applyPRDequeued(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.PRDequeued) error {
	id, err := pullIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	return leaveQueue(ctx, tx, ev, id, prdomain.ExitManual)
}

// applyMergeGroupMerged lands the pull requests: each is merged as by hand
// (applyPRMerged), by the commit its group made already and as who enqueued it, and
// their branch moves once.
func applyMergeGroupMerged(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.MergeGroupMerged) error {
	repo, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	rule, err := queueRule(ctx, tx, repo, p.Branch)
	if err != nil {
		return err
	}
	var tip string
	for _, n := range p.Numbers {
		entries, err := queuedPulls(ctx, tx, `p.repo_id = ? AND p.number = ?`, repo, n)
		if err != nil {
			return err
		}
		if rule == nil || len(entries) != 1 || entries[0].Group == nil {
			return fmt.Errorf("%w: #%d has no group to land", projection.ErrFault, n)
		}
		e := entries[0]
		tip = e.Group.Commit
		if err := freeze(ctx, tx, e.id); err != nil {
			return err
		}
		if err := markMerged(ctx, tx, ev, e.id, e.enqueuer, tip, rule.Method); err != nil {
			return err
		}
		if err := leaveQueue(ctx, tx, ev, e.id, prdomain.ExitMerged); err != nil {
			return err
		}
	}
	if err := moveBranch(ctx, tx, ev, repo, p.Branch, tip); err != nil {
		return err
	}
	if err := fetchForkHeads(ctx, tx, repo, p.Branch); err != nil {
		return err
	}
	return recordPush(ctx, tx, repo, ev)
}

func applyMergeGroupRefused(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.MergeGroupRefused) error {
	id, err := pullIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	return leaveQueue(ctx, tx, ev, id, prdomain.ExitProtections)
}

func applyMergeGroupTimedOut(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.MergeGroupTimedOut) error {
	id, err := pullIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `UPDATE merge_queue_entries SET timed_out = 1 WHERE pull_id = ?`, id)
}

// leaveQueue takes a pull request out of its queue, with its group's branch, and puts
// that on its timeline.
func leaveQueue(ctx context.Context, tx projection.Tx, ev eventlog.Event, pull int64, why prdomain.QueueExit) error {
	entries, err := queuedPulls(ctx, tx, `p.id = ?`, pull)
	if err != nil {
		return err
	}
	if len(entries) != 1 {
		return fmt.Errorf("%w: pull request %d has %d merge queue entries", projection.ErrFault, pull, len(entries))
	}
	if err := entries[0].deleteBranch(ctx, tx); err != nil {
		return err
	}
	return entries[0].removed(ctx, tx, ev, why)
}

// removed takes the entry's row away and puts that on its pull request's timeline.
func (x queuedPull) removed(ctx context.Context, tx projection.Tx, ev eventlog.Event, why prdomain.QueueExit) error {
	if err := execOne(ctx, tx, `DELETE FROM merge_queue_entries WHERE pull_id = ?`, x.id); err != nil {
		return err
	}
	row := issueEventRow{kind: evRemovedFromQueue, user: x.enqueuer, name: x.base, reason: string(why)}
	if x.Group != nil {
		row.sha = x.Group.Commit
	}
	if why != prdomain.ExitManual {
		row.actor = orgdomain.MergeQueueAppID
	}
	return addPullEvent(ctx, tx, ev, x.id, row)
}

// addPullEvent writes an event of a pull request after those the cause made already.
func addPullEvent(ctx context.Context, tx projection.Tx, ev eventlog.Event, pull int64, row issueEventRow) error {
	made, err := one[int](ctx, tx, `SELECT count(*) FROM issue_events WHERE seq = ?`, ev.Seq)
	if err != nil {
		return err
	}
	if row.issueID, err = one[int64](ctx, tx, `SELECT id FROM issues WHERE pull_id = ?`, pull); err != nil {
		return err
	}
	return (&eventWriter{ctx: ctx, tx: tx, ev: ev, n: made}).add(row)
}

// queuedPull is an entry of a merge queue as it is.
type queuedPull struct {
	prdomain.PlannedEntry

	id, repo, enqueuer int64
	base, login        string // the queue's branch, and who enqueued it
}

func queuedPulls(ctx context.Context, q projection.Querier, where string, args ...any) ([]queuedPull, error) {
	return queryAll(ctx, q, func(rows *sql.Rows) (queuedPull, error) {
		var (
			x        queuedPull
			enqueued string
			group    groupColumns
		)
		err := scanErr(rows.Scan(&x.id, &x.repo, &x.base, &x.Number, &x.Merged, &x.Seq, &x.Jumped, &x.enqueuer, &x.login, &enqueued, &x.Position, &x.State,
			&group.commit, &group.parent, &group.built, &group.timedOut))
		if err != nil {
			return x, err
		}
		return x, readQueued(&x.QueueEntry, enqueued, group)
	}, `SELECT p.id, p.repo_id, p.base_branch, p.number, i.state = 'merged', e.seq, e.jumped, a.id, a.login, e.enqueued_at, e.position, e.state, `+groupSelect+`
		FROM merge_queue_entries e JOIN pulls p ON p.id = e.pull_id JOIN issues i ON i.pull_id = p.id JOIN actors a ON a.id = e.enqueuer_id
		WHERE `+where+` ORDER BY p.repo_id, p.base_branch, e.seq`, args...)
}

// groupColumns are an entry's group as its row (e) has it, by groupSelect.
type groupColumns struct {
	commit, parent, built sql.NullString
	timedOut              bool
}

const groupSelect = `e.group_sha, e.parent_sha, e.built_at, e.timed_out`

// readQueued fills in an entry's times and its group.
func readQueued(x *prdomain.QueueEntry, enqueued string, g groupColumns) (err error) {
	if x.At, err = parseTime(enqueued, "merge queue entry enqueued_at", x.Seq); err != nil || !g.commit.Valid {
		return err
	}
	x.Group = &prdomain.QueueGroup{Parent: g.parent.String, Commit: g.commit.String, TimedOut: g.timedOut}
	x.Group.Built, err = parseTime(g.built.String, "merge queue entry built_at", x.Seq)
	return err
}

// deleteBranch deletes the branch of the entry's group, if it has one.
func (x queuedPull) deleteBranch(ctx context.Context, tx projection.Tx) error {
	if x.Group == nil {
		return nil
	}
	return execOne(ctx, tx, `DELETE FROM git_branches WHERE repo_id = ? AND name = ?`, x.repo, prdomain.QueueBranch(x.base, x.Number, x.Group.Parent))
}

// runMergeQueue is the merge_queue system: planQueues after what can move a queue.
func runMergeQueue(ctx context.Context, tx projection.Tx, ev eventlog.Event) error {
	if !prdomain.MovesQueues(ev.Payload) && !everywhere(ctx) {
		return nil
	}
	return planQueues(ctx, tx, ev)
}

// planQueues brings every queue to where the event
// leaves it. A group's branch is one like any other, so its layers are worked out
// again.
func planQueues(ctx context.Context, tx projection.Tx, ev eventlog.Event) error {
	entries, err := queuedPulls(ctx, tx, `TRUE`)
	if err != nil {
		return err
	}
	left := []eventlog.Type{prdomain.TypePRDequeued, prdomain.TypeMergeGroupMerged, prdomain.TypeMergeGroupRefused} // their branches are gone already
	if len(entries) == 0 && !slices.Contains(left, ev.Type()) {
		return nil
	}
	for len(entries) > 0 {
		n := 1
		for n < len(entries) && entries[n].repo == entries[0].repo && entries[n].base == entries[0].base {
			n++
		}
		if err := planQueue(ctx, tx, ev, entries[:n]); err != nil {
			return err
		}
		entries = entries[n:]
	}
	if err := runEffectiveRules(ctx, tx, ev); err != nil {
		return err
	}
	return runBranchLayers(ctx, tx, ev)
}

// planQueue is planQueues for one queue with these entries.
func planQueue(ctx context.Context, tx projection.Tx, ev eventlog.Event, entries []queuedPull) error {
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
		return fmt.Errorf("%w: the merge queue's branch %q has no tip", projection.ErrFault, base)
	}
	byNumber := map[int]queuedPull{}
	asked := make([]prdomain.QueueEntry, len(entries))
	for i, e := range entries {
		byNumber[e.Number], asked[i] = e, e.QueueEntry
	}
	plan, err := prdomain.PlanQueue(rule, tip.SHA, asked, prdomain.QueueWork{
		At: ev.At,
		Build: func(e prdomain.QueueEntry, parent string) (string, error) {
			return byNumber[e.Number].build(ctx, tx, ev, store, rule.Method, parent)
		},
		Judge: func(commit string) (prdomain.GateState, error) {
			gate, err := gateOf(ctx, tx, repo, base, commit, "") // no run is read stale, as in the domain
			return prdomain.QueueVerdict(gate), err
		},
	})
	if err != nil {
		return fmt.Errorf("%w: the merge queue of %q: %w", projection.ErrFault, base, err)
	}
	stay := map[string]bool{}
	for _, e := range plan.Entries {
		if e.Group != nil {
			stay[prdomain.QueueBranch(base, e.Number, e.Group.Parent)] = true
		}
	}
	for _, e := range entries {
		if e.Group != nil && stay[prdomain.QueueBranch(base, e.Number, e.Group.Parent)] {
			continue
		}
		if err := e.deleteBranch(ctx, tx); err != nil {
			return err
		}
	}
	for _, e := range plan.Removed {
		out := byNumber[e.Number]
		out.QueueEntry = e.QueueEntry
		if err := out.removed(ctx, tx, ev, e.Reason); err != nil {
			return err
		}
	}
	for _, e := range plan.Entries {
		if err := writeQueued(ctx, tx, byNumber[e.Number], e); err != nil {
			return err
		}
	}
	return nil
}

// writeQueued writes an entry as the plan has it, and its group's branch.
func writeQueued(ctx context.Context, tx projection.Tx, was queuedPull, e prdomain.PlannedEntry) error {
	if e.Group == nil {
		return execOne(ctx, tx, `UPDATE merge_queue_entries SET position = ?, state = ?, group_sha = NULL, parent_sha = NULL, built_at = NULL, timed_out = 0 WHERE pull_id = ?`, e.Position, string(e.State), was.id)
	}
	if err := execOne(ctx, tx, `UPDATE merge_queue_entries SET position = ?, state = ?, group_sha = ?, parent_sha = ?, built_at = ?, timed_out = ? WHERE pull_id = ?`,
		e.Position, string(e.State), e.Group.Commit, e.Group.Parent, projection.FormatTime(e.Group.Built), b2i(e.Group.TimedOut), was.id); err != nil {
		return err
	}
	return setBranch(ctx, tx, was.repo, prdomain.QueueBranch(was.base, e.Number, e.Group.Parent), e.Group.Commit)
}

// queueRule is the merge queue a branch's layers ask for, nil for none.
func queueRule(ctx context.Context, q projection.Querier, repo int64, branch string) (*prdomain.MergeQueueRule, error) {
	layers, err := queryAll(ctx, q, func(rows *sql.Rows) (prdomain.Layer, error) {
		var rule prdomain.MergeQueueRule
		err := rows.Scan(&rule.Method, &rule.Grouping, &rule.MaxBuild, &rule.MinMerge, &rule.MinMergeWait, &rule.MaxMerge, &rule.CheckTimeout)
		return prdomain.Layer{Rule: prdomain.ProtectionRule{MergeQueue: &rule}}, scanErr(err)
	}, `SELECT queue_method, queue_grouping, queue_max_build, queue_min_merge, queue_min_merge_wait, queue_max_merge, queue_check_timeout
		FROM branch_layer_queues WHERE repo_id = ? AND branch = ? ORDER BY ruleset_id`, repo, branch)
	if err != nil {
		return nil, err
	}
	rule, err := prdomain.QueueOf(layers)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", projection.ErrFault, err)
	}
	return rule, nil
}

// build makes the entry's commits on a parent (prdomain.BuildGroup), and is the
// last's SHA, "" where they can't be made there.
func (x queuedPull) build(ctx context.Context, tx projection.Tx, ev eventlog.Event, store *gitmodel.Store, method gitmodel.MergeMethod, parent string) (string, error) {
	pr, err := mergingPullBy(tx, `p.id = ?`, x.id)
	if err != nil {
		return "", err
	}
	in := pr.input(prdomain.PRMerged{Method: method}, prdomain.ActorIdentity(x.login, x.enqueuer), ev)
	in.Base = parent
	commits, err := prdomain.BuildGroup(store, in)
	if err != nil || len(commits) == 0 {
		return "", err
	}
	for _, c := range commits {
		if err := insertCommit(ctx, tx, x.repo, c); err != nil {
			return "", err
		}
		store.Add(c)
	}
	return commits[len(commits)-1].SHA, nil
}
