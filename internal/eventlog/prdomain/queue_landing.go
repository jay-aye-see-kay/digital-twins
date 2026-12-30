package prdomain

import (
	"cmp"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// What a merge queue does by itself (card 256, docs/merge-queue.md#which-entries-land):
// it lands what is ready, throws out what may not be merged any more, and gives up on
// checks that never report. Each is a write the twin makes (prproj's check_queue.go), by the
// queue's bot. All of it is believed.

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
	if n = rule.Ready(groupedFront(entries)); n > 0 && n < rule.MinMerge {
		from = entries[0].At.Add(time.Duration(rule.MinMergeWait) * time.Minute)
	}
	return rule.Ready(rule.landsOnce(entries)), from
}

// Ready is how many of these entries from the front, each with a group, the checks let
// land: with ALLGREEN those before the first that hasn't passed, and with HEADGREEN
// those up to the last that has, whatever became of the ones ahead of it.
func (q MergeQueueRule) Ready(entries []PlannedEntry) (n int) {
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

// 406: for the merge groups' runs (groupTriggers) alone, and goes with them.
//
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

var _ eventlog.Waker = (*Domain)(nil)

// Wake implements eventlog.Waker: the runs that wait (wakeHeld), or a schedule's (wakeSchedules).
func (d *Domain) Wake(skip eventlog.Skip) (at time.Time, next eventlog.Draft, ok bool) {
	offer := func(when time.Time, d eventlog.Draft) {
		if (!ok || when.Before(at)) && !skip(when, d) {
			at, next, ok = when, d, true
		}
	}
	d.wakeHeld(offer)
	d.wakeSchedules(offer)
	return at, next, ok
}

func (p MergeGroupMerged) apply(d *Domain, ev eventlog.Event) {
	rs := d.state(p.Repo)
	g := d.git(rs)
	for _, n := range p.Numbers {
		d.freeze(rs, rs.prs[n]) // the commits each spans, before the landing moves the base
	}
	for _, n := range p.Numbers {
		pr := rs.prs[n]
		pr.queued.deleteBranch(g, p.Branch)
		g.SetBranch(p.Branch, pr.queued.Group.Commit) // the last is where it stays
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

// allowed is an event right after the last by an actor, if it can be recorded.
func (d *Domain) allowed(last eventlog.Event, actor string, p eventlog.Payload) (eventlog.Draft, bool) {
	err := d.Check(eventlog.Event{Seq: last.Seq + 1, At: last.At, Actor: actor, Payload: p})
	return eventlog.Draft{Actor: actor, Payload: p}, err == nil
}
