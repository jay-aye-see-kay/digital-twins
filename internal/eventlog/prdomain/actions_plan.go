package prdomain

import (
	"fmt"
	"maps"
	"regexp"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// What GitHub decides of a workflow run (card 296, docs/actions.md
// "Derived state"), as pure functions of the run's plan and its jobs: which
// job is queued or skipped next (Plan.Next), and the run's and so its check
// suite's status and conclusion (Plan.State). The domain and the projection
// both ask them, so each rule exists once. How sure each is stands in the
// design doc; to correct one, change it here:
//
//   - what a job's conclusion counts as: Plan.resultOf
//   - when a job runs once its needs are over: runs
//   - a run's status before it is over: Plan.State
//   - its conclusion: runConclusions

// JobWhen is when a job runs, once the jobs it needs are over, after the
// status functions its if: may call. "" is WhenSuccess.
type JobWhen string

// The conditions a planned job may have. WhenNever is the twin's word for an
// if: that is false whatever the needs did (a deploy job on a pull request).
const (
	WhenSuccess      JobWhen = "success"       // success(), what GitHub applies when none is called
	WhenAlways       JobWhen = "always"        // always()
	WhenFailure      JobWhen = "failure"       // failure()
	WhenNotCancelled JobWhen = "not_cancelled" // !cancelled()
	WhenNever        JobWhen = "never"
)

// PlannedJob is a job of a workflow run, as the run's request plans it.
type PlannedJob struct {
	// Key is the job's name in the file (jobs.<job_id>), which Needs of
	// others name. The jobs of a matrix share one.
	Key string `json:"key"`
	// Name is what GitHub shows, and the job's check run's name.
	Name string `json:"name"`
	// MatrixName is the name of a matrix's jobs before the matrix is expanded,
	// with its ${{ matrix.x }} as the file has it: the same for each job of the
	// key. A matrix GitHub skips is never expanded, and is one job of this name.
	// Left out for a job of no matrix; a matrix that has to be skipped and lacks
	// it is refused then (checkSkips).
	MatrixName string `json:"matrix_name,omitempty"`
	// Labels are its runs-on.
	Labels []string `json:"labels"`
	// Needs are the keys of the jobs that have to be over first.
	Needs []string `json:"needs,omitempty"`
	When  JobWhen  `json:"when,omitempty"`
	// ContinueOnError keeps the job's failure from failing the run.
	ContinueOnError bool `json:"continue_on_error,omitempty"`
}

// Plan is a workflow run's jobs, in the file's order.
type Plan []PlannedJob

// RunJobs are the jobs of a run that exist, as read at some moment, by their
// place in the plan, from 1: two jobs of a run can have one name (A10).
type RunJobs map[int]SuiteRun

// jobResult is what a job counts as, for the jobs that need it and for its run.
type jobResult int

const (
	jobUnfinished jobResult = iota
	jobPassed
	jobFailed
	jobCancelled
	jobSkipped
	jobStale
)

// resultOf is what the plan's i'th job, from 0, counts as. A failure under
// continue_on_error counts as a success, for its run (documented) and for the
// jobs that need it (believed). A job that timed out failed (believed, A2). A
// matrix that ended before it was expanded, skipped or cancelled, is one job, at the
// place of its first, and the places of the others count as it does: an expanded
// one's jobs are all made before any can end.
func (p Plan) resultOf(i int, made RunJobs) jobResult {
	run, ok := made[i+1]
	if !ok {
		run = made[p.first(p[i].Key)+1]
	}
	if run.Status != CheckCompleted {
		return jobUnfinished
	}
	switch run.Conclusion { //nolint:exhaustive // a job can have no other (jobConclusionGiven)
	case ConclusionFailure, ConclusionTimedOut:
		if p[i].ContinueOnError {
			return jobPassed
		}
		return jobFailed
	case ConclusionCancelled:
		return jobCancelled
	case ConclusionSkipped:
		return jobSkipped
	case ConclusionStale:
		return jobStale
	}
	return jobPassed
}

// runConclusion is a run's conclusion when any of its jobs has a result.
type runConclusion struct {
	any        jobResult
	conclusion CheckConclusion
}

// runConclusions are a completed run's conclusions, the first that holds
// winning (A2): a failure beside cancelled jobs, a failure alone, only skipped
// jobs, and a success beside skipped ones were observed on public repositories. A
// run none holds for is skipped if every job was, else a success. A run asked to
// stop comes before them all, once cancelling is modelled.
func runConclusions() []runConclusion {
	return []runConclusion{
		{jobFailed, ConclusionFailure},
		{jobCancelled, ConclusionCancelled}, // believed: not observed without a request to stop
		{jobStale, ConclusionStale},         // (twin), A14
	}
}

// runs says whether a job whose needs are over runs, from what the jobs it
// needs, and those they need in turn, came to: "a failure or skip applies to all
// jobs in the dependency chain from the point of failure or skip onwards", and
// failure() is true "if any ancestor job fails" (both documented).
func runs(when JobWhen, ancestors []jobResult) bool {
	switch when {
	case WhenAlways, WhenNotCancelled: // a run can't be cancelled yet
		return true
	case WhenFailure:
		return slices.Contains(ancestors, jobFailed)
	case WhenNever:
		return false
	case WhenSuccess:
	}
	return !slices.ContainsFunc(ancestors, func(r jobResult) bool { return r != jobPassed })
}

// Next is the place of the job GitHub makes next, the plan's first whose needs are
// all over, and whether it is skipped rather than queued; ok is false while there
// is none. A job exists only from then on (A6).
func (p Plan) Next(made RunJobs) (place int, skipped, ok bool) {
	for i, j := range p {
		if _, exists := made[i+1]; exists || p.resultOf(i, made) != jobUnfinished || !p.over(j.Needs, made) {
			continue
		}
		return i + 1, !runs(j.When, p.ancestors(j, made)), true
	}
	return 0, false, false
}

// first is where the first job of a key is, from 0.
func (p Plan) first(key string) int {
	return slices.IndexFunc(p, func(j PlannedJob) bool { return j.Key == key })
}

// planned says GitHub has made every job of the plan that it will.
func (p Plan) planned(made RunJobs) bool {
	for i := range p {
		if _, ok := made[i+1]; !ok && p.resultOf(i, made) == jobUnfinished {
			return false
		}
	}
	return true
}

// skippedName is the name of the job at a place, from 1, when it is skipped: a
// matrix's before it is expanded. It is "" for a matrix of several jobs that
// doesn't say.
func (p Plan) skippedName(place int) string {
	job := p[place-1]
	several := slices.ContainsFunc(p[place:], func(j PlannedJob) bool { return j.Key == job.Key })
	if job.MatrixName != "" || several {
		return job.MatrixName
	}
	return job.Name
}

// checkSkips refuses by name what would have GitHub skip a matrix whose name isn't
// told, given the jobs as they would then be. It makes what follows from them as
// the twin will: only a skip can bring on another skip with no new report, so
// nothing is left to go wrong once the event is recorded.
func (p Plan) checkSkips(made RunJobs) error {
	made = maps.Clone(made)
	for {
		place, skipped, ok := p.Next(made)
		switch {
		case !ok:
			return nil
		case !skipped:
			made[place] = SuiteRun{Status: CheckQueued}
		case p.skippedName(place) == "":
			return unmodelled("skipping the matrix %q, which GitHub makes one job, without its matrix_name", p[place-1].Key)
		default:
			made[place] = SuiteRun{Status: CheckCompleted, Conclusion: ConclusionSkipped}
		}
	}
}

// over says every job of the keys has completed.
func (p Plan) over(keys []string, made RunJobs) bool {
	for i, j := range p {
		if slices.Contains(keys, j.Key) && p.resultOf(i, made) == jobUnfinished {
			return false
		}
	}
	return true
}

// ancestors are the results of every job the job needs, directly or not.
func (p Plan) ancestors(job PlannedJob, made RunJobs) []jobResult {
	keys := slices.Clone(job.Needs)
	var out []jobResult
	for i := 0; i < len(keys); i++ {
		for at, j := range p {
			if j.Key != keys[i] {
				continue
			}
			out = append(out, p.resultOf(at, made))
			for _, need := range j.Needs {
				if !slices.Contains(keys, need) {
					keys = append(keys, need)
				}
			}
		}
	}
	return out
}

// State is the run's status and conclusion, and its check suite's. It is completed
// once each job of the plan is over, and so never between two jobs. Until then it is
// in progress while a job is, else queued while one is queued, else in progress if
// any job has ended, and queued if none has.
//
// Only that a run which has started can read queued was observed (on a public
// repository, card 299); this order is believed, and what a run reads with one job
// in progress beside a queued one isn't known (A22).
func (p Plan) State(made RunJobs) (CheckStatus, CheckConclusion) {
	var running, queued, ended bool
	over := true
	results := make([]jobResult, len(p))
	for i := range p {
		results[i] = p.resultOf(i, made)
		over = over && results[i] != jobUnfinished
		switch run, ok := made[i+1]; {
		case !ok:
		case run.Status == CheckQueued:
			queued = true
		case results[i] == jobUnfinished:
			running = true
		case results[i] != jobSkipped:
			ended = true
		}
	}
	switch {
	case over:
	case running, ended && !queued:
		return CheckInProgress, ""
	default:
		return CheckQueued, ""
	}
	for _, c := range runConclusions() {
		if slices.Contains(results, c.any) {
			return CheckCompleted, c.conclusion
		}
	}
	if !slices.ContainsFunc(results, func(r jobResult) bool { return r != jobSkipped }) {
		return CheckCompleted, ConclusionSkipped
	}
	return CheckCompleted, ConclusionSuccess
}

// jobKey is the shape of a job's key ("must start with a letter or _ and contain
// only alphanumeric characters, -, or _").
var jobKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)

// check refuses a plan GitHub couldn't have made, and by name one whose jobs it
// isn't known to treat as the twin would.
func (p Plan) check() error {
	if len(p) == 0 {
		return unmodelled("a workflow run without a job")
	}
	first, names, matrices := map[string]PlannedJob{}, map[string]bool{}, map[string]string{}
	for _, j := range p {
		switch {
		case !jobKey.MatchString(j.Key):
			return fmt.Errorf("%w: a job's key %q", eventlog.ErrInvalid, j.Key)
		case j.Name == "":
			return fmt.Errorf("%w: job %q needs a name", eventlog.ErrInvalid, j.Key)
		case names[j.Name]:
			// Both are listed, but what the rollup and a required check make of
			// them isn't known.
			return unmodelled("two jobs named %q in one workflow run (A10)", j.Name)
		case len(j.Labels) == 0 || slices.Contains(j.Labels, ""):
			return fmt.Errorf("%w: job %q needs the labels it runs on", eventlog.ErrInvalid, j.Name)
		}
		switch j.When {
		case "", WhenSuccess, WhenAlways, WhenFailure, WhenNotCancelled, WhenNever:
		default:
			return fmt.Errorf("%w: job %q runs when %q", eventlog.ErrInvalid, j.Name, j.When)
		}
		if f, matrix := first[j.Key]; matrix && (f.When != j.When || f.MatrixName != j.MatrixName || !slices.Equal(f.Needs, j.Needs)) {
			return fmt.Errorf("%w: the jobs of %q differ in needs, when or matrix_name: they are one matrix", eventlog.ErrInvalid, j.Key)
		} else if !matrix {
			first[j.Key] = j
		}
		names[j.Name] = true
		if j.MatrixName != "" {
			matrices[j.MatrixName] = j.Key
		}
	}
	for _, j := range p {
		if key, ok := matrices[j.Name]; ok && key != j.Key {
			return unmodelled("two jobs named %q in one workflow run (A10)", j.Name)
		}
		if key, ok := matrices[j.MatrixName]; ok && key != j.Key {
			return unmodelled("two jobs named %q in one workflow run (A10)", j.MatrixName)
		}
	}
	if err := p.checkNeeds(first); err != nil {
		return err
	}
	return p.checkSkips(RunJobs{})
}

// checkNeeds refuses a need of a job that isn't there, and jobs that need each
// other. first is a job of each key.
func (p Plan) checkNeeds(first map[string]PlannedJob) error {
	done := map[string]bool{}
	for _, j := range p {
		for _, need := range j.Needs {
			if _, ok := first[need]; !ok {
				return fmt.Errorf("%w: job %q needs %q, which isn't in the plan", eventlog.ErrInvalid, j.Name, need)
			}
		}
	}
	for range first { // each round settles a key, unless what is left is a cycle
		for key, j := range first {
			if !slices.ContainsFunc(j.Needs, func(need string) bool { return !done[need] }) {
				done[key] = true
			}
		}
	}
	for _, j := range p {
		if !done[j.Key] {
			return fmt.Errorf("%w: job %q needs itself, through the jobs it needs", eventlog.ErrInvalid, j.Name)
		}
	}
	return nil
}
