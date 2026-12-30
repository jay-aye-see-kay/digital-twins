package webhook

import (
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// TestTellings: what each change is told as.
func TestTellings(t *testing.T) {
	t.Parallel()
	command := func(was, now jobs.State) builddomain.JobChange {
		return builddomain.JobChange{Kind: steps.KindCommand, Was: was, State: now}
	}
	wait := builddomain.JobChange{Kind: steps.KindWait, Was: jobs.Waiting, State: jobs.Finished}
	opened := builddomain.JobChange{Kind: steps.KindBlock, Was: jobs.Blocked, State: jobs.Unblocked, Opened: true}
	for name, c := range map[string]struct {
		cause     write.Type
		was, now  jobs.BuildState
		jobs      []builddomain.JobChange
		want      string
		withholds string
	}{
		"a new build": {
			was: "", now: jobs.BuildScheduled, jobs: []builddomain.JobChange{command("", jobs.Scheduled), command("", jobs.Broken), command("", jobs.Waiting)},
			want: "build.scheduled job.finished:1 job.scheduled:0",
		},
		"one that begins with a block":     {was: "", now: jobs.BuildBlocked, jobs: []builddomain.JobChange{{Kind: steps.KindBlock, State: jobs.Blocked}}, want: "build.scheduled build.finished"},
		"one with nothing to run":          {was: "", now: jobs.BuildNotRun, jobs: []builddomain.JobChange{command("", jobs.Broken)}, want: "build.scheduled job.finished:0 build.finished"},
		"a job taken":                      {was: jobs.BuildScheduled, now: jobs.BuildScheduled, jobs: []builddomain.JobChange{command(jobs.Scheduled, jobs.Accepted)}},
		"the first job begins":             {was: jobs.BuildScheduled, now: jobs.BuildRunning, jobs: []builddomain.JobChange{command(jobs.Accepted, jobs.Running)}, want: "job.started:0 build.running"},
		"another begins":                   {was: jobs.BuildRunning, now: jobs.BuildRunning, jobs: []builddomain.JobChange{command(jobs.Accepted, jobs.Running)}, want: "job.started:0"},
		"one ends, and a wait":             {was: jobs.BuildRunning, now: jobs.BuildRunning, jobs: []builddomain.JobChange{command(jobs.Running, jobs.Finished), wait, command(jobs.Waiting, jobs.Scheduled)}, want: "job.finished:0 job.finished:1 job.scheduled:2", withholds: "job.finished:1"},
		"one fails beside another":         {was: jobs.BuildRunning, now: jobs.BuildFailing, jobs: []builddomain.JobChange{command(jobs.Running, jobs.Finished)}, want: "job.finished:0 build.failing"},
		"the last fails":                   {was: jobs.BuildFailing, now: jobs.BuildFailed, jobs: []builddomain.JobChange{command(jobs.Running, jobs.Finished), command(jobs.Waiting, jobs.WaitingFailed)}, want: "job.finished:0 build.finished"},
		"a block is reached":               {was: jobs.BuildRunning, now: jobs.BuildBlocked, jobs: []builddomain.JobChange{command(jobs.Running, jobs.Finished)}, want: "job.finished:0 build.finished"},
		"a block beside a job that runs":   {was: jobs.BuildRunning, now: jobs.BuildRunning, jobs: []builddomain.JobChange{command(jobs.Running, jobs.Finished)}, want: "job.finished:0"},
		"it is opened":                     {was: jobs.BuildBlocked, now: jobs.BuildRunning, jobs: []builddomain.JobChange{opened, command(jobs.Blocked, jobs.Scheduled)}, want: "job.activated:0 build.running job.scheduled:1"},
		"opened before anything ran":       {was: jobs.BuildBlocked, now: jobs.BuildScheduled, jobs: []builddomain.JobChange{opened, command(jobs.Blocked, jobs.Scheduled)}, want: "job.activated:0 build.scheduled job.scheduled:1", withholds: "build.scheduled"},
		"opened, and the next is reached":  {was: jobs.BuildBlocked, now: jobs.BuildBlocked, jobs: []builddomain.JobChange{opened, command(jobs.Blocked, jobs.Waiting)}, want: "job.activated:0 build.finished"},
		"one of two that were reached":     {was: jobs.BuildBlocked, now: jobs.BuildBlocked, jobs: []builddomain.JobChange{opened}, want: "job.activated:0 build.finished"},
		"the last block":                   {was: jobs.BuildBlocked, now: jobs.BuildPassed, jobs: []builddomain.JobChange{opened}, want: "job.activated:0 build.finished"},
		"cancelled, with a job that runs":  {was: jobs.BuildRunning, now: jobs.BuildCanceling, jobs: []builddomain.JobChange{command(jobs.Running, jobs.Canceling), command(jobs.Waiting, jobs.Canceled), {Kind: steps.KindBlock, Was: jobs.Blocked, State: jobs.Canceled}}, want: "job.finished:1"},
		"and that has stopped":             {was: jobs.BuildCanceling, now: jobs.BuildCanceled, jobs: []builddomain.JobChange{command(jobs.Canceling, jobs.Canceled)}, want: "job.finished:0 build.finished"},
		"a job that had to wait again":     {was: jobs.BuildRunning, now: jobs.BuildRunning, jobs: []builddomain.JobChange{command(jobs.Running, jobs.Finished), {Kind: steps.KindCommand, Was: jobs.Waiting, State: jobs.Scheduled, Again: true}}, want: "job.finished:0 job.scheduled:1", withholds: "job.scheduled:1"},
		"a timeout begins":                 {was: jobs.BuildRunning, now: jobs.BuildRunning, jobs: []builddomain.JobChange{command(jobs.Running, "timing_out")}},
		"a timeout":                        {was: jobs.BuildRunning, now: jobs.BuildFailed, jobs: []builddomain.JobChange{command("timing_out", "timed_out")}, want: "job.finished:0 build.finished"},
		"an expiry":                        {was: jobs.BuildScheduled, now: jobs.BuildFailed, jobs: []builddomain.JobChange{command(jobs.Scheduled, "expired")}, want: "job.finished:0 build.finished"},
		"a retry of a failed build":        {was: jobs.BuildFailed, now: jobs.BuildRunning, jobs: []builddomain.JobChange{command("", jobs.Scheduled), command(jobs.WaitingFailed, jobs.Waiting)}, want: "build.running job.scheduled:0"},
		"a retry while others run":         {was: jobs.BuildFailing, now: jobs.BuildRunning, jobs: []builddomain.JobChange{command("", jobs.Scheduled)}, want: "build.running job.scheduled:0", withholds: "build.running"},
		"a lifetime over at a block":       {cause: "build_lifetime_reached", was: jobs.BuildBlocked, now: jobs.BuildPassed},
		"a lifetime over that cancels one": {cause: "build_lifetime_reached", was: jobs.BuildBlocked, now: jobs.BuildCanceled, jobs: []builddomain.JobChange{command(jobs.Blocked, jobs.Canceled)}, want: "job.finished:0 build.finished"},
		"a lifetime over at work":          {cause: "build_lifetime_reached", was: jobs.BuildRunning, now: jobs.BuildCanceling, jobs: []builddomain.JobChange{command(jobs.Running, jobs.Canceling)}},
	} {
		tells := tellings(c.cause, builddomain.BuildChange{Was: c.was, State: c.now, Jobs: c.jobs})
		all, withheld := make([]string, 0, len(tells)), []string(nil)
		for _, told := range tells {
			text := told.event
			if told.job >= 0 {
				text += ":" + strconv.Itoa(told.job)
			}
			if all = append(all, text); told.withheld != "" {
				withheld = append(withheld, text)
			}
		}
		if got := strings.Join(all, " "); got != c.want || strings.Join(withheld, " ") != c.withholds {
			t.Errorf("%s: %s, withheld %v, want %s and %q", name, got, withheld, c.want, c.withholds)
		}
	}
}
