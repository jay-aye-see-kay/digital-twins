package prdomain

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
)

// Handing a job to a runner (docs/actions.md#handing-a-job-to-a-runner): GitHub gives a
// runner its job with the contexts worked out, in a protocol of its own. The twin worked
// them out to plan the run, and keeps them here for whoever plays a runner. A run that
// somebody told, with its plan, has none: the file and the trigger were theirs.

// runHand is what the twin knew of a run as it started it, the text of its workflow file
// and the commit that it was read from.
type runHand struct {
	context workflowplan.Context
	file    string
	from    string
}

// handing is a run that the twin starts, not yet requested, with what it knows of it.
type handing struct {
	draft eventlog.Draft
	hand  *runHand
}

// handed takes what the twin knew of a run that it starts now, nil for one that it didn't.
func (d *Domain) handed(ev eventlog.Event) *runHand {
	i := slices.IndexFunc(d.handing, func(h handing) bool {
		return h.draft.Actor == ev.Actor && reflect.DeepEqual(h.draft.Payload, ev.Payload)
	})
	if i < 0 {
		return nil
	}
	hand := d.handing[i].hand
	d.handing = slices.Delete(d.handing, i, i+1)
	return hand
}

// JobHandOff is a job as a runner is handed it: what GitHub has worked out of it by then.
type JobHandOff struct {
	Repo string
	// Run, Number and Attempt are its run's, and Job its own ID.
	Run             int64
	Number, Attempt int
	Job             int64
	Status          CheckStatus
	// Stopping says that its runner was asked to stop it, by a cancel or by a failure in its
	// matrix: it goes on with the steps that run even so, for five minutes at most.
	Stopping bool
	Planned  PlannedJob
	// Path, File and From are the workflow file, its text, and the commit it was read from.
	Path, File, From string
	// GitHub is the `github` context by property, Inputs `inputs`, and Vars `vars` as the run
	// was planned with them.
	GitHub map[string]workflowplan.Value
	Inputs workflowplan.Value
	Vars   workflowplan.Value
	// Secrets are those the job has, but for GITHUB_TOKEN: none for a fork's pull request
	// ("secrets are not passed to the runner when a workflow is triggered from a forked
	// repository", documented). One that is sealed has a value nobody can read.
	Secrets []orgdomain.ActionsValue
	// Needs are the jobs it needs, with their results and the outputs that were told.
	Needs []workflowplan.Needed
	// Index and Total are its place among the jobs of its matrix, from 0, and how many they
	// are: `strategy.job-index` and `strategy.job-total`.
	Index, Total int
}

// ErrContextsUntold is a job of a run that somebody told with its plan, so that nobody
// worked out its contexts.
var ErrContextsUntold = errors.New("the twin didn't start the run from a workflow file, so nobody worked out its contexts")

// HandOff is a job of a workflow run as a runner is handed it. One that isn't there is
// eventlog.ErrReference, and one of a run that the twin didn't start ErrContextsUntold.
func (d *Domain) HandOff(repo string, job int64) (JobHandOff, error) {
	rs := d.current(repo)
	if rs == nil || rs.check == nil || rs.check.runs[job] == nil || rs.check.runs[job].job == 0 {
		return JobHandOff{}, fmt.Errorf("%w: job %d in %s", eventlog.ErrReference, job, repo)
	}
	cs := rs.check
	run := cs.runs[job]
	s := cs.suite[run.suite]
	if s.hand == nil {
		return JobHandOff{}, fmt.Errorf("%w: %w: job %d: tell its runner what it needs yourself", eventlog.ErrInvalid, ErrContextsUntold, job)
	}
	if run.attempt != s.attempt {
		return JobHandOff{}, fmt.Errorf("%w: job %d is of attempt %d of its run, which has had another since", eventlog.ErrInvalid, job, run.attempt)
	}
	planned := s.plan[run.job-1]
	out := JobHandOff{
		Repo: rs.fullName, Run: s.run, Number: s.number, Attempt: s.attempt, Job: job, Status: run.status, Stopping: !run.stopping.IsZero(), Planned: planned,
		Path: s.workflow, File: s.hand.file, From: s.hand.from, GitHub: map[string]workflowplan.Value{}, Inputs: s.hand.context.Inputs, Vars: s.hand.context.Vars,
	}
	if s.from != fromFork {
		out.Secrets = d.org.ActionsSecrets(rs.fullName)
	}
	maps.Copy(out.GitHub, s.hand.context.GitHub)
	// What a plan can't have, as a re-run has the first attempt's, and a step has.
	out.GitHub["run_attempt"] = workflowplan.Text(strconv.Itoa(s.attempt))
	out.GitHub["triggering_actor"] = workflowplan.Text(s.by)
	out.GitHub["job"] = workflowplan.Text(planned.Key)
	pj := s.plan.with(cs.jobs(s), s.stop)
	for _, key := range planned.Needs {
		r := pj.result(key)
		out.Needs = append(out.Needs, workflowplan.Needed{Job: key, Result: r.own.neededResult(), Outputs: r.outputs})
	}
	places := pj.places[planned.Key]
	out.Index, out.Total = slices.Index(places, run.job-1), len(places)
	return out, nil
}
