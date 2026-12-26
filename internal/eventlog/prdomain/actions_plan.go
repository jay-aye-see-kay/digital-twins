package prdomain

import (
	"fmt"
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
//   - what a job's conclusion counts as: planJobs.resultOf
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
	// it is refused then (checkFollowing).
	MatrixName string `json:"matrix_name,omitempty"`
	// Labels are its runs-on. Only a job GitHub skips may have none (observed); an
	// event that would queue one without is refused (checkFollowing).
	Labels []string `json:"labels,omitempty"`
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

// planJobs is a plan beside its jobs as they are at some moment, with the places
// of each key's, so that a question about them takes one pass over the plan.
type planJobs struct {
	Plan
	made RunJobs
	// places are where the jobs of each key are, from 0, in the plan's order.
	places map[string][]int
	keys   map[string]*keyResult // as each was asked for (result)
	// ahead says to take what would follow by itself as done: a key whose needs are
	// over and that would be skipped is, and doubt is the first thing in it that
	// the twin couldn't make.
	ahead bool
	doubt error
}

func (p Plan) with(made RunJobs) *planJobs {
	pj := &planJobs{Plan: p, made: made, places: map[string][]int{}, keys: map[string]*keyResult{}}
	for i, j := range p {
		pj.places[j.Key] = append(pj.places[j.Key], i)
	}
	return pj
}

// resultOf is what the plan's i'th job, from 0, counts as. A failure under
// continue_on_error counts as a success, for its run (documented) and for the
// jobs that need it (believed). A job that timed out failed (believed, A2). A
// matrix that ended before it was expanded, skipped or cancelled, is one job, at the
// place of its first, and the places of the others count as it does: an expanded
// one's jobs are all made before any can end.
func (pj *planJobs) resultOf(i int) jobResult {
	run, ok := pj.made[i+1]
	if !ok {
		run = pj.made[pj.places[pj.Plan[i].Key][0]+1]
	}
	if run.Status != CheckCompleted {
		return jobUnfinished
	}
	switch run.Conclusion { //nolint:exhaustive // a job can have no other (jobConclusionGiven)
	case ConclusionFailure, ConclusionTimedOut:
		if pj.Plan[i].ContinueOnError {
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

// keyResult is what the jobs of a key came to: whether all are over, and of them
// and every job they need, directly or not, whether one failed and one didn't pass.
type keyResult struct{ over, failed, unpassed bool }

func (r *keyResult) add(o keyResult) {
	r.over, r.failed, r.unpassed = r.over && o.over, r.failed || o.failed, r.unpassed || o.unpassed
}

// needed is what all the jobs a job needs came to.
func (pj *planJobs) needed(j PlannedJob) keyResult {
	out := keyResult{over: true}
	for _, need := range j.Needs {
		out.add(pj.result(need))
	}
	return out
}

// result is what a key's jobs came to, worked out once. Needs have no cycle
// (checkNeeds).
func (pj *planJobs) result(key string) keyResult {
	if r := pj.keys[key]; r != nil {
		return *r
	}
	first := pj.places[key][0]
	needed := pj.needed(pj.Plan[first])
	own := keyResult{over: true}
	if _, made := pj.made[first+1]; pj.ahead && !made && needed.over {
		own = pj.follow(first, needed)
	} else {
		for _, i := range pj.places[key] {
			r := pj.resultOf(i)
			own.add(keyResult{over: r != jobUnfinished, failed: r == jobFailed, unpassed: r != jobPassed})
		}
	}
	out := keyResult{own.over, own.failed || needed.failed, own.unpassed || needed.unpassed}
	pj.keys[key] = &out
	return out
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
func runs(when JobWhen, needed keyResult) bool {
	switch when {
	case WhenAlways, WhenNotCancelled: // a run can't be cancelled yet
		return true
	case WhenFailure:
		return needed.failed
	case WhenNever:
		return false
	case WhenSuccess:
	}
	return !needed.unpassed
}

// Next is the place of the job GitHub makes next, the plan's first whose needs are
// all over, and whether it is skipped rather than queued; ok is false while there
// is none. A job exists only from then on (A6).
func (p Plan) Next(made RunJobs) (place int, skipped, ok bool) {
	pj := p.with(made)
	for i, j := range p {
		if _, exists := made[i+1]; exists || pj.resultOf(i) != jobUnfinished {
			continue
		}
		if needed := pj.needed(j); needed.over {
			return i + 1, !runs(j.When, needed), true
		}
	}
	return 0, false, false
}

// planned says GitHub has made every job of the plan that it will.
func (p Plan) planned(made RunJobs) bool {
	pj := p.with(made)
	for i := range p {
		if _, ok := made[i+1]; !ok && pj.resultOf(i) == jobUnfinished {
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

// LabelsOf are the labels the job at a place, from 1, is listed with. A matrix that
// was skipped is one job, and ok is false when its jobs run on different labels: they
// name the matrix, and what GitHub shows of them before it is expanded isn't known
// (A21). The labels all have in common it keeps (observed).
func (p Plan) LabelsOf(place int, skipped bool) (labels []string, ok bool) {
	job := p[place-1]
	differ := slices.ContainsFunc(p, func(j PlannedJob) bool { return j.Key == job.Key && !slices.Equal(j.Labels, job.Labels) })
	return job.Labels, !skipped || !differ
}

// checkFollowing refuses what would have GitHub make a job the plan doesn't say
// enough of, given the jobs as they would then be: skip a matrix whose name isn't
// told, or queue a job without labels. Only a skip can bring on more with no new
// report, so nothing is left to go wrong once the event is recorded.
func (p Plan) checkFollowing(made RunJobs) error {
	pj := p.with(made)
	pj.ahead = true
	for _, j := range p {
		pj.result(j.Key)
	}
	return pj.doubt
}

// follow is what comes of a key whose needs are over and whose jobs aren't made.
func (pj *planJobs) follow(first int, needed keyResult) keyResult {
	key := pj.Plan[first].Key
	if !runs(pj.Plan[first].When, needed) {
		if pj.doubt == nil && pj.Plan[first].MatrixName == "" && len(pj.places[key]) > 1 {
			pj.doubt = unmodelled("skipping the matrix %q, which GitHub makes one job, without its matrix_name", key)
		}
		return keyResult{over: true, unpassed: true}
	}
	for _, i := range pj.places[key] {
		if j := pj.Plan[i]; pj.doubt == nil && len(j.Labels) == 0 {
			pj.doubt = fmt.Errorf("%w: job %q needs the labels it runs on, as it isn't skipped", eventlog.ErrInvalid, j.Name)
		}
	}
	return keyResult{unpassed: true}
}

// State is the run's status and conclusion, and its check suite's. It is completed
// once each job of the plan is over, and so never between two jobs. Until then it is
// queued while a job is, else in progress if a job is or has ended, and queued if
// none has.
//
// That a queued job counts before a running one is believed, inferred from one run
// on a public repository: in progress with 26 jobs running and none queued, it read
// queued 66 seconds later, too soon for those 26 to have ended (A22).
func (p Plan) State(made RunJobs) (CheckStatus, CheckConclusion) {
	var queued, started bool
	over := true
	pj := p.with(made)
	results := make([]jobResult, len(p))
	for i := range p {
		results[i] = pj.resultOf(i)
		over = over && results[i] != jobUnfinished
		if run, ok := made[i+1]; ok {
			queued = queued || run.Status == CheckQueued
			started = started || run.Status != CheckQueued && results[i] != jobSkipped
		}
	}
	switch {
	case over:
	case started && !queued:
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
		case slices.Contains(j.Labels, ""):
			return fmt.Errorf("%w: job %q runs on an empty label", eventlog.ErrInvalid, j.Name)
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
	return p.checkFollowing(RunJobs{})
}

// checkNeeds refuses a need of a job that isn't there, and jobs that need each
// other. first is a job of each key.
func (p Plan) checkNeeds(first map[string]PlannedJob) error {
	const visiting, done = 1, 2
	state := map[string]int{}
	var visit func(key string) error
	visit = func(key string) error {
		state[key] = visiting
		for _, need := range first[key].Needs {
			if _, ok := first[need]; !ok {
				return fmt.Errorf("%w: job %q needs %q, which isn't in the plan", eventlog.ErrInvalid, key, need)
			}
			switch state[need] {
			case visiting:
				return fmt.Errorf("%w: job %q needs itself, through the jobs it needs", eventlog.ErrInvalid, need)
			case done:
				continue
			}
			if err := visit(need); err != nil {
				return err
			}
		}
		state[key] = done
		return nil
	}
	for _, j := range p {
		if state[j.Key] == done {
			continue
		}
		if err := visit(j.Key); err != nil {
			return err
		}
	}
	return nil
}
