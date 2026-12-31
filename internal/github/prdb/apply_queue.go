package prdb

import (
	"context"
	"database/sql"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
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
		tables: []string{
			// The queue is the one of the pull request's base branch.
			`CREATE TABLE merge_queue_entries (
		pull_id INTEGER PRIMARY KEY REFERENCES pulls (id) ON DELETE CASCADE,
		-- the sequence of the write that added it
		seq INTEGER NOT NULL,
		enqueuer_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		enqueued_at TEXT NOT NULL,
		jumped INTEGER NOT NULL,
		-- prdomain.PlannedEntry's; 0 only within the write that adds it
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
		writes: []change{
			{statedb.Checked(checkPREnqueued, applyPREnqueued), none(statedb.Believed, source)},
			{statedb.Checked(checkPRDequeued, applyPRDequeued), none(statedb.Believed, source)},
			{statedb.Checked(checkMergeGroupMerged, applyMergeGroupMerged), rule{
				Bumps: "each pull request it lands; and the open pull requests whose head is its branch, as for pr_merged", Status: statedb.Believed,
				Source: "merge-queue.md graphql: updatedAt is moved by the merge",
				rows: rowsOf(func(_ statedb.Tx, p prdomain.MergeGroupMerged) []bump {
					out := make([]bump, 0, 1+len(p.Numbers))
					for _, n := range p.Numbers {
						out = append(out, pullBump(p.Repo, n))
					}
					return append(out, headPullsBump(p.Repo, p.Branch))
				}),
			}},
			{statedb.Checked(checkMergeGroupRefused, applyMergeGroupRefused), none(statedb.Believed, source)},
			{statedb.Checked(checkMergeGroupTimedOut, applyMergeGroupTimedOut), none(statedb.Believed, source)},
		},
	}
}

func applyPREnqueued(tx statedb.Tx, w write.Write, p prdomain.PREnqueued) {
	id := pullIDOf(tx, p.Repo, p.Number)
	by := actorIDOf(tx, w.Actor)
	tx.Exec(`INSERT INTO merge_queue_entries (pull_id, seq, enqueuer_id, enqueued_at, jumped) VALUES (?, ?, ?, ?, ?)`, id, w.Seq, by, ts(w), b2i(p.Jump))
	tx.ExecAll(`DELETE FROM auto_merges WHERE pull_id = ?`, id) // its own, which is over (Auto)
	if p.Async != nil {
		head := statedb.One[string](tx.DB, `SELECT head_sha FROM pulls WHERE id = ?`, id)
		recordMergeRequest(tx, w, p.Async, id, by, head, "")
	}
	branch := statedb.One[string](tx.DB, `SELECT base_branch FROM pulls WHERE id = ?`, id)
	addPullEvent(tx, w, id, issueEventRow{kind: evAddedToQueue, user: by, name: branch})
}

func applyPRDequeued(tx statedb.Tx, w write.Write, p prdomain.PRDequeued) {
	id := pullIDOf(tx, p.Repo, p.Number)
	leaveQueue(tx, w, id, prdomain.ExitManual)
}

// applyMergeGroupMerged lands the pull requests: each is merged as by hand
// (applyPRMerged), by the commit its group made already and as who enqueued it, and
// their branch moves once.
func applyMergeGroupMerged(tx statedb.Tx, w write.Write, p prdomain.MergeGroupMerged) {
	repo := repoIDOf(tx, p.Repo)
	rule := statedb.Must(queueRule(tx.Context(), tx, repo, p.Branch))
	var tip string
	for _, n := range p.Numbers {
		entries := queuedPulls(tx.DB, `p.repo_id = ? AND p.number = ?`, repo, n)
		if rule == nil || len(entries) != 1 || entries[0].Group == nil {
			panic(fmt.Sprintf("#%d has no group to land", n))
		}
		e := entries[0]
		tip = e.Group.Commit
		freeze(tx, e.id)
		markMerged(tx, w, e.id, e.enqueuer, tip, rule.Method)
		leaveQueue(tx, w, e.id, prdomain.ExitMerged)
	}
	moveBranch(tx, w, repo, p.Branch, tip)
	fetchForkHeads(tx, repo, p.Branch)
	recordPush(tx, repo, w)
}

func applyMergeGroupRefused(tx statedb.Tx, w write.Write, p prdomain.MergeGroupRefused) {
	id := pullIDOf(tx, p.Repo, p.Number)
	leaveQueue(tx, w, id, prdomain.ExitProtections)
}

func applyMergeGroupTimedOut(tx statedb.Tx, _ write.Write, p prdomain.MergeGroupTimedOut) {
	id := pullIDOf(tx, p.Repo, p.Number)
	tx.Exec(`UPDATE merge_queue_entries SET timed_out = 1 WHERE pull_id = ?`, id)
}

// leaveQueue takes a pull request out of its queue, with its group's branch, and puts
// that on its timeline.
func leaveQueue(tx statedb.Tx, w write.Write, pull int64, why prdomain.QueueExit) {
	entries := queuedPulls(tx.DB, `p.id = ?`, pull)
	if len(entries) != 1 {
		panic(fmt.Sprintf("pull request %d has %d merge queue entries", pull, len(entries)))
	}
	entries[0].deleteBranch(tx)
	entries[0].removed(tx, w, why)
}

// removed takes the entry's row away and puts that on its pull request's timeline.
func (x queuedPull) removed(tx statedb.Tx, w write.Write, why prdomain.QueueExit) {
	tx.Exec(`DELETE FROM merge_queue_entries WHERE pull_id = ?`, x.id)
	row := issueEventRow{kind: evRemovedFromQueue, user: x.enqueuer, name: x.base, reason: string(why)}
	if x.Group != nil {
		row.sha = x.Group.Commit
	}
	if why != prdomain.ExitManual {
		row.actor = orgdomain.MergeQueueAppID
	}
	addPullEvent(tx, w, x.id, row)
}

// addPullEvent writes an event of a pull request after those the cause made already.
func addPullEvent(tx statedb.Tx, w write.Write, pull int64, row issueEventRow) {
	made := statedb.One[int](tx.DB, `SELECT count(*) FROM issue_events WHERE seq = ?`, w.Seq)
	row.issueID = statedb.One[int64](tx.DB, `SELECT id FROM issues WHERE pull_id = ?`, pull)
	(&eventWriter{tx: tx, write: w, n: made}).add(row)
}

// queuedPull is an entry of a merge queue as it is.
type queuedPull struct {
	prdomain.PlannedEntry

	id, repo, enqueuer int64
	base, login        string // the queue's branch, and who enqueued it
}

func queuedPulls(q statedb.DB, where string, args ...any) []queuedPull {
	return statedb.All(q, func(rows *sql.Rows) (queuedPull, error) {
		var (
			x        queuedPull
			enqueued string
			group    groupColumns
		)
		err := rows.Scan(&x.id, &x.repo, &x.base, &x.Number, &x.Merged, &x.Seq, &x.Jumped, &x.enqueuer, &x.login, &enqueued, &x.Position, &x.State,
			&group.commit, &group.parent, &group.built, &group.timedOut)
		if err != nil {
			return x, err
		}
		return x, readQueued(&x.QueueEntry, enqueued, group)
	}, `SELECT p.id, p.repo_id, p.base_branch, p.number, i.state = 'merged', e.seq, e.jumped, a.id, a.login, e.enqueued_at, e.position, e.state, `+groupSelect+`
		FROM merge_queue_entries e CROSS JOIN pulls p ON p.id = e.pull_id JOIN issues i ON i.pull_id = p.id JOIN actors a ON a.id = e.enqueuer_id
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
func (x queuedPull) deleteBranch(tx statedb.Tx) {
	if x.Group == nil {
		return
	}
	tx.Exec(`DELETE FROM git_branches WHERE repo_id = ? AND name = ?`, x.repo, prdomain.QueueBranch(x.base, x.Number, x.Group.Parent))
}

// runMergeQueue is the merge_queue system: planQueues after what can move a queue.
func runMergeQueue(tx statedb.Tx, w write.Write, everywhere bool) {
	if everywhere || prdomain.MovesQueues(w.Payload) {
		planQueues(tx, w, everywhere)
	}
}

// planQueues brings every queue to where the write
// leaves it. A group's branch is one like any other, so its layers are worked out
// again.
func planQueues(tx statedb.Tx, w write.Write, everywhere bool) {
	entries := queuedPulls(tx.DB, `TRUE`)
	left := []write.Type{prdomain.TypePRDequeued, prdomain.TypeMergeGroupMerged, prdomain.TypeMergeGroupRefused} // their branches are gone already
	if len(entries) == 0 && !slices.Contains(left, w.Type()) {
		return
	}
	for len(entries) > 0 {
		n := 1
		for n < len(entries) && entries[n].repo == entries[0].repo && entries[n].base == entries[0].base {
			n++
		}
		planQueue(tx, w, entries[:n])
		entries = entries[n:]
	}
	runBranchLayers(tx, w, everywhere)
}

// planQueue is planQueues for one queue with these entries.
func planQueue(tx statedb.Tx, w write.Write, entries []queuedPull) {
	repo, base := entries[0].repo, entries[0].base
	rule := statedb.Must(queueRule(tx.Context(), tx, repo, base))
	store := statedb.Must(loadStore(tx.Context(), tx, repo))
	tip, ok := store.Tip(base)
	if !ok {
		panic(fmt.Sprintf("the merge queue's branch %q has no tip", base))
	}
	byNumber := map[int]queuedPull{}
	asked := make([]prdomain.QueueEntry, len(entries))
	for i, e := range entries {
		byNumber[e.Number], asked[i] = e, e.QueueEntry
	}
	plan := statedb.Must(prdomain.PlanQueue(rule, tip.SHA, asked, prdomain.QueueWork{
		At: w.At,
		Build: func(e prdomain.QueueEntry, parent string) (string, error) {
			return byNumber[e.Number].build(tx, w, store, rule.Method, parent), nil
		},
		Judge: func(commit string) (prdomain.GateState, error) {
			gate := gateOf(tx.DB, repo, base, commit, "") // no run is read stale
			return prdomain.QueueVerdict(gate), nil
		},
	}))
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
		e.deleteBranch(tx)
	}
	for _, e := range plan.Removed {
		out := byNumber[e.Number]
		out.QueueEntry = e.QueueEntry
		out.removed(tx, w, e.Reason)
	}
	for _, e := range plan.Entries {
		writeQueued(tx, byNumber[e.Number], e)
	}
}

// writeQueued writes an entry as the plan has it, and its group's branch.
func writeQueued(tx statedb.Tx, was queuedPull, e prdomain.PlannedEntry) {
	if e.Group == nil {
		tx.Exec(`UPDATE merge_queue_entries SET position = ?, state = ?, group_sha = NULL, parent_sha = NULL, built_at = NULL, timed_out = 0 WHERE pull_id = ?`, e.Position, string(e.State), was.id)
		return
	}
	tx.Exec(`UPDATE merge_queue_entries SET position = ?, state = ?, group_sha = ?, parent_sha = ?, built_at = ?, timed_out = ? WHERE pull_id = ?`,
		e.Position, string(e.State), e.Group.Commit, e.Group.Parent, statedb.FormatTime(e.Group.Built), b2i(e.Group.TimedOut), was.id)
	setBranch(tx, was.repo, prdomain.QueueBranch(was.base, e.Number, e.Group.Parent), e.Group.Commit)
}

// queueRule is the merge queue a branch's layers ask for, nil for none.
func queueRule(ctx context.Context, q statedb.Querier, repo int64, branch string) (*prdomain.MergeQueueRule, error) {
	layers, err := queryAll(ctx, q, func(rows *sql.Rows) (prdomain.Layer, error) {
		var rule prdomain.MergeQueueRule
		err := rows.Scan(&rule.Method, &rule.Grouping, &rule.MaxBuild, &rule.MinMerge, &rule.MinMergeWait, &rule.MaxMerge, &rule.CheckTimeout)
		return prdomain.Layer{Rule: prdomain.ProtectionRule{MergeQueue: &rule}}, err
	}, `SELECT queue_method, queue_grouping, queue_max_build, queue_min_merge, queue_min_merge_wait, queue_max_merge, queue_check_timeout
		FROM branch_layer_queues WHERE repo_id = ? AND branch = ? ORDER BY ruleset_id`, repo, branch)
	if err != nil {
		return nil, err
	}
	rule, err := prdomain.QueueOf(layers)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", statedb.ErrFault, err)
	}
	return rule, nil
}

// build makes the entry's commits on a parent (prdomain.BuildGroup), and is the
// last's SHA, "" where they can't be made there.
func (x queuedPull) build(tx statedb.Tx, w write.Write, store *gitmodel.Store, method gitmodel.MergeMethod, parent string) string {
	pr := mergingPullBy(tx, `p.id = ?`, x.id)
	in := pr.input(prdomain.PRMerged{Method: method}, prdomain.ActorIdentity(x.login, x.enqueuer), w)
	in.Base = parent
	commits := statedb.Must(prdomain.BuildGroup(store, in))
	if len(commits) == 0 {
		return ""
	}
	for _, c := range commits {
		insertCommit(tx, x.repo, c)
		store.Add(c)
	}
	return commits[len(commits)-1].SHA
}
