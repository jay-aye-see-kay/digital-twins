package prdomain

import (
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// Getting into a merge queue and out of it, and what is held meanwhile (card 255,
// docs/merge-queue.md#getting-in-and-out). What the queue then does is an effect
// (queue.go).

// Event types for the merge queue.
const (
	TypePREnqueued eventlog.Type = "pr_enqueued"
	TypePRDequeued eventlog.Type = "pr_dequeued"
)

func queuePayloads() []eventlog.Payload {
	return []eventlog.Payload{PREnqueued{}, PRDequeued{}, MergeGroupMerged{}, MergeGroupRefused{}, MergeGroupTimedOut{}}
}

// Why a pull request can't be enqueued, or something done to one that is, each
// wrapped with an eventlog kind. A conflict is ErrMergeConflicts, and what the
// branch's layers hold it for ErrBranchProtected (EnqueueRefusal).
var (
	// ErrAlreadyQueued means it is in the queue.
	ErrAlreadyQueued = errors.New("the pull request is already in the merge queue")
	// ErrQueueHead means the head isn't the one expected.
	ErrQueueHead = errors.New("the head isn't the one expected")
	// ErrHeadQueued is a push to the head of a queued pull request. It comes with
	// ErrQueueUnmodelled, for the APIs, whose words aren't known (Q13): git's are
	// MsgHeadQueued.
	ErrHeadQueued = errors.New("the head of a queued pull request")
	// ErrInMergeQueue is a merge by hand of a queued pull request, by someone the
	// queue's rule holds (MsgInMergeQueue).
	ErrInMergeQueue = errors.New("the pull request is in the merge queue")
	// ErrQueueUnmodelled is a case no source settles: the twin's refusal, not
	// GitHub's.
	ErrQueueUnmodelled = errors.New("merge queue not modelled")
)

// MsgHeadQueued is what a git push to the head of a queued pull request is told,
// after GH006 (three third parties quote it).
const MsgHeadQueued = "A pull request for this branch has been added to a merge queue. " +
	"Branches that are queued for merging cannot be updated. To modify this branch, dequeue the associated pull request."

// MsgInMergeQueue is what PUT /merge of a queued pull request is told (two third
// parties quote it).
const MsgInMergeQueue = "Pull Request is in the merge queue."

// UnmodelledQueue refuses a case of the merge queue that no source settles, and says which.
func UnmodelledQueue(format string, args ...any) error {
	return fmt.Errorf("%w: %w: %s", eventlog.ErrInvalid, ErrQueueUnmodelled, fmt.Sprintf(format, args...))
}

// QueueCase is what an ErrQueueUnmodelled is about: what an API names in its own
// refusal.
func QueueCase(err error) string { return "merge queue: " + caseOf(err, ErrQueueUnmodelled) }

// PREnqueued is someone with write (an App with contents:write) adding a pull
// request to its base's merge queue, which will merge it as them. It has to be
// ready: open, not a draft, without a conflict, and with everything its base's
// layers hold a merge for met, whoever asks, but for an up-to-date head, which the
// group is by its making.
type PREnqueued struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	// SHA, if set, is the head expected (GraphQL's expectedHeadOid).
	SHA string `json:"sha,omitempty"`
	// Jump asks for the front of the queue, which is an admin's to ask.
	Jump bool `json:"jump,omitempty"`
	// Async, if set, says it was asked for as an asynchronous merge (REST's
	// merge-async), as PRMerged's.
	Async *AsyncMerge `json:"async,omitempty"`
	// Auto says auto-merge added it, where it would have merged it on a branch
	// without a queue: the actor is who enabled it, and it is enabled no more. The
	// log appends it itself; a seed may have it too, as any saved log does.
	Auto bool `json:"auto,omitempty"`
}

// PRDequeued is someone with write taking a pull request out of its merge queue.
type PRDequeued struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

// EventType implements eventlog.Payload.
func (PREnqueued) EventType() eventlog.Type { return TypePREnqueued }

// EventType implements eventlog.Payload.
func (PRDequeued) EventType() eventlog.Type { return TypePRDequeued }

// Enqueues refuses an asynchronous request that doesn't enqueue.
func (a *AsyncMerge) Enqueues() error {
	switch {
	case a == nil:
		return nil
	case a.Action != AsyncDefault && a.Action != AsyncActionQueue:
		return fmt.Errorf("%w: merge_action %q doesn't enqueue (want default or merge_queue)", eventlog.ErrInvalid, a.Action)
	case a.Method != AsyncDefault && !gitmodel.MergeMethod(a.Method).Valid():
		return fmt.Errorf("%w: %w: %q (want default, merge, squash or rebase)", eventlog.ErrInvalid, ErrMergeMethod, a.Method)
	case a.BypassRules:
		return UnmodelledQueue("an asynchronous merge that enqueues, with bypass_rules (Q81)")
	}
	return nil
}

// EnqueueRefusal is GitHub's message for a pull request it doesn't enqueue; false
// for a refusal that isn't one of those. Third parties quote each; when "Pull
// request " leads isn't settled (Q17).
func EnqueueRefusal(err error) (message string, ok bool) {
	switch {
	case errors.Is(err, ErrAlreadyQueued):
		return "Pull request is already in the queue", true
	case errors.Is(err, ErrQueueHead):
		return "expected head oid does not match the current head oid", true
	case errors.Is(err, ErrMergeConflicts):
		return "Pull request has merge conflicts", true
	case errors.Is(err, ErrBranchProtected):
		return "Pull request " + ProtectionWords(err), true
	}
	return "", false
}

func (p PREnqueued) apply(d *Domain, ev eventlog.Event) {
	rs := d.state(p.Repo)
	pr := rs.prs[p.Number]
	pr.queued = &queued{by: ev.Actor}
	pr.queued.QueueEntry = QueueEntry{Seq: ev.Seq, Jumped: p.Jump, Number: p.Number, At: ev.At}
	pr.auto = nil                   // autoMergeEnded, in this tick, stops waiting for it
	rs.queue = append(rs.queue, pr) // runQueues, in this tick, gives it a group
}

func (p PRDequeued) apply(d *Domain, _ eventlog.Event) {
	rs := d.state(p.Repo)
	pr := rs.prs[p.Number]
	pr.queued.deleteBranch(d.git(rs), pr.base)
	rs.leaveQueue(pr)
}

// whileQueued refuses by name something done to a pull request in a queue that no
// source says the effect of.
func (pr *pull) whileQueued(what string) error {
	if pr.queued == nil {
		return nil
	}
	return WhileQueued(what, pr.number)
}

// QueueBranchRefused refuses by name a client's use of a name that is the queue's:
// GitHub lets any writer make such a branch, and what the queue does then isn't
// known.
func QueueBranchRefused(branch string) error {
	if !IsQueueBranch(branch) {
		return nil
	}
	return UnmodelledQueue("a client's branch under %s/ (Q8)", QueueBranches)
}

// queuedHead is a queued pull request whose head is a branch of the repository, one
// into the repository itself first, nil for none.
func (d *Domain) queuedHead(repo, branch string) (rs *repoState, pr *pull) {
	info, _ := d.org.Repo(repo)
	for base, p := range d.headPulls(repo, branch) {
		if p.queued == nil || rs != nil && (rs.repoID == info.ID || base.repoID > rs.repoID) {
			continue
		}
		rs, pr = base, p
	}
	return rs, pr
}

// queueHolds refuses an update of a branch that is a merge queue's own, or the head
// of a queued pull request.
func (d *Domain) queueHolds(a access, branch string) error {
	if err := QueueBranchRefused(branch); err != nil {
		return err
	}
	if rs, pr := d.queuedHead(a.rs.fullName, branch); pr != nil {
		return HeadQueued(pr.number, rs != a.rs)
	}
	return nil
}

// HeadQueued refuses an update of a branch that is the head of a pull request in a merge queue,
// of another repository if it is a fork's.
func HeadQueued(number int, fork bool) error {
	if fork {
		return WhileQueued("a push to its head in a fork", number)
	}
	return fmt.Errorf("%w: %w", ErrHeadQueued, WhileQueued("an update of its head", number))
}

// WhileQueued refuses by name something done to a pull request in a queue that no
// source says the effect of.
func WhileQueued(what string, number int) error {
	return UnmodelledQueue("%s while it is in a merge queue: #%d (Q13)", what, number)
}

// queueHoldsDeletion is queueHolds for a branch deleted or renamed, which no source
// has GitHub's answer to.
func (d *Domain) queueHoldsDeletion(a access, branch, what string) error {
	if err := QueueBranchRefused(branch); err != nil {
		return err
	}
	if _, pr := d.queuedHead(a.rs.fullName, branch); pr != nil {
		return pr.whileQueued(what + " its head")
	}
	for _, pr := range a.rs.queue {
		if pr.base == branch {
			return pr.whileQueued(what + " its base")
		}
	}
	return nil
}
