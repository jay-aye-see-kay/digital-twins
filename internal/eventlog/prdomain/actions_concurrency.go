package prdomain

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Concurrency of workflow runs and jobs (card 332, docs/actions.md#concurrency). A run, or a
// job, comes into its repository's group of a name as an event makes it, or lets it: the
// first there holds the group, and the others are pending until they are first. Who that is
// and who has to go is Arrive's to say, which the domain and the projection both ask. What
// comes of it is the twin's, each an event of its own: a run is asked to stop, a job is
// cancelled, and one whose turn has come is queued (checkState.runChanged).

// MaxPendingInGroup is how many can wait in a group whose newest says `queue: max` ("Up to
// 100 jobs or workflow runs can be pending in the concurrency group").
const MaxPendingInGroup = 100

// The values of `queue`. "" is QueueSingle.
const (
	QueueSingle = "single"
	QueueMax    = "max"
)

// Concurrency is a file's `concurrency`, of a run or of a job, worked out.
type Concurrency struct {
	// Group is the name, told apart without its case in the repository.
	Group string `json:"group"`
	// CancelInProgress is that what holds the group is to end, and not only what waits in it.
	CancelInProgress bool `json:"cancel_in_progress,omitempty"`
	// Queue is QueueMax for one that waits behind those that wait already.
	Queue string `json:"queue,omitempty"`
}

func (c *Concurrency) check(of string) error {
	switch {
	case c == nil:
	case strings.TrimSpace(c.Group) == "":
		return fmt.Errorf("%w: the concurrency of %s needs its group's name", eventlog.ErrInvalid, of)
	case c.Queue != "" && c.Queue != QueueSingle && c.Queue != QueueMax:
		return fmt.Errorf("%w: the concurrency of %s has the queue %q", eventlog.ErrInvalid, of, c.Queue)
	case c.Queue == QueueMax && c.CancelInProgress:
		return fmt.Errorf("%w: the concurrency of %s has queue: max with cancel_in_progress, which GitHub refuses", eventlog.ErrInvalid, of)
	}
	return nil
}

// name is the group's, "" for none.
func (c *Concurrency) name() string {
	if c == nil {
		return ""
	}
	return c.Group
}

// GroupMember is a workflow run in a concurrency group, by its check suite, or a job of it, by
// its check run, 0 for the run itself.
type GroupMember struct{ Suite, Job int64 }

// Arrival is what becomes of a group as a member comes.
type Arrival struct {
	// Members are those in it now, in the order they came, the first of which holds it.
	Members []GroupMember
	// Gone are those that don't wait any longer and are to be cancelled: those that did, or
	// the one that came.
	Gone []GroupMember
	// Stop is that the one that holds it is to be cancelled too, and holds it until it is over.
	Stop bool
}

// Arrive has a member come into a group:
//
//   - The first holds it, and any other waits, behind those that wait (documented, but that
//     GitHub promises no order).
//   - By default one waits at most: "any existing pending job or workflow in the same
//     concurrency group will be canceled and the new queued job or workflow will take its
//     place". Whatever queue those asked for: the one that comes decides (believed).
//   - With queue: max it is cancelled itself if 100 wait.
//   - A job whose own run holds the group would wait for good, and is cancelled (believed,
//     docs/actions.md, open question A62). With cancel-in-progress its run is, too.
func Arrive(members []GroupMember, m GroupMember, how Concurrency) Arrival {
	members = slices.Clone(members)
	switch {
	case len(members) == 0:
		return Arrival{Members: []GroupMember{m}}
	case members[0] == GroupMember{Suite: m.Suite}, how.Queue == QueueMax && len(members) > MaxPendingInGroup:
		return Arrival{Members: members, Gone: []GroupMember{m}, Stop: how.CancelInProgress}
	case how.Queue == QueueMax:
		return Arrival{Members: append(members, m)}
	}
	return Arrival{Members: []GroupMember{members[0], m}, Gone: members[1:], Stop: how.CancelInProgress}
}

// comes has a workflow run or a job come into its group, whoever it is that this changes the
// next step of. Its own run's is still to be worked out (runChanged).
func (d *Domain) comes(rs *repoState, m GroupMember, how Concurrency, at time.Time) {
	cs := rs.checks()
	group := fold(how.Group)
	a := Arrive(cs.groups[group], m, how)
	cs.groups[group] = a.Members
	changed := a.Gone
	if a.Stop {
		changed = append(changed, a.Members[0])
	}
	if m.Job == 0 {
		cs.suite[m.Suite].waits = a.Members[0] != m
	}
	for _, other := range changed {
		if other.Job == 0 {
			cs.suite[other.Suite].superseded = true
		} else {
			cs.runs[other.Job].superseded = true
		}
	}
	for _, other := range changed {
		if other.Suite != m.Suite {
			d.runChanged(rs, other.Suite, at)
		}
	}
}

// jobComes has a job come into its group, if the event says so.
func (d *Domain) jobComes(rs *repoState, job int64, group string, at time.Time) {
	if group == "" {
		return
	}
	run := rs.check.runs[job]
	run.entered = true
	d.comes(rs, GroupMember{run.suite, job}, *rs.check.suite[run.suite].plan[run.job-1].Concurrency, at)
}

// leaves has a workflow run or a job that is over leave its group. If it held it, the next
// does.
func (d *Domain) leaves(rs *repoState, m GroupMember, name string, at time.Time) {
	if name == "" {
		return
	}
	cs, group := rs.checks(), fold(name)
	members := cs.groups[group]
	i := slices.Index(members, m)
	if i < 0 {
		return
	}
	members = slices.Delete(slices.Clone(members), i, i+1)
	if cs.groups[group] = members; len(members) == 0 {
		delete(cs.groups, group)
		return
	}
	if i > 0 {
		return
	}
	if members[0].Job == 0 {
		cs.suite[members[0].Suite].waits = false
	}
	d.runChanged(rs, members[0].Suite, at)
}

// allLeave has a workflow run that is deleted and all its jobs leave their groups.
func (d *Domain) allLeave(rs *repoState, suite int64, at time.Time) {
	cs := rs.checks()
	s := cs.suite[suite]
	for _, id := range s.runs {
		if run := cs.runs[id]; run.entered {
			d.leaves(rs, GroupMember{suite, id}, s.plan[run.job-1].Concurrency.name(), at)
		}
	}
	d.leaves(rs, GroupMember{Suite: suite}, s.group.name(), at)
}

// holds says a job holds its group.
func (cs *checkState) holds(suite, job int64, name string) bool {
	members := cs.groups[fold(name)]
	return len(members) > 0 && members[0] == GroupMember{suite, job}
}

// queueing is the status that a job of the suite gets whose needs are over and that isn't
// skipped, and the group it comes into with it, "" for none. It is pending while its run is,
// while as many jobs of its matrix as may run at once do (max-parallel), and while its own
// group is taken.
func (cs *checkState) queueing(s *checkSuite, place int) (CheckStatus, string) {
	name := s.plan[place-1].Concurrency.name()
	switch {
	case s.waits || !cs.hasSlot(s, place):
		return CheckPending, ""
	case name != "" && len(cs.groups[fold(name)]) > 0:
		return CheckPending, name
	}
	return cs.gated(s, place), name
}

// hasSlot says that fewer of a matrix's jobs than may run at once have been let. One that waits
// for its group counts (twin).
func (cs *checkState) hasSlot(s *checkSuite, place int) bool {
	j := s.plan[place-1]
	if j.MaxParallel == 0 {
		return true
	}
	let := 0
	for i, other := range s.plan {
		run := cs.runs[s.jobs[i+1]]
		if other.Key == j.Key && run != nil && run.status != CheckCompleted && (run.status != CheckPending || run.entered) {
			let++
		}
	}
	return let < j.MaxParallel
}

// letting is what a pending job's turn brings: it is queued, or comes into its own group and
// waits there. The plan's first is let first (twin). nil if none's has come.
func (cs *checkState) letting(id int64, s *checkSuite) runStep {
	for i, j := range s.plan {
		job := s.jobs[i+1]
		run := cs.runs[job]
		if run == nil || run.status != CheckPending {
			continue
		}
		if run.entered {
			if cs.holds(id, job, j.Concurrency.name()) {
				return func(repo string) eventlog.Payload {
					if !cs.mayDeploy(s, i+1) {
						return CheckRunUpdated{Repo: repo, Run: job, Conclusion: ConclusionFailure}
					}
					return CheckRunUpdated{Repo: repo, Run: job, Status: cs.gated(s, i+1)}
				}
			}
			continue
		}
		if s.waits || !cs.hasSlot(s, i+1) {
			continue
		}
		return func(repo string) eventlog.Payload {
			status, group := cs.queueing(s, i+1)
			if status != CheckPending && !cs.mayDeploy(s, i+1) {
				return CheckRunUpdated{Repo: repo, Run: job, Conclusion: ConclusionFailure}
			}
			return CheckRunUpdated{Repo: repo, Run: job, Status: status, Concurrency: group}
		}
	}
	return nil
}
