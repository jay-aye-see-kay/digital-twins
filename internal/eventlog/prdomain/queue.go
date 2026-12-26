package prdomain

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// How a merge queue runs (card 255, docs/merge-queue.md#how-it-runs): which entries
// have a group, on which commit, in what state, and which are removed. PlanQueue
// decides it, for the index here and for the projection's tables (prproj's
// merge_queue system). All of it is believed.

// QueueBranches is where the groups' branches live.
const QueueBranches = "gh-readonly-queue"

// QueueBranch is the name of a group's branch: base's queue, the pull request, and
// the group's parent.
func QueueBranch(base string, number int, parent string) string {
	return fmt.Sprintf("%s/%s/pr-%d-%s", QueueBranches, base, number, parent)
}

// IsQueueBranch says whether a branch's name is the merge queue's to use.
func IsQueueBranch(branch string) bool {
	return branch == QueueBranches || strings.HasPrefix(branch, QueueBranches+"/")
}

// QueueEntry is a pull request in a merge queue.
type QueueEntry struct {
	// Seq is the event that added it, and Jumped whether it asked to be put in
	// front.
	Seq    int64
	Jumped bool
	Number int
	// At is when it was added.
	At time.Time
	// Merged says the pull request was merged while queued.
	Merged bool
	// Group is the one it has, nil for none. The head can't move while queued, so
	// a group is of its head as long as the entry is there.
	Group *QueueGroup
}

// QueueGroup is an entry's group: the commit its branch points at, on Parent, the
// commit of the group ahead or the base's tip.
type QueueGroup struct {
	Parent, Commit string
	Built          time.Time
	// TimedOut says its checks didn't report in time (MergeGroupTimedOut).
	TimedOut bool
}

// QueueState is an entry's state, as GraphQL names it. LOCKED is none's: a landing
// takes no time here.
type QueueState string

// The states.
const (
	QueueWaiting     QueueState = "QUEUED" // it has no group yet
	QueueAwaiting    QueueState = "AWAITING_CHECKS"
	QueueMergeable   QueueState = "MERGEABLE"
	QueueUnmergeable QueueState = "UNMERGEABLE"
)

// QueueExit is why the queue removed an entry, as GitHub's webhook names it.
type QueueExit string

// The reasons. The first five go with no event of their own; the last three are
// MergeGroupMerged's, PRDequeued's and MergeGroupRefused's.
const (
	ExitCheckFailed   QueueExit = "CI_FAILURE"
	ExitCheckTimeout  QueueExit = "CI_TIMEOUT"
	ExitConflict      QueueExit = "MERGE_CONFLICT"
	ExitQueueCleared  QueueExit = "QUEUE_CLEARED"
	ExitAlreadyMerged QueueExit = "ALREADY_MERGED"
	ExitMerged        QueueExit = "MERGE"
	ExitManual        QueueExit = "MANUAL"
	ExitProtections   QueueExit = "BRANCH_PROTECTIONS"
)

// PlannedEntry is an entry as it stands, with its group. Positions are from 1.
type PlannedEntry struct {
	QueueEntry

	Position int
	State    QueueState
}

// RemovedEntry is an entry the queue removed, with the group it had last.
type RemovedEntry struct {
	QueueEntry

	Reason QueueExit
}

// QueuePlan is a queue as it stands after an event.
type QueuePlan struct {
	Entries []PlannedEntry // in the queue's order
	Removed []RemovedEntry // in the order they went
}

// QueueWork is what a plan asks of the repository.
type QueueWork struct {
	// At is when the plan is made: a new group's building.
	At time.Time
	// Build makes the entry's commit on a parent, "" where it can't be made
	// there.
	Build func(e QueueEntry, parent string) (commit string, err error)
	// Judge is what the checks the branch requires say of a group's commit
	// (QueueVerdict).
	Judge func(commit string) (GateState, error)
}

// QueueVerdict is what the checks required of a group make of it: failing as soon
// as one has failed, passing once all have passed, and pending else.
func QueueVerdict(g ChecksGate) GateState {
	switch {
	case !g.Blocked():
		return GatePassing
	case slices.ContainsFunc(g.Blocking, func(b GateBlock) bool { return b.State == GateFailing }):
		return GateFailing
	}
	return GatePending
}

// PlanQueue is the queue of a branch at base with these entries: rule is what its
// layers ask for, nil once they ask for none. Asked again with what it answered, it
// answers the same.
//
// The entries stand in the order they were added, those that jumped in front, the
// later first (Q7). From the front, as many as the rule builds have a group, each on
// the one ahead; one on the same parent as before is kept. An entry that can't be
// built on what is ahead has none, and those behind are built without it (Q9).
// A group that fails behind the front stays, as an entry ahead of it may be why (Q11).
// In front, either is removed, and those behind are built again; but with HEADGREEN one
// that fails stays there too, for as long as one behind may still land it.
func PlanQueue(rule *MergeQueueRule, base string, entries []QueueEntry, w QueueWork) (QueuePlan, error) {
	var out QueuePlan
	remove := func(e QueueEntry, why QueueExit) { out.Removed = append(out.Removed, RemovedEntry{e, why}) }
	left := make([]QueueEntry, 0, len(entries))
	for _, e := range entries {
		switch {
		case e.Merged:
			remove(e, ExitAlreadyMerged)
		case rule == nil:
			remove(e, ExitQueueCleared)
		default:
			left = append(left, e)
		}
	}
	slices.SortFunc(left, queueOrder)
	for len(left) > 0 {
		front, err := planEntry(left[0], base, w)
		if err != nil {
			return QueuePlan{}, err
		}
		stays := front.State != QueueUnmergeable
		if stays || rule.Grouping == HeadGreen && front.Group != nil {
			entries, err := planBehind(*rule, front, left[1:], w)
			if err != nil {
				return QueuePlan{}, err
			}
			if stays || rule.mayLand(entries) {
				out.Entries = entries
				return out, nil
			}
		}
		why := ExitCheckFailed
		switch {
		case front.Group == nil:
			why = ExitConflict
		case front.Group.TimedOut:
			why = ExitCheckTimeout
		}
		remove(front.QueueEntry, why)
		left = left[1:]
	}
	return out, nil
}

// landsOnce are the entries that could land with the one in front: as many as may land
// together, and none from the first without a group on, as nothing behind that has it
// (Q90).
func (q MergeQueueRule) landsOnce(entries []PlannedEntry) []PlannedEntry {
	entries = groupedFront(entries)
	return entries[:min(len(entries), q.MaxMerge)]
}

// groupedFront are the entries in front of the first without a group.
func groupedFront(entries []PlannedEntry) []PlannedEntry {
	if i := slices.IndexFunc(entries, func(e PlannedEntry) bool { return e.Group == nil }); i >= 0 {
		return entries[:i]
	}
	return entries
}

// mayLand says that one of the entries that could land with the one in front has passed
// or may yet, so HEADGREEN keeps a front that failed.
func (q MergeQueueRule) mayLand(entries []PlannedEntry) bool {
	return slices.ContainsFunc(q.landsOnce(entries), func(e PlannedEntry) bool { return e.State != QueueUnmergeable })
}

func queueOrder(a, b QueueEntry) int {
	switch {
	case a.Jumped != b.Jumped && a.Jumped:
		return -1
	case a.Jumped != b.Jumped:
		return 1
	case a.Jumped:
		return cmp.Compare(b.Seq, a.Seq)
	}
	return cmp.Compare(a.Seq, b.Seq)
}

// planEntry is an entry with its group on parent, kept or built, and what the
// checks make of it.
func planEntry(e QueueEntry, parent string, w QueueWork) (PlannedEntry, error) {
	if e.Group == nil || e.Group.Parent != parent {
		commit, err := w.Build(e, parent)
		if err != nil {
			return PlannedEntry{}, err
		}
		if commit == "" {
			e.Group = nil
			return PlannedEntry{QueueEntry: e, Position: 1, State: QueueUnmergeable}, nil
		}
		e.Group = &QueueGroup{Parent: parent, Commit: commit, Built: w.At}
	}
	if e.Group.TimedOut {
		return PlannedEntry{QueueEntry: e, Position: 1, State: QueueUnmergeable}, nil // whatever is reported after
	}
	verdict, err := w.Judge(e.Group.Commit)
	state := map[GateState]QueueState{GatePassing: QueueMergeable, GateFailing: QueueUnmergeable, GatePending: QueueAwaiting}[verdict]
	return PlannedEntry{QueueEntry: e, Position: 1, State: state}, err
}

// planBehind is the queue behind an entry that stays in front.
func planBehind(rule MergeQueueRule, front PlannedEntry, behind []QueueEntry, w QueueWork) ([]PlannedEntry, error) {
	out := append(make([]PlannedEntry, 0, 1+len(behind)), front)
	parent, groups := front.Group.Commit, 1
	for _, e := range behind {
		p := PlannedEntry{QueueEntry: e, State: QueueWaiting}
		if groups == rule.MaxBuild {
			p.Group = nil
		} else {
			var err error
			if p, err = planEntry(e, parent, w); err != nil {
				return nil, err
			}
		}
		if p.Group != nil {
			parent = p.Group.Commit
			groups++
		}
		p.Position = len(out) + 1
		out = append(out, p)
	}
	return out, nil
}

// BuildGroup is the commits of a group: those a merge by hand would make, on
// in.Base, the last being the group's. It is none where they can't be made there:
// the head conflicts, or a rebase can't replay its commits or has none left to
// (Q41).
func BuildGroup(g *gitmodel.Store, in MergeInput) ([]*gitmodel.Commit, error) {
	_, conflicts, err := g.TestMerge(in.Base, in.Head)
	if err != nil {
		return nil, fmt.Errorf("the group of #%d: %w", in.Number, err)
	}
	if len(conflicts) > 0 {
		return nil, nil
	}
	if in.Method == gitmodel.Rebase {
		if can, err := g.TestRebase(in.Base, in.Head); err != nil || !can {
			return nil, err //nolint:wrapcheck // the test merge above has passed, so only a commit missing, which it names
		}
	}
	return PlanMerge(g, in)
}

// queued is an open pull request's entry in its base's merge queue.
type queued struct {
	PlannedEntry

	by string // who enqueued it
}

// runQueues brings every merge queue to where the event leaves it, by PlanQueue. An
// event of the organisation domain changes none: what of it could is refused
// (orgdomain.KnowQueues). One queue does nothing to another, so their order doesn't
// matter. What is ready then lands as an event of its own (queue_landing.go).
func (d *Domain) runQueues(ev eventlog.Event) {
	for _, rs := range d.repos {
		if len(rs.queue) == 0 || d.current(rs.fullName) != rs {
			continue
		}
		for _, base := range rs.queueBases() {
			d.runQueue(ev, rs, base)
		}
	}
}

// MovesQueues reports whether an event of the payload's type can bring a pull request
// into a merge queue or out of it, or have a group built or destroyed: one that says
// so, moves a branch, reports a check, deletes one or has it run again, or changes a rule. What it did is in the queues
// before it and after, of the repository it names. No event of another domain can
// (runQueues).
func MovesQueues(p eventlog.Payload) bool {
	switch p.(type) {
	case PREnqueued, PRDequeued, MergeGroupRefused, MergeGroupTimedOut,
		StatusPosted, CheckRunCreated, CheckRunUpdated, WorkflowRunRequested, WorkflowRunRerequested, WorkflowRunDeleted,
		BranchProtectionRuleCreated, BranchProtectionRuleEdited, BranchProtectionRuleDeleted,
		RepositoryRulesetCreated, RepositoryRulesetEdited, RepositoryRulesetDeleted:
		return true
	}
	return MovesRefs(p)
}

func (rs *repoState) queueBases() []string {
	var out []string
	for _, pr := range rs.queue {
		if !slices.Contains(out, pr.base) {
			out = append(out, pr.base)
		}
	}
	return out
}

func (d *Domain) runQueue(ev eventlog.Event, rs *repoState, base string) {
	g, layers := d.git(rs), d.layers(rs, base)
	rule, err := QueueOf(layers)
	tip, ok := g.Tip(base)
	if err != nil || !ok {
		return // neither happens: a second queue is refused, and the base's deletion
	}
	var entries []QueueEntry
	for _, pr := range rs.queue {
		if pr.base == base {
			e := pr.queued.QueueEntry
			e.Merged = pr.state == Merged
			entries = append(entries, e)
		}
	}
	required := d.gateRequirements(layers)
	plan, err := PlanQueue(rule, tip.SHA, entries, QueueWork{
		At: ev.At,
		Build: func(e QueueEntry, parent string) (string, error) {
			commits, err := d.buildGroup(ev, rs, rs.prs[e.Number], rule.Method, parent)
			if err != nil || len(commits) == 0 {
				return "", err
			}
			for _, c := range commits {
				g.Add(c)
			}
			return commits[len(commits)-1].SHA, nil
		},
		// No run is read stale: the queue's own timeout, 6 hours at most, comes
		// long before (CheckRunStaleAfter).
		Judge: func(commit string) (GateState, error) {
			return QueueVerdict(Gate(required, rs.gateReports(commit, ev.At))), nil
		},
	})
	if err != nil {
		return // Check passed, so this does not happen
	}
	for _, e := range entries {
		e.deleteBranch(g, base)
	}
	for _, e := range plan.Removed {
		rs.leaveQueue(rs.prs[e.Number])
	}
	for _, e := range plan.Entries {
		rs.prs[e.Number].queued.PlannedEntry = e
		if e.Group != nil {
			g.SetBranch(QueueBranch(base, e.Number, e.Group.Parent), e.Group.Commit)
		}
	}
}

// buildGroup is BuildGroup for a queued pull request, as whoever enqueued it.
func (d *Domain) buildGroup(ev eventlog.Event, rs *repoState, pr *pull, method gitmodel.MergeMethod, parent string) ([]*gitmodel.Commit, error) {
	head, _, ok := d.span(rs, pr)
	if !ok {
		return nil, fmt.Errorf("%w: head branch %q in %s", eventlog.ErrReference, pr.head, rs.fullName)
	}
	in, err := d.mergeInput(rs, pr, PRMerged{Method: method}, pr.queued.by, ev.At)
	if err != nil {
		return nil, err
	}
	in.Base, in.Head = parent, head
	return BuildGroup(d.git(rs), in)
}

// deleteBranch deletes the branch of the entry's group, if it has one.
func (e QueueEntry) deleteBranch(g *gitmodel.Store, base string) {
	if e.Group != nil {
		g.DeleteBranch(QueueBranch(base, e.Number, e.Group.Parent))
	}
}

// leaveQueue takes a pull request out of the queue. Its group's branch is the
// caller's to delete.
func (rs *repoState) leaveQueue(pr *pull) {
	pr.queued = nil
	rs.queue = slices.DeleteFunc(rs.queue, func(other *pull) bool { return other == pr })
}

// QueuedInfo is an entry of a merge queue as the index has it, for tests and for
// story: it is not served.
type QueuedInfo struct {
	PlannedEntry

	// By is who enqueued it.
	By string
}

// MergeQueue is the merge queue of a branch of a repository, in its order.
func (d *Domain) MergeQueue(repo, branch string) []QueuedInfo {
	rs := d.current(repo)
	if rs == nil {
		return nil
	}
	var out []QueuedInfo
	for _, pr := range rs.queue {
		if pr.base == branch {
			out = append(out, QueuedInfo{pr.queued.PlannedEntry, pr.queued.by})
		}
	}
	slices.SortFunc(out, func(a, b QueuedInfo) int { return cmp.Compare(a.Position, b.Position) })
	return out
}

// headOwnerOf is who owns the branch a pull request's head is, as its label says.
func headOwnerOf(rs *repoState, pr *pull) string {
	if pr.cross() {
		return pr.headOwner
	}
	owner, _, _ := orgdomain.SplitRepo(rs.fullName)
	return owner
}
