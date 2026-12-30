package prdomain

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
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

func unmodelledQueue(format string, args ...any) error {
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

func (p PREnqueued) check(d *Domain, ev eventlog.Event) error {
	a, pr, err := d.pullPushAccess(ev, p.Repo, p.Number)
	if err != nil {
		return err
	}
	switch {
	case pr.queued != nil:
		return fmt.Errorf("%w: %w: #%d", eventlog.ErrInvalid, ErrAlreadyQueued, p.Number)
	case pr.state != Open:
		return unmodelledQueue("enqueuing a %s pull request (Q17)", pr.state)
	case pr.draft:
		return unmodelledQueue("enqueuing a draft (Q17)")
	case p.Jump && strings.HasSuffix(ev.Actor, orgdomain.BotSuffix):
		return unmodelledQueue("an App jumping the queue (Q92)")
	case p.Jump && !a.perm.AtLeast(orgdomain.Admin):
		return unmodelledQueue("jumping the queue without being an admin (Q7)")
	case p.Auto && (pr.auto == nil || fold(ev.Actor) != fold(pr.auto.enabler) || p.SHA != "" || p.Jump || p.Async != nil):
		return fmt.Errorf("%w: %w: #%d isn't waiting to be enqueued by %s", eventlog.ErrInvalid, ErrAutoMergeNone, p.Number, ev.Actor)
	}
	if err := p.Async.checkQueued(); err != nil {
		return err
	}
	layers := d.layers(a.rs, pr.base)
	rule, err := QueueOf(layers)
	switch {
	case err != nil:
		return err
	case rule == nil:
		return unmodelledQueue("enqueuing into %q, a branch without a queue (Q17)", pr.base)
	}
	if err := d.landable(ev, a, pr, layers, rule.Method); err != nil {
		return err
	}
	head, _, _ := d.span(a.rs, pr)
	if p.SHA != "" && p.SHA != head {
		return fmt.Errorf("%w: %w: #%d's is %s, not %s", eventlog.ErrInvalid, ErrQueueHead, p.Number, head, p.SHA)
	}
	if err := d.readyToQueue(ev, a, pr, layers, rule.Method); err != nil {
		return err
	}
	if pr.auto != nil && !p.Auto { // ready, and still waiting: its enabler can't enqueue it
		return unmodelledQueue("enqueuing a pull request that has auto-merge enabled (Q42)")
	}
	return nil
}

// checkQueued refuses an asynchronous request that doesn't enqueue.
func (a *AsyncMerge) checkQueued() error {
	switch {
	case a == nil:
		return nil
	case a.Action != AsyncDefault && a.Action != AsyncActionQueue:
		return fmt.Errorf("%w: merge_action %q doesn't enqueue (want default or merge_queue)", eventlog.ErrInvalid, a.Action)
	case a.Method != AsyncDefault && !gitmodel.MergeMethod(a.Method).Valid():
		return fmt.Errorf("%w: %w: %q (want default, merge, squash or rebase)", eventlog.ErrInvalid, ErrMergeMethod, a.Method)
	case a.BypassRules:
		return unmodelledQueue("an asynchronous merge that enqueues, with bypass_rules (Q81)")
	}
	return nil
}

// landable refuses by name a pull request that the queue could take and then not land,
// or whose landing would do what the twin can't say the effect of: move a branch that
// is itself held by a queue, or delete a head that can't be (undeletableHead).
func (d *Domain) landable(ev eventlog.Event, a access, pr *pull, layers []Layer, method gitmodel.MergeMethod) error {
	if !MethodAllowed(a.info.Settings, layers, method) {
		return unmodelledQueue("a queue that merges by a method (%s) the repository or a ruleset doesn't allow (Q43)", method)
	}
	if _, ok := d.liveHead(a.rs, pr); !ok {
		return unmodelledQueue("enqueuing a pull request whose head branch is gone (Q17)")
	}
	if _, other := d.queuedHead(a.rs.fullName, pr.base); other != nil {
		return unmodelledQueue("enqueuing into %q, the head of a pull request in a merge queue (Q50)", pr.base)
	}
	heads := a.rs
	if pr.cross() {
		heads, _ = d.headState(pr) // there is one: its branch is live
	}
	if slices.ContainsFunc(heads.queue, func(other *pull) bool { return other.base == pr.head }) {
		return unmodelledQueue("enqueuing a pull request whose head %q has pull requests in its own merge queue (Q50)", pr.head)
	}
	if why := d.undeletableHead(ev, a, pr); why != "" {
		return unmodelledQueue("%s (Q51)", why)
	}
	return nil
}

// queueable refuses a pull request the queue's method couldn't merge into its base
// as that is now.
func (d *Domain) queueable(rs *repoState, pr *pull, method gitmodel.MergeMethod) error {
	conflicts, err := d.conflicts(rs, pr)
	if err != nil {
		return err
	}
	if len(conflicts) > 0 {
		return fmt.Errorf("%w: %w: #%d: %s", eventlog.ErrNotAllowed, ErrMergeConflicts, pr.number, strings.Join(conflicts, ", "))
	}
	if method != gitmodel.Rebase {
		return nil
	}
	err = d.rebaseable(rs, pr, pr.number)
	if errors.Is(err, ErrNotRebaseable) {
		return unmodelledQueue("enqueuing a pull request the queue can't rebase (Q41)")
	}
	return err
}

// readyToQueue refuses a pull request the queue's method couldn't merge now (queueable),
// or for all that its base's layers hold a merge for, in the merge's order, whoever
// asks: nobody gets past a layer, exempt or not. The list of who may push alone is asked
// of who does (Q44).
func (d *Domain) readyToQueue(ev eventlog.Event, a access, pr *pull, layers []Layer, method gitmodel.MergeMethod) error {
	if err := d.queueable(a.rs, pr, method); err != nil {
		return err
	}
	if err := d.checkJobQueues(ev, a, pr, method); err != nil {
		return err
	}
	var held []heldLayer
	m := d.merging(ev, a, pr, layers, method)
	for _, l := range layers {
		gates := slices.DeleteFunc(m.gates(l), func(g mergeGate) bool {
			if g.block == BlockRestricted {
				return m.held(l, g.block, g.refusal) == nil
			}
			return g.refusal == nil || g.block == BlockBehind || g.block == BlockMergeQueue
		})
		if len(gates) > 0 {
			held = append(held, heldLayer{l, gates})
		}
	}
	if len(held) == 0 {
		return nil
	}
	violations, err := mergeViolations(held, method, func() (string, error) {
		head, _, _ := d.span(a.rs, pr)
		return checksTogether(layers, d.layerChecks(layers, a.rs.gateReports(head, ev.At)), func(Layer) (bool, error) { return true, nil })
	})
	if err != nil {
		return err
	}
	return fmt.Errorf("%w: #%d into the queue of %q in %s: %w", eventlog.ErrNotAllowed, pr.number, pr.base, a.rs.fullName, &protectedError{kind: BranchUpdate, violations: violations})
}

// merging is a pull request as a merge finds it, from the maps.
//
// 405: a queue's checks read it from the rows (prproj's mergingNow), and this goes.
func (d *Domain) merging(ev eventlog.Event, a access, pr *pull, layers []Layer, method gitmodel.MergeMethod) Merging {
	head, _, _ := d.span(a.rs, pr)
	m := Merging{
		Repo: a.rs.fullName, Number: pr.number, Base: pr.base, Method: method, By: d.ruleActor(ev, a), Queued: pr.queued != nil,
		Behind: !d.baseInHead(a.rs, pr), Unresolved: a.rs.conversationsOpen(pr, layers), Signatures: d.pullSignatures(a.rs, pr, layers),
		Decisions: map[RuleSource]Decision{}, Checks: d.layerChecks(layers, a.rs.gateReports(head, ev.At)),
	}
	for _, l := range layers {
		m.Decisions[l.Source] = d.decision(a.rs, pr, a.rs.fullName, []Layer{l})
	}
	return m
}

// checkJobQueues is checkJobRef for what a job's token would have a queue land, which is
// the queue's doing then and no job's.
func (d *Domain) checkJobQueues(ev eventlog.Event, a access, pr *pull, method gitmodel.MergeMethod) error {
	if ev.Job == 0 {
		return nil
	}
	commits, err := d.planMerge(a.rs, pr, PRMerged{Repo: a.rs.fullName, Number: pr.number, Method: method}, ev)
	if err != nil {
		return err
	}
	return d.checkJobRef(ev, a, d.git(a.rs), gitmodel.HeadsPrefix+pr.base, commits[len(commits)-1].SHA, commits...)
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

func (p PRDequeued) check(d *Domain, ev eventlog.Event) error {
	_, pr, err := d.pullPushAccess(ev, p.Repo, p.Number)
	if errors.Is(err, eventlog.ErrNotAllowed) {
		if _, own, readErr := d.pullAccess(ev, p.Repo, p.Number, orgdomain.Read); readErr == nil && own.isAuthor(ev.Actor) {
			return unmodelledQueue("dequeuing one's own pull request without write (Q15)")
		}
	}
	if err != nil {
		return err
	}
	if pr.queued == nil {
		return unmodelledQueue("dequeuing a pull request that isn't in a queue (Q15)")
	}
	return nil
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
	return unmodelledQueue("a client's branch under %s/ (Q8)", QueueBranches)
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
	switch rs, pr := d.queuedHead(a.rs.fullName, branch); {
	case pr == nil:
		return nil
	default:
		return HeadQueued(pr.number, rs != a.rs)
	}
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
	return unmodelledQueue("%s while it is in a merge queue: #%d (Q13)", what, number)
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
