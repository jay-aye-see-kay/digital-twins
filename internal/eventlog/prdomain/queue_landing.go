package prdomain

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// What a merge queue does by itself (card 256, docs/merge-queue.md#which-entries-land):
// it lands what is ready, throws out what may not be merged any more, and gives up on
// checks that never report. Each is an event the log makes (Domain.Follow,
// Domain.Wake), by the queue's bot. All of it is believed.

// Event types for what a merge queue does by itself.
const (
	TypeMergeGroupMerged   eventlog.Type = "merge_group_merged"
	TypeMergeGroupRefused  eventlog.Type = "merge_group_refused"
	TypeMergeGroupTimedOut eventlog.Type = "merge_group_timed_out"
)

// MergeGroupMerged is the queue of a branch landing the entries in front: the branch
// moves once, to the last one's group, and each is merged, as whoever enqueued it, by
// its own group's commit. The head branches are deleted after, where the repository
// says so, each by a head_ref_deleted of theirs.
type MergeGroupMerged struct {
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
	// Numbers are the pull requests, in the queue's order.
	Numbers []int `json:"numbers"`
}

// MergeGroupRefused is the queue throwing out an entry as it comes to land it, for a
// requirement of the branch that isn't met any more: the one in front, or with HEADGREEN
// one that those ahead of it, none of which has passed, can't land without. It is a
// cause because what is asked then can have changed by anything, or by time alone.
type MergeGroupRefused struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

// MergeGroupTimedOut is the queue giving up on an entry's group, whose required checks
// didn't all report in the time the rule gives.
type MergeGroupTimedOut struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

// EventType implements eventlog.Payload.
func (MergeGroupMerged) EventType() eventlog.Type { return TypeMergeGroupMerged }

// EventType implements eventlog.Payload.
func (MergeGroupRefused) EventType() eventlog.Type { return TypeMergeGroupRefused }

// EventType implements eventlog.Payload.
func (MergeGroupTimedOut) EventType() eventlog.Type { return TypeMergeGroupTimedOut }

// ReadyToLand is how many entries from the front a queue lands next, and from when: the
// zero time for at once, and else the end of the wait for its minimum, which counts
// from when the front entry was enqueued (Q10). The maximum is of one landing, so it
// doesn't lessen what counts for the minimum.
func ReadyToLand(rule MergeQueueRule, entries []PlannedEntry) (n int, from time.Time) {
	if n = rule.ready(groupedFront(entries)); n > 0 && n < rule.MinMerge {
		from = entries[0].At.Add(time.Duration(rule.MinMergeWait) * time.Minute)
	}
	return rule.ready(rule.landsOnce(entries)), from
}

// ready is how many of these entries from the front, each with a group, the checks let
// land: with ALLGREEN those before the first that hasn't passed, and with HEADGREEN
// those up to the last that has, whatever became of the ones ahead of it.
func (q MergeQueueRule) ready(entries []PlannedEntry) (n int) {
	for i, e := range entries {
		switch {
		case e.State == QueueMergeable:
			n = i + 1
		case q.Grouping != HeadGreen:
			return n
		}
	}
	return n
}

// TimesOut is the entry whose group's checks run out of time first, and when: the
// frontmost still waiting, as none is built before one ahead of it.
func TimesOut(rule MergeQueueRule, entries []PlannedEntry) (number int, at time.Time, ok bool) {
	for _, e := range entries {
		if e.State == QueueAwaiting {
			return e.Number, e.Group.Built.Add(time.Duration(rule.CheckTimeout) * time.Minute), true
		}
	}
	return 0, time.Time{}, false
}

// standingQueue is a merge queue with entries as it is now.
type standingQueue struct {
	access

	base    string
	layers  []Layer
	rule    MergeQueueRule
	entries []PlannedEntry
}

// standingQueue is a branch's queue; false where it has none with entries, or the
// repository is archived, which stops it.
func (d *Domain) standingQueue(repo, base string) (standingQueue, bool) {
	rs := d.current(repo)
	info, _ := d.org.Repo(repo)
	if rs == nil || info.Archived {
		return standingQueue{}, false
	}
	layers := d.layers(rs, base)
	rule, err := QueueOf(layers)
	if err != nil || rule == nil {
		return standingQueue{}, false
	}
	q := standingQueue{rs: rs, info: info, base: base, layers: layers, rule: *rule}
	for _, e := range d.MergeQueue(repo, base) {
		q.entries = append(q.entries, e.PlannedEntry)
	}
	return q, len(q.entries) > 0
}

// standingQueues are all of them, the oldest repository's first, and in one the
// queue whose first entry is oldest.
func (d *Domain) standingQueues() []standingQueue {
	var repos []*repoState
	for _, rs := range d.repos {
		if len(rs.queue) > 0 && d.current(rs.fullName) == rs {
			repos = append(repos, rs)
		}
	}
	slices.SortFunc(repos, func(a, b *repoState) int { return cmp.Compare(a.repoID, b.repoID) })
	var out []standingQueue
	for _, rs := range repos {
		for _, base := range rs.queueBases() {
			if q, ok := d.standingQueue(rs.fullName, base); ok {
				out = append(out, q)
			}
		}
	}
	return out
}

// landing is what the queue does with the entries that are ready, and from when
// (ReadyToLand): it lands those in front whose requirements are still met, or, where
// that leaves none the checks let land, throws out the one whose own aren't (Q91). ok is
// false when none is ready, or whether that one may land isn't known (stillMet): the
// queue then stands still.
func (d *Domain) landing(q standingQueue) (next eventlog.Payload, from time.Time, ok bool) {
	n, from := ReadyToLand(q.rule, q.entries)
	for i, e := range q.entries[:n] {
		met, known := d.stillMet(q, q.rs.prs[e.Number])
		if known && met {
			continue
		}
		if n = q.rule.ready(q.entries[:i]); n == 0 {
			return MergeGroupRefused{Repo: q.rs.fullName, Number: e.Number}, from, known
		}
		break
	}
	if n == 0 || d.checkHeadOwners(q.access, d.git(q.rs), q.base, q.entries[n-1].Group.Commit) != nil {
		return nil, from, false // the base is another's head, and whom that asks isn't known
	}
	numbers := make([]int, n)
	for i, e := range q.entries[:n] {
		numbers[i] = e.Number
	}
	return MergeGroupMerged{Repo: q.rs.fullName, Branch: q.base, Numbers: numbers}, from, true
}

// stillMet asks a pull request's own requirements once more as the queue comes to land
// it, of nobody in particular: every layer's, but for the head's checks and its being
// up to date, which its group stands for (Q53). A restriction of who may push keeps the
// queue out. known is false where the answer isn't.
func (d *Domain) stillMet(q standingQueue, pr *pull) (met, known bool) {
	method, unknown := q.rule.Method, false
	for _, l := range q.layers {
		for _, g := range d.mergeGates(eventlog.Event{}, q.access, pr, l, PRMerged{Repo: q.rs.fullName, Number: pr.number, Method: method}) {
			if g.refusal == nil || g.block == BlockMergeQueue || g.block == BlockChecks || g.block == BlockBehind {
				continue
			}
			if _, _, words := MergeRefusal(g.refusal, method, 1); words {
				return false, true
			}
			unknown = true
		}
	}
	if unknown || !MethodAllowed(q.info.Settings, q.layers, method) {
		return false, false
	}
	if !d.deletesHead(q.info, pr) {
		return true, true
	}
	as := eventlog.Event{Actor: pr.queued.by, Payload: HeadRefDeleted{Repo: q.rs.fullName, Number: pr.number}}
	a, err := d.pushAccess(as, q.rs.fullName)
	return true, err == nil && d.undeletableHead(as, a, pr) == ""
}

// queueDraft is an event of the queue's bot.
func queueDraft(p eventlog.Payload) eventlog.Draft {
	return eventlog.Draft{Actor: orgdomain.MergeQueueBot, Payload: p}
}

// followQueues is what a merge queue does now that the last event is recorded. A wait
// that ends at that very second isn't over: more may come in it (Wake).
func (d *Domain) followQueues(last eventlog.Event, skip eventlog.Skip) (eventlog.Draft, bool) {
	for _, q := range d.standingQueues() {
		if next, from, ok := d.landing(q); ok && last.At.After(from) && !skip(last.At, queueDraft(next)) {
			return queueDraft(next), true
		}
	}
	return eventlog.Draft{}, false
}

var _ eventlog.Waker = (*Domain)(nil)

// Wake implements eventlog.Waker: the first merge queue's wait for its minimum to end,
// or the first group's time for its checks to; or what a workflow run's time brings on
// (wakeRuns), or a runner rule (wakeRules). Of those at one time a landing is first, then what a
// rule has a runner report, which is in time, then the runs that wait (wakeHeld), a schedule's (wakeSchedules), and a run's last.
func (d *Domain) Wake(skip eventlog.Skip) (at time.Time, next eventlog.Draft, ok bool) {
	offer := func(when time.Time, d eventlog.Draft) {
		if (!ok || when.Before(at)) && !skip(when, d) {
			at, next, ok = when, d, true
		}
	}
	queues := d.standingQueues()
	for _, q := range queues {
		if p, from, ready := d.landing(q); ready {
			offer(from, queueDraft(p))
		}
	}
	d.wakeRules(offer, skip)
	for _, q := range queues {
		if number, when, waits := TimesOut(q.rule, q.entries); waits {
			offer(when, queueDraft(MergeGroupTimedOut{Repo: q.rs.fullName, Number: number}))
		}
	}
	d.wakeHeld(offer)
	d.wakeSchedules(offer)
	d.wakeRuns(offer)
	return at, next, ok
}

// checkOwn checks an event the twin makes itself, which a saved log or a seed has too:
// it is the bot's, and the very one the twin would make then.
func checkOwn(ev eventlog.Event, next eventlog.Payload, from time.Time, ok bool) error {
	switch {
	case !orgdomain.IsMergeQueue(ev.Actor):
		return fmt.Errorf("%w: a %s by %q: only %s makes one", eventlog.ErrNotAllowed, ev.Type(), ev.Actor, orgdomain.MergeQueueBot)
	case !ok || !reflect.DeepEqual(next, ev.Payload):
		return fmt.Errorf("%w: a %s the merge queue doesn't call for now", eventlog.ErrInvalid, ev.Type())
	case ev.At.Before(from):
		return fmt.Errorf("%w: a %s before %s", eventlog.ErrInvalid, ev.Type(), from.Format(time.RFC3339))
	}
	return nil
}

// queueWith is the queue a pull request is in.
func (d *Domain) queueWith(repo string, number int) (standingQueue, bool) {
	rs := d.current(repo)
	if rs == nil || rs.prs[number] == nil || rs.prs[number].queued == nil {
		return standingQueue{}, false
	}
	return d.standingQueue(repo, rs.prs[number].base)
}

func (p MergeGroupMerged) check(d *Domain, ev eventlog.Event) error {
	var (
		next eventlog.Payload
		from time.Time
	)
	q, ok := d.standingQueue(p.Repo, p.Branch)
	if ok {
		next, from, ok = d.landing(q)
	}
	return checkOwn(ev, next, from, ok)
}

func (p MergeGroupRefused) check(d *Domain, ev eventlog.Event) error {
	var (
		next eventlog.Payload
		from time.Time
	)
	q, ok := d.queueWith(p.Repo, p.Number)
	if ok {
		next, from, ok = d.landing(q)
	}
	return checkOwn(ev, next, from, ok)
}

func (p MergeGroupTimedOut) check(d *Domain, ev eventlog.Event) error {
	next := MergeGroupTimedOut{Repo: p.Repo}
	var from time.Time
	q, ok := d.queueWith(p.Repo, p.Number)
	if ok {
		next.Repo = q.rs.fullName
		next.Number, from, ok = TimesOut(q.rule, q.entries)
	}
	return checkOwn(ev, next, from, ok)
}

func (p MergeGroupMerged) apply(d *Domain, ev eventlog.Event) {
	rs := d.state(p.Repo)
	g := d.git(rs)
	for _, n := range p.Numbers {
		d.freeze(rs, rs.prs[n]) // the commits each spans, before the landing moves the base
	}
	d.deletions = landedHeads{seq: ev.Seq}
	for _, n := range p.Numbers {
		pr := rs.prs[n]
		pr.queued.deleteBranch(g, p.Branch)
		g.SetBranch(p.Branch, pr.queued.Group.Commit) // the last is where it stays
		d.deletions.left = append(d.deletions.left, landedHead{p.Repo, n, pr.queued.by})
		pr.state = Merged
		rs.leaveQueue(pr)
	}
	d.moveHead(ev, p.Repo, p.Branch) // the base may be another pull request's head
}

func (p MergeGroupRefused) apply(d *Domain, _ eventlog.Event) {
	PRDequeued(p).apply(d, eventlog.Event{})
}

func (p MergeGroupTimedOut) apply(d *Domain, _ eventlog.Event) {
	pr := d.state(p.Repo).prs[p.Number]
	g := *pr.queued.Group
	g.TimedOut = true
	pr.queued.Group = &g // runQueues, in this tick, makes of it what it makes of a failure
}

// landedHeads are the head branches that a landing, or auto-merge, may still delete. They are deleted right
// after it, one by one, so any other event ends it: seq is the last of that chain.
type landedHeads struct {
	seq  int64
	left []landedHead
}

// landedHead is the head of a pull request that landed, and who enqueued it.
type landedHead struct {
	repo   string
	number int
	by     string
}

// trackDeletions takes a deletion that follows a landing off those to come.
func (d *Domain) trackDeletions(ev eventlog.Event) {
	if d.deletions.seq == ev.Seq {
		return // the landing itself
	}
	if d.deletions.seq == ev.Seq-1 && d.isStarting(ev) {
		d.deletions.seq = ev.Seq // a workflow run it started, which comes first
		return
	}
	i := -1
	if p, ok := ev.Payload.(HeadRefDeleted); ok && d.deletions.seq == ev.Seq-1 {
		i = slices.IndexFunc(d.deletions.left, func(h landedHead) bool { return h.repo == p.Repo && h.number == p.Number })
	}
	if i < 0 {
		d.deletions = landedHeads{}
		return
	}
	d.deletions = landedHeads{seq: ev.Seq, left: d.deletions.left[i+1:]}
}

// landedDeletion is the next deletion of a head that landed, by who enqueued it (Q51),
// as after a merge by hand.
func (d *Domain) landedDeletion(last eventlog.Event, skip eventlog.Skip) (eventlog.Draft, bool) {
	if d.deletions.seq != last.Seq {
		return eventlog.Draft{}, false
	}
	for _, h := range d.deletions.left {
		info, _ := d.org.Repo(h.repo)
		if !d.deletesHead(info, d.state(h.repo).prs[h.number]) {
			continue
		}
		if next, ok := d.allowed(last, h.by, HeadRefDeleted{Repo: h.repo, Number: h.number}); ok && !skip(last.At, next) {
			return next, true
		}
	}
	return eventlog.Draft{}, false
}
