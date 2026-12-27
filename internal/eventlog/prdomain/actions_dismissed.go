package prdomain

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
)

// The harness dismisses workflow runs that the twin couldn't start (card 345,
// docs/actions.md#a-run-that-isnt-started): those that are there, or with a standing
// dismissal those to come too.

// StandingDismissal is a dismissal of the runs of a repository that can't be started, from
// the event Since on: of the workflow file Path unless it is "", and for the reason Reason
// alone unless it is "".
type StandingDismissal struct {
	Repo, Path, Reason string
	Since              int64
	// Dismissed is how many it dismissed, those of the event itself too.
	Dismissed int
}

// missingReasons are the names of the reasons for which a run isn't started
// (NotStarted.Why): those of a file, and those of what triggered it.
func missingReasons() map[string]bool {
	out := map[string]bool{
		"approval-needed": true, "event-unbuilt": true, "event-unclear": true, "run-refused": true, "runs-too-many": true,
		workflowfile.ErrPattern.Error(): true, workflowfile.ErrSchedule.Error(): true, "schedules-too-many": true, errRenameUnclear.Error(): true,
	}
	for _, r := range workflowfile.Reasons() {
		out[string(r)] = true
	}
	for _, r := range workflowplan.Reasons() {
		out[string(r)] = true
	}
	return out
}

// Reasons are the names in Why, which has each beside where it is and in words.
func (n NotStarted) Reasons() []string {
	known, out := missingReasons(), make([]string, 0, len(n.Why))
	for _, why := range n.Why {
		for part := range strings.SplitSeq(why, ": ") {
			if known[part] {
				if !slices.Contains(out, part) {
					out = append(out, part)
				}
				break
			}
		}
	}
	return out
}

// dismissedBy says that a dismissal of an event, a file and a reason, each for any if it is
// zero, is of the run: for a reason, one that nothing else keeps from being started.
func (n NotStarted) dismissedBy(seq int64, path, reason string) bool {
	return (seq == 0 || seq == n.Seq) && (path == "" || path == n.Path) && (reason == "" || slices.Equal(n.Reasons(), []string{reason}))
}

// miss keeps a run that couldn't be started, unless a standing dismissal is of it.
func (rs *repoState) miss(n NotStarted) {
	for i, s := range rs.standing {
		if n.dismissedBy(0, s.Path, s.Reason) {
			rs.standing[i].Dismissed++
			return
		}
	}
	rs.notStarted = append(rs.notStarted, n)
}

func (rs *repoState) standingOf(p orgdomain.WorkflowRunsDismissed) int {
	return slices.IndexFunc(rs.standing, func(s StandingDismissal) bool { return s.Path == p.Path && s.Reason == p.Reason })
}

// checkRunsDismissal refuses one of nothing (orgdomain.KnowRunsNotStarted).
func (d *Domain) checkRunsDismissal(p orgdomain.WorkflowRunsDismissed) error {
	if known := missingReasons(); p.Reason != "" && !known[p.Reason] {
		return fmt.Errorf("%w: no run isn't started for a reason named %q, want one of %s", eventlog.ErrInvalid, p.Reason, strings.Join(slices.Sorted(maps.Keys(known)), ", "))
	}
	rs := d.current(p.Repo)
	switch {
	case p.Standing == nil:
		if rs != nil && slices.ContainsFunc(rs.notStarted, func(n NotStarted) bool { return n.dismissedBy(p.Seq, p.Path, p.Reason) }) {
			return nil
		}
		return fmt.Errorf("%w: a workflow run of %s that wasn't started, of event %d (0 for any), file %q and reason %q (none for any)", eventlog.ErrReference, p.Repo, p.Seq, p.Path, p.Reason)
	case !*p.Standing && (rs == nil || rs.standingOf(p) < 0):
		return fmt.Errorf("%w: a standing dismissal in %s of the file %q and the reason %q", eventlog.ErrReference, p.Repo, p.Path, p.Reason)
	case *p.Standing && rs != nil && rs.standingOf(p) >= 0:
		return fmt.Errorf("%w: a standing dismissal in %s of the file %q and the reason %q", eventlog.ErrExists, p.Repo, p.Path, p.Reason)
	}
	return nil
}

// dismissRuns forgets runs that couldn't be started: those that the harness dismisses, and
// without a repository those of the ones it turned the switch off for. What they held is
// asked again.
func (d *Domain) dismissRuns(ev eventlog.Event, p orgdomain.WorkflowRunsDismissed) {
	if p.Standing != nil && !*p.Standing {
		rs := d.state(p.Repo)
		i := rs.standingOf(p)
		rs.standing = slices.Delete(rs.standing, i, i+1)
		return
	}
	if p.Repo != "" {
		d.state(p.Repo) // of which nothing may have been kept yet
	}
	for _, rs := range d.repos {
		if p.Repo == "" && !d.org.StartsRuns(rs.fullName) || p.Repo != "" && d.current(p.Repo) == rs {
			was := len(rs.notStarted)
			rs.notStarted = slices.DeleteFunc(rs.notStarted, func(n NotStarted) bool { return n.dismissedBy(p.Seq, p.Path, p.Reason) })
			if p.Standing != nil {
				rs.standing = append(rs.standing, StandingDismissal{Repo: rs.fullName, Path: p.Path, Reason: p.Reason, Since: ev.Seq, Dismissed: was - len(rs.notStarted)})
			}
		}
	}
	d.runQueues(ev)
}

// StandingDismissals are those of every repository, in the order they were told.
func (d *Domain) StandingDismissals() []StandingDismissal {
	var out []StandingDismissal
	for name, rs := range d.repos {
		if d.current(name) != rs {
			continue
		}
		for _, s := range rs.standing {
			s.Repo = rs.fullName
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(a, b StandingDismissal) int { return int(a.Since - b.Since) })
	return out
}
