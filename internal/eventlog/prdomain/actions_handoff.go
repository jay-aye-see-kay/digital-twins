package prdomain

import (
	"errors"
	"maps"
	"slices"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
)

// Handing a job to a runner (docs/actions.md#handing-a-job-to-a-runner): GitHub gives a
// runner its job with the contexts worked out, in a protocol of its own. The twin worked
// them out to plan the run, and keeps them with it for whoever plays a runner. A run that
// somebody told, with its plan, has none: the file and the trigger were theirs.

// RunHand is what the twin knew of a run as it started it: its contexts, the text of its
// workflow file, and the commit that it was read from.
type RunHand struct {
	GitHub       map[string]workflowplan.Value
	Inputs, Vars workflowplan.Value
	File, From   string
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

// HandOff is the job at a place of the run's plan as a runner is handed it, but for the secrets, and
// what isn't in a RunNow: its workflow's path and its number.
func (r RunNow) HandOff(place int, hand RunHand) JobHandOff {
	planned, job := r.Plan[place-1], r.Jobs[place]
	out := JobHandOff{
		Repo: r.Repo, Run: r.Run, Attempt: r.Attempt, Job: job.ID, Status: job.Status, Stopping: !job.Told.IsZero(), Planned: planned,
		File: hand.File, From: hand.From, GitHub: maps.Clone(hand.GitHub), Inputs: hand.Inputs, Vars: hand.Vars,
	}
	// What a plan can't have, as a re-run has the first attempt's, and a step has.
	out.GitHub["run_attempt"] = workflowplan.Text(strconv.Itoa(r.Attempt))
	out.GitHub["triggering_actor"] = workflowplan.Text(r.By)
	out.GitHub["job"] = workflowplan.Text(planned.Key)
	pj := r.Plan.with(r.jobs(), r.Stop)
	for _, key := range planned.Needs {
		n := pj.result(key)
		out.Needs = append(out.Needs, workflowplan.Needed{Job: key, Result: n.own.neededResult(), Outputs: n.outputs})
	}
	places := pj.places[planned.Key]
	out.Index, out.Total = slices.Index(places, place-1), len(places)
	return out
}
