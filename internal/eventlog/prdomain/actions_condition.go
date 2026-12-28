package prdomain

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"unicode/utf16"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
)

// When a job runs (card 320, docs/actions.md#conditions-a-plan-has-no-word-for): what a planned job's when or
// if comes to, asked of what the jobs it needs came to. The conditions themselves, and
// GitHub's expressions, are workflowplan's.

// What the outputs of a job, and of a run's jobs together, may be at most ("a maximum of 1
// MB per job" and "50 MB" for a run, "approximated based on UTF-16 encoding"). That an MB is
// of 1,024 KB, and that names count, is believed.
const (
	MaxJobOutputs = 1 << 20
	MaxRunOutputs = 50 << 20
)

// condition is when the job runs, as workflowplan asks it.
func (j PlannedJob) condition() workflowplan.Condition {
	if j.If != "" {
		return workflowplan.Condition{If: j.If}
	}
	return workflowplan.Condition{When: workflowplan.When(cmp.Or(j.When, WhenSuccess))}
}

// checkIf refuses an if: that a plan can't have.
func (j PlannedJob) checkIf() error {
	if j.If == "" {
		return nil
	}
	if j.When != "" {
		return fmt.Errorf("%w: job %q has a when and an if: say one", eventlog.ErrInvalid, j.Name)
	}
	if why := j.condition().Check(j.Needs); len(why) > 0 {
		return fmt.Errorf("%w: the if of job %q: %s", eventlog.ErrInvalid, j.Name, why[0])
	}
	for i, need := range j.Needs {
		if slices.ContainsFunc(j.Needs[:i], func(other string) bool { return other != need && fold(other) == fold(need) }) {
			return unmodelled("job %q with an if, needing jobs that differ only in their case: an expression can't tell them apart", j.Name)
		}
	}
	return nil
}

// neededResult is what needs.<job_id>.result is of a job, or of a matrix by the result that
// all its jobs together have (keyResult.own); "" for one that isn't over.
func (r jobResult) neededResult() string {
	switch r {
	case jobPassed:
		return workflowplan.ResultSuccess
	case jobFailed:
		return workflowplan.ResultFailure
	case jobCancelled:
		return workflowplan.ResultCancelled
	case jobSkipped:
		return workflowplan.ResultSkipped
	case jobUnfinished:
	}
	return ""
}

// ownResult is what the jobs of a key came to together: the worst of them (believed, A41),
// and skipped only if every one was.
func (pj *planJobs) ownResult(key string) jobResult {
	all := make([]jobResult, 0, len(pj.places[key]))
	for _, i := range pj.places[key] {
		all = append(all, pj.resultOf(i))
	}
	for _, r := range []jobResult{jobUnfinished, jobFailed, jobCancelled, jobPassed} {
		if slices.Contains(all, r) {
			return r
		}
	}
	return jobSkipped
}

// outputs are those the jobs of a key have set so far, nil if one of them ended and nobody
// told its own. Of a matrix "job outputs will be combined from all jobs inside the matrix",
// and "the last matrix job that runs and sets the output will override" it (documented):
// the last to end, as outputs are worked out "at the end of each job".
func (pj *planJobs) outputs(key string) map[string]string {
	var ended []SuiteRun
	for _, i := range pj.places[key] {
		if run, ok := pj.made[i+1]; ok && run.Status == CheckCompleted {
			if run.Outputs == nil {
				return nil
			}
			ended = append(ended, run)
		}
	}
	slices.SortStableFunc(ended, func(a, b SuiteRun) int { return cmp.Compare(a.Ended, b.Ended) })
	names, out := map[string]string{}, map[string]string{} // names are told apart without their case
	for _, run := range ended {
		for name, value := range run.Outputs {
			folded := fold(name)
			if as, ok := names[folded]; ok {
				name = as
			}
			names[folded], out[name] = name, value
		}
	}
	return out
}

// facts are what a job's condition asks about. With asked it is as things are; without, as
// if nobody had asked the run to stop: a job that was cancelled then passed (keyResult), and
// its outputs aren't known.
func (pj *planJobs) facts(j PlannedJob, needed keyResult, asked bool) workflowplan.Facts {
	f := workflowplan.Facts{Failed: needed.failed, Unpassed: needed.unpassed, Open: !needed.over, Cancelled: asked && pj.stop != StopNone}
	for _, key := range j.Needs {
		r := pj.result(key)
		n := workflowplan.Needed{Job: key, Result: r.own.neededResult(), Outputs: r.outputs}
		if !asked && pj.stop != StopNone && r.own == jobCancelled {
			n.Result, n.Outputs = workflowplan.ResultSuccess, nil
		}
		f.Needs = append(f.Needs, n)
	}
	return f
}

// runs says whether a job whose needs are over runs, or why that can't be worked out: "a
// failure or skip applies to all jobs in the dependency chain from the point of failure or
// skip onwards", and failure() is true "if any ancestor job fails" (both documented).
func (pj *planJobs) runs(j PlannedJob, needed keyResult, asked bool) (bool, error) {
	holds, why := j.condition().Holds(pj.facts(j, needed, asked))
	if len(why) > 0 {
		return false, unmodelled("the if of job %q can't be worked out then: %s", j.Name, why[0])
	}
	return holds, nil
}

// born is what a job whose needs are over is made with: "" for queued, or the
// conclusion of one that never runs. In a run asked to stop, one whose if: holds even so is
// queued, unless the stop is forced. Of the others GitHub makes some cancelled and some
// skipped (observed), and no source says which. Here one is skipped if its if: is false
// whatever the stop did, and cancelled if it would have run, or may have (believed; A6,
// docs/actions.md#cancelling).
//
// The error is of an if: that fails, such as fromJSON of an output that isn't JSON. A report
// or a request that would bring it on is refused (checkFollowing). Where nobody is there to
// refuse, as when the clock ended what it reads, the job doesn't run (twin).
func (pj *planJobs) born(j PlannedJob, needed keyResult) (CheckConclusion, error) {
	holds, err := pj.runs(j, needed, true)
	switch {
	case holds && pj.stop != StopForced:
		return "", nil
	case pj.stop == StopNone:
		return ConclusionSkipped, err
	case holds:
		return ConclusionCancelled, nil
	}
	if would, unknown := pj.runs(j, needed, false); would || unknown != nil {
		return ConclusionCancelled, err
	}
	return ConclusionSkipped, err
}

// ends says a stop ends a job that is queued or running: GitHub asks each running job's
// if: again, and "if the condition evaluates to true, the job will not get canceled".
// always() is true then (documented). So is failure(), which "returns true if any
// ancestor job fails": a job of that condition runs only once one has, and nothing
// undoes that. That the page's rule holds for a job that is queued or waiting is believed
// (A6). A forced stop ends every job (documented).
func (pj *planJobs) ends(j PlannedJob) bool {
	if pj.stop != StopAsked {
		return pj.stop == StopForced
	}
	holds, _ := pj.runs(j, pj.needed(j), true)
	return !holds
}

// checkTold refuses a job over whose outputs nobody told, if the if: of a job still to be
// made may read them, now or once the run is asked to stop. It is asked at the report that
// ends the job, as no later one could tell.
func (pj *planJobs) checkTold(j PlannedJob) error {
	if j.If == "" {
		return nil
	}
	if why := j.condition().Untold(pj.facts(j, pj.needed(j), true)); len(why) > 0 {
		return unmodelled("the if of job %q reads what no report said: %s: say its outputs in the report that ends it, {} if it set none", j.Name, why[0].Detail)
	}
	return nil
}

// checkOutputs checks the outputs a report has of a job.
func (p CheckRunUpdated) checkOutputs(cs *checkState, run *checkRun) error {
	if p.Outputs == nil {
		return nil
	}
	switch {
	case p.Conclusion == "":
		return fmt.Errorf("%w: job %d has outputs in a report that doesn't end it: they are worked out at its end", eventlog.ErrInvalid, p.Run)
	case p.unstarted(run):
		return fmt.Errorf("%w: job %d has outputs, and no runner took it", eventlog.ErrInvalid, p.Run)
	}
	size, err := p.checkOutputNames()
	if err != nil {
		return err
	}
	for _, job := range cs.jobs(cs.suite[run.suite]) {
		size += outputsSize(job.Outputs)
	}
	if size > MaxRunOutputs {
		return unmodelled("a workflow run with more than 50 MB of outputs, with those of job %d", p.Run)
	}
	return nil
}

// checkOutputNames checks the outputs by themselves, and gives their size.
func (p CheckRunUpdated) checkOutputNames() (size int, err error) {
	names := map[string]bool{}
	for name := range p.Outputs {
		if name == "" || names[fold(name)] {
			return 0, fmt.Errorf("%w: job %d has an output without a name, or two whose names differ only in their case", eventlog.ErrInvalid, p.Run)
		}
		names[fold(name)] = true
	}
	if size = outputsSize(p.Outputs); size > MaxJobOutputs {
		return 0, unmodelled("job %d with more than 1 MB of outputs", p.Run)
	}
	return size, nil
}

func outputsSize(outputs map[string]string) int {
	size := 0
	for name, value := range outputs {
		for _, text := range []string{name, value} {
			for _, r := range text {
				size += 2 * utf16.RuneLen(r)
			}
		}
	}
	return size
}

// unstarted says the report ends a job that no runner took, which has no outputs.
func (p CheckRunUpdated) unstarted(run *checkRun) bool {
	return (run.status == CheckQueued || run.status == CheckPending || run.status == CheckWaiting) && p.Runner == nil
}

// outputsOf are the outputs a job has once the report ends it, nil if it doesn't say. "If an
// output evaluates to an empty string, the output is not set" (documented).
func (p CheckRunUpdated) outputsOf(run *checkRun) map[string]string {
	if p.unstarted(run) {
		return map[string]string{}
	}
	if p.Outputs == nil {
		return nil
	}
	out := map[string]string{}
	for name, value := range p.Outputs {
		if value != "" {
			out[name] = value
		}
	}
	return out
}

// lastToEnd is later than any event that ended a job.
const lastToEnd = math.MaxInt64
