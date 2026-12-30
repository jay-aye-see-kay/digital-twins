package prdomain

import (
	"fmt"
	"slices"
	"strings"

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
