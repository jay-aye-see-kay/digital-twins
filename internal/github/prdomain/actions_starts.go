package prdomain

import (
	"errors"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
)

// Workflow runs that the twin starts by itself (card 324,
// docs/actions.md#what-a-workflow-file-starts): what an event did to the refs, the pull
// requests and the merge queues is compared before it and after, each trigger finds the
// workflow files of its commit, and each file that listens and that can be planned is a run,
// requested right after the event by whoever caused it. One the twin can't make is kept with
// the reason (NotStarted). Nothing here refuses an event.

// NotStarted is a workflow run that GitHub makes, or may make, and the twin couldn't. The
// lists of runs that would have it are refused by name, until somebody tells it
// (WorkflowRunRequested) or deletes its repository.
type NotStarted struct {
	// Seq and At are of the event that triggered it, and Actor who caused that.
	Seq   int64
	At    time.Time
	Actor string
	Repo  string
	Path  string
	// Event is the trigger, with its Activity, "" for one that has none.
	Event, Activity string
	SHA, Branch     string
	// Whose says who refuses the file, or the run: GitHub too, or the twin alone.
	Whose workflowfile.Party
	// Why are the reasons, by name.
	Why []string
	// Checks are the names its jobs' checks would have, as far as the file tells.
	Checks []string
	// None is that no list is refused for it, and it is here to be seen: GitHub makes no such
	// run either, or it is all that a schedule named while the clock jumped.
	None bool
	// Place is the sequence the run would have been requested at, which says whether another
	// of its workflow on the commit is newer.
	Place int64
}

// PlanOf is a file's plan as a run's request has it.
func PlanOf(p workflowplan.Plan) Plan {
	out := make(Plan, len(p.Jobs))
	for i, j := range p.Jobs {
		out[i] = PlannedJob{
			Key: j.Key, Name: j.Name, MatrixName: j.MatrixName, MatrixLabels: j.MatrixLabels, Matrix: j.Matrix, Labels: j.Labels, Needs: j.Needs, When: JobWhen(j.When), If: j.If,
			ContinueOnError: j.ContinueOnError, FailFast: j.FailFast, TimeoutMinutes: j.TimeoutMinutes, Permissions: j.Permissions,
			MaxParallel: j.MaxParallel, Concurrency: GroupOf(j.Concurrency),
		}
		if e := j.Environment; e != nil {
			out[i].Environment = &JobEnvironment{Name: e.Name, URL: e.URL, URLExpr: e.URLExpr, NoDeployment: e.NoDeployment}
		}
	}
	return out
}

// GroupOf is a file's concurrency, worked out, as a run's request has it.
func GroupOf(c *workflowplan.Concurrency) *Concurrency {
	if c == nil {
		return nil
	}
	return &Concurrency{Group: c.Group, CancelInProgress: c.CancelInProgress, Queue: c.Queue}
}

// ErrRunStarted is a run told that the twin has started already.
var ErrRunStarted = errors.New("the twin started this workflow run itself")
