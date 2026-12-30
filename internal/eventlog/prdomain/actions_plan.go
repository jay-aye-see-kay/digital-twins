package prdomain

import (
	"fmt"
	"maps"
	"regexp"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// What GitHub decides of a workflow run's attempt (cards 296, 308, 313 and 320, docs/actions.md
// "Derived state", "Cancelling" and "Re-running"), as pure functions of the run's plan, the
// attempt's jobs and whether it was asked to stop: which job is queued, skipped or cancelled
// next (Plan.Next), which are to stop (Plan.Stops), which a re-run runs again (Plan.Rerun),
// and the run's and so its check suite's status and conclusion (Plan.State). The domain and the projection
// both ask them, so each rule exists once. How sure each is stands in the
// design doc; to correct one, change it here:
//
//   - what a job's conclusion counts as: planJobs.resultOf
//   - what the result and the outputs of a job, or of a matrix, are for those that need it:
//     planJobs.ownResult and planJobs.outputs (actions_condition.go)
//   - when a job runs once its needs are over: planJobs.runs, and in a run asked to stop:
//     planJobs.born (there too)
//   - which jobs a stop or a failure in their matrix ends: planJobs.ends and Plan.Stops
//   - a run's status before it is over: Plan.State
//   - its conclusion: Plan.State and runConclusions
//   - which jobs a new attempt runs again: Plan.reruns and Plan.failed
//
// What time does to a run is beside them (actions_limits.go), and so is what other runs and
// jobs of its concurrency groups do (actions_concurrency.go).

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
	// MatrixLabels are, beside it, the labels before the matrix is expanded, where they
	// name it: ${{ matrix.os }}. The same for each job of the key.
	MatrixLabels []string `json:"matrix_labels,omitempty"`
	// Matrix has the values of its matrix that are the job's, by their names (os, os.name).
	// Only a runner rule asks for them.
	Matrix map[string]string `json:"matrix,omitempty"`
	// Labels are its runs-on. Only a job GitHub skips may have none (observed); an
	// event that would queue one without is refused (checkFollowing).
	Labels []string `json:"labels,omitempty"`
	// Needs are the keys of the jobs that have to be over first.
	Needs []string `json:"needs,omitempty"`
	When  JobWhen  `json:"when,omitempty"`
	// If is when it runs, where no word of When says it: an expression in GitHub's
	// language, of the status functions and of what the jobs it needs came to,
	// needs.<job_id>.result and needs.<job_id>.outputs. As in a file, one without a status
	// function is asked only if success() holds too.
	If string `json:"if,omitempty"`
	// ContinueOnError keeps the job's failure from failing the run.
	ContinueOnError bool `json:"continue_on_error,omitempty"`
	// FailFast is whether a matrix's other jobs are cancelled once this one fails, the
	// same for each job of the key. Left out it is true, GitHub's default.
	FailFast *bool `json:"fail_fast,omitempty"`
	// TimeoutMinutes is how long the job may run: 0 is GitHub's default
	// (DefaultJobTimeout).
	TimeoutMinutes int `json:"timeout_minutes,omitempty"`
	// MaxParallel is how many jobs of its matrix are let at once, the same for each job of
	// the key, 0 for all (`max-parallel`).
	MaxParallel int `json:"max_parallel,omitempty"`
	// Concurrency is the group it waits for its turn in, nil for none.
	Concurrency *Concurrency `json:"concurrency,omitempty"`
	// Permissions are what its token may do (`permissions:` of the job, else of the
	// workflow), by the App permissions' names, pull_requests, each at read or write. One
	// that isn't there is none, so {} is a token that may do nothing, and left out they are
	// the repository's defaults (orgdomain.JobPermissions).
	Permissions map[string]string `json:"permissions,omitzero"`
	// Environment is what the job deploys to, nil for none (actions_environment.go).
	Environment *JobEnvironment `json:"environment,omitempty"`
}

func (j PlannedJob) failsFast() bool { return j.FailFast == nil || *j.FailFast }

// MatrixLimit is how many jobs a matrix can have ("a maximum of 256 jobs per workflow
// run").
const MatrixLimit = 256

// Plan is a workflow run's jobs, in the file's order.
type Plan []PlannedJob

// RunJobs are the jobs of an attempt of a run that exist, as read at some moment, by
// their place in the plan, from 1: two jobs of a run can have one name (A10). One that a
// re-run left as it was is among them (SuiteRun.Copied).
type RunJobs map[int]SuiteRun

// Stop is whether a workflow run was asked to stop, and how.
type Stop string

// The ways a run stops.
const (
	StopNone   Stop = ""
	StopAsked  Stop = "cancel" // cancelled: a job that runs always() goes on
	StopForced Stop = "force"  // force-cancelled, or out of time: nothing does
)

// jobResult is what a job counts as, for the jobs that need it and for its run.
type jobResult int

const (
	jobUnfinished jobResult = iota
	jobPassed
	jobFailed
	jobCancelled
	jobSkipped
)

// planJobs is a plan beside its jobs as they are at some moment, with the places
// of each key's, so that a question about them takes one pass over the plan.
type planJobs struct {
	Plan
	made RunJobs
	stop Stop
	// places are where the jobs of each key are, from 0, in the plan's order.
	places map[string][]int
	keys   map[string]*keyResult // as each was asked for (result)
	// ahead says to take what would follow by itself as done: a key whose needs are
	// over and that would be skipped is (follow, which writes in made), and doubt is the
	// first thing in it that the twin couldn't make.
	ahead bool
	doubt error
}

func (p Plan) with(made RunJobs, stop Stop) *planJobs {
	pj := &planJobs{Plan: p, made: made, stop: stop, places: map[string][]int{}, keys: map[string]*keyResult{}}
	for i, j := range p {
		pj.places[j.Key] = append(pj.places[j.Key], i)
	}
	return pj
}

// resultOf is what the plan's i'th job, from 0, counts as. A failure under
// continue_on_error counts as a success, for its run (documented) and for the
// jobs that need it (believed). A job that timed out failed (believed, A2). A
// matrix that ended before it was expanded, skipped or cancelled, is one job, at the
// place of its first, and the places of the others count as it does.
func (pj *planJobs) resultOf(i int) jobResult {
	run, ok := pj.made[i+1]
	if !ok {
		if first := pj.made[pj.places[pj.Plan[i].Key][0]+1]; first.Unexpanded {
			run = first
		}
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
	}
	return jobPassed
}

// keyResult is what the jobs of a key came to: whether all are over, and of them
// and every job they need, directly or not, whether one failed and one didn't pass. In
// a run asked to stop, one that was cancelled counts as passed: what would have become
// of the jobs that need it, had nobody asked, is what born wants to know. own and outputs are
// of the key's jobs alone (ownResult, outputs).
type keyResult struct {
	over, failed, unpassed bool

	own     jobResult
	outputs map[string]string
}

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
	needed := pj.needed(pj.Plan[pj.places[key][0]])
	if pj.ahead && needed.over {
		pj.follow(key, needed)
	}
	out := keyResult{over: true}
	for _, i := range pj.places[key] {
		r := pj.resultOf(i)
		passed := r == jobPassed || r == jobCancelled && pj.stop != StopNone
		out.add(keyResult{over: r != jobUnfinished, failed: r == jobFailed, unpassed: r != jobUnfinished && !passed})
	}
	out.own, out.outputs = pj.ownResult(key), pj.outputs(key)
	out.failed, out.unpassed = out.failed || needed.failed, out.unpassed || needed.unpassed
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
// run none holds for is skipped if every job was, else a success. One asked to stop
// before it was over is cancelled whatever its jobs did (Plan.State).
func runConclusions() []runConclusion {
	return []runConclusion{
		{jobFailed, ConclusionFailure},
		{jobCancelled, ConclusionCancelled}, // believed: not observed without a request to stop
	}
}

// Next is the place of the job GitHub makes next, the plan's first whose needs are
// all over, and what it is made with: queued, or pending, with no conclusion, else skipped or
// cancelled. ok is false while there is none. A job exists only from then on (A6). Of a run
// that waits for its concurrency group nothing is over before its turn, so what is skipped is
// left until then (twin).
func (p Plan) Next(made RunJobs, stop Stop, waits bool) (place int, conclusion CheckConclusion, ok bool) {
	pj := p.with(made, stop)
	for i, j := range p {
		if _, exists := made[i+1]; exists || pj.resultOf(i) != jobUnfinished {
			continue
		}
		if needed := pj.needed(j); needed.over {
			conclusion, _ := pj.born(j, needed)
			if conclusion != "" && waits && stop == StopNone {
				continue
			}
			return i + 1, conclusion, true
		}
	}
	return 0, "", false
}

// Stops are the places, in order, of the jobs that are queued or running and have to
// stop: in a run asked to, those the stop ends (planJobs.ends); and the jobs of a matrix that
// fails fast, once one of them failed, in progress, queued or pending (documented; that it is so
// whatever the matrix's if: says is believed), in this attempt: a job that is run again
// alone runs beside the failures of the last. A queued one ends at once, a running one when
// its runner says so, or CancelTimeout later.
func (p Plan) Stops(made RunJobs, stop Stop) []int {
	pj := p.with(made, stop)
	failed := map[string]bool{}
	for i, j := range p {
		if j.failsFast() && !made[i+1].Copied && pj.resultOf(i) == jobFailed {
			failed[j.Key] = true
		}
	}
	var out []int
	for i, j := range p {
		run, ok := made[i+1]
		if ok && run.Status != CheckCompleted && (failed[j.Key] || pj.ends(j)) {
			out = append(out, i+1)
		}
	}
	return out
}

// unexpandedName is the name of the job at a place, from 1, when it is over as it is
// made: a matrix's before it is expanded. A matrix of several jobs that doesn't say is
// named by its key (twin): a report that would skip one is refused (checkFollowing), but
// nobody is there to refuse when it is a stop or the clock that ends it.
func (p Plan) unexpandedName(place int) string {
	job := p[place-1]
	several := slices.ContainsFunc(p[place:], func(j PlannedJob) bool { return j.Key == job.Key })
	switch {
	case job.MatrixName != "":
		return job.MatrixName
	case several:
		return job.Key
	}
	return job.Name
}

// HasJob says that the plan has a job of the name at a place, from 1: its own, or its matrix's.
func (p Plan) HasJob(place int, name string) bool {
	return place >= 1 && place <= len(p) && (name == p[place-1].Name || name == p.unexpandedName(place))
}

// LabelsOf are the labels the job at a place, from 1, is listed with. A matrix that ended
// before it was expanded, skipped or cancelled, is one job, known by its name. Where its
// labels name the matrix they are as the file has them, like its name (believed, A21), and
// for a plan that doesn't say how, those that all its jobs have in common (twin).
func (p Plan) LabelsOf(place int, name string) []string {
	job := p[place-1]
	if name == job.Name {
		return job.Labels
	}
	if len(job.MatrixLabels) > 0 {
		return job.MatrixLabels
	}
	common := slices.Clone(job.Labels)
	for _, j := range p {
		if j.Key == job.Key {
			common = slices.DeleteFunc(common, func(label string) bool { return !slices.Contains(j.Labels, label) })
		}
	}
	return common
}

// checkFollowing refuses what would have GitHub make a job the plan doesn't say
// enough of, given the jobs as they would then be: skip a matrix whose name isn't
// told, queue a job without labels, or ask an if: that fails. Only a skip can bring on more
// with no new report, so nothing is left to go wrong once the event is recorded.
//
// A stop or the clock can end a job with nobody there to refuse, so what those could
// queue is refused before: a job that runs always() or !cancelled(), or has an if:, has its
// labels from the request (check), and one that runs on failure() by the report of the first
// failure it is to run on, whatever else it waits for. A job on success() is queued by a report
// alone. So is an if: that may read outputs nobody told (checkTold). Past that, who reports on
// a run asked to stop didn't bring on what follows, but for an if: that fails.
func (p Plan) checkFollowing(made RunJobs, stop Stop) error {
	now := p.with(made, stop)
	for i, j := range p {
		if _, exists := made[i+1]; exists || now.resultOf(i) != jobUnfinished {
			continue
		}
		if j.When == WhenFailure && len(j.Labels) == 0 && now.needed(j).failed {
			return j.needsLabels()
		}
		if err := now.checkTold(j); err != nil {
			return err
		}
	}
	pj := p.with(maps.Clone(made), stop)
	pj.ahead = true
	for _, j := range p {
		pj.result(j.Key)
	}
	return pj.doubt
}

func (j PlannedJob) needsLabels() error {
	return fmt.Errorf("%w: job %q needs the labels it runs on, as it isn't skipped", eventlog.ErrInvalid, j.Name)
}

// follow makes what comes by itself of a key whose needs are over, but for a job that is
// queued: that ends by a report.
func (pj *planJobs) follow(key string, needed keyResult) {
	for _, i := range pj.places[key] {
		if pj.made[i+1].Status != "" || pj.resultOf(i) != jobUnfinished {
			continue
		}
		j, whole := pj.Plan[i], pj.unexpanded(i+1)
		conclusion, doubt := pj.born(j, needed)
		switch {
		case doubt != nil:
		case conclusion == "" && len(j.Labels) == 0:
			doubt = j.needsLabels()
		case conclusion == ConclusionSkipped && pj.stop == StopNone && whole && j.MatrixName == "" && len(pj.places[key]) > 1:
			doubt = Unmodelled("skipping the matrix %q, which GitHub makes one job, without its matrix_name", key)
		}
		if pj.doubt == nil {
			pj.doubt = doubt
		}
		if conclusion != "" {
			pj.made[i+1] = SuiteRun{Status: CheckCompleted, Conclusion: conclusion, Unexpanded: whole, Outputs: map[string]string{}}
		}
	}
}

// unexpanded says that the job at a place, from 1, stands for its whole matrix if it is over as
// it is made: none of the others is there. One can be, as a re-run may run a job of a matrix
// again and copy the rest.
func (pj *planJobs) unexpanded(place int) bool {
	return !slices.ContainsFunc(pj.places[pj.Plan[place-1].Key], func(i int) bool { return i+1 != place && pj.made[i+1].Status != "" })
}

// Unexpanded is that of the jobs as they are when the one at the place is made.
func (p Plan) Unexpanded(made RunJobs, place int) bool {
	return p.with(made, StopNone).unexpanded(place)
}

// State is the run's status and conclusion, and its check suite's. It is completed
// once each job of the plan is over, and so never between two jobs. Until then it is
// queued while a job is, else in progress if a job of this attempt is, else pending if one
// is or if the run waits for its concurrency group (believed, A61), else in progress if one
// has ended, and queued if none has. One asked to stop before it was over is cancelled, though a job that ran
// always() failed after that (observed).
//
// That a queued job counts before a running one is believed, inferred from one run
// on a public repository: in progress with 26 jobs running and none queued, it read
// queued 66 seconds later, too soon for those 26 to have ended (A22).
func (p Plan) State(made RunJobs, stop Stop, waits bool) (CheckStatus, CheckConclusion) {
	var queued, running, ended, waiting bool
	pending := waits
	over := true
	pj := p.with(made, stop)
	results := make([]jobResult, len(p))
	for i := range p {
		results[i] = pj.resultOf(i)
		over = over && results[i] != jobUnfinished
		if run, ok := made[i+1]; ok {
			queued = queued || run.Status == CheckQueued
			pending = pending || run.Status == CheckPending
			waiting = waiting || run.Status == CheckWaiting
			running = running || run.Status == CheckInProgress
			ended = ended || !run.Copied && run.Status == CheckCompleted && results[i] != jobSkipped
		}
	}
	switch {
	case over && stop != StopNone:
		return CheckCompleted, ConclusionCancelled
	case over:
	case queued:
		return CheckQueued, ""
	case running:
		return CheckInProgress, ""
	case waiting: // believed: the description has the status, and not its place among the others
		return CheckWaiting, ""
	case pending:
		return CheckPending, ""
	case ended:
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

// reruns are the places, in order, of the jobs that a new attempt of a run that is over
// runs again: those asked for, and all that need one of them, directly or not (documented:
// "GitHub also re-runs the jobs that depend on them"). Of a matrix, the job asked for alone;
// one that ended before it was expanded is at the place of its first, and without that it
// can be expanded. The rest are copied.
func (p Plan) reruns(asked []int) []int {
	again, keys := make([]bool, len(p)), map[string]bool{}
	for _, place := range asked {
		again[place-1], keys[p[place-1].Key] = true, true
	}
	for more := true; more; {
		more = false
		for i, j := range p {
			if !again[i] && slices.ContainsFunc(j.Needs, func(need string) bool { return keys[need] }) {
				again[i], keys[j.Key], more = true, true, true
			}
		}
	}
	var out []int
	for i, runs := range again {
		if runs {
			out = append(out, i+1)
		}
	}
	return out
}

// failed are the places of the jobs that re-running a run's failed jobs asks for: those
// that failed, though the run may have passed without them (continue_on_error), or timed
// out, and those that were cancelled (believed: a matrix that failed fast could never pass
// without them).
func (p Plan) failed(made RunJobs) []int {
	var out []int
	for i := range p {
		switch made[i+1].Conclusion { //nolint:exhaustive // the rest didn't fail
		case ConclusionFailure, ConclusionTimedOut, ConclusionCancelled:
			out = append(out, i+1)
		}
	}
	return out
}

// without are the jobs a new attempt starts with: those that aren't run again.
func (made RunJobs) without(again []int) RunJobs {
	out := RunJobs{}
	for place, run := range made {
		if !slices.Contains(again, place) {
			run.Copied = true
			out[place] = run
		}
	}
	return out
}

// jobKey is the shape of a job's key ("must start with a letter or _ and contain
// only alphanumeric characters, -, or _").
var jobKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)

// check refuses a plan GitHub couldn't have made, and by name one whose jobs it
// isn't known to treat as the twin would.
func (p Plan) check() error {
	if len(p) == 0 {
		return Unmodelled("a workflow run without a job")
	}
	first, names, unexpanded, sizes := map[string]PlannedJob{}, map[string]bool{}, map[string]string{}, map[string]int{}
	for _, j := range p {
		sizes[j.Key]++
		switch {
		case sizes[j.Key] > MatrixLimit:
			return fmt.Errorf("%w: the matrix %q has more than %d jobs", eventlog.ErrInvalid, j.Key, MatrixLimit)
		case !jobKey.MatchString(j.Key):
			return fmt.Errorf("%w: a job's key %q", eventlog.ErrInvalid, j.Key)
		case j.Name == "":
			return fmt.Errorf("%w: job %q needs a name", eventlog.ErrInvalid, j.Key)
		case names[j.Name]:
			// Both are listed, but what the rollup and a required check make of
			// them isn't known.
			return Unmodelled("two jobs named %q in one workflow run (A10)", j.Name)
		case slices.Contains(j.Labels, ""):
			return fmt.Errorf("%w: job %q runs on an empty label", eventlog.ErrInvalid, j.Name)
		case len(j.MatrixLabels) > 0 && (j.MatrixName == "" || slices.Contains(j.MatrixLabels, "")):
			return fmt.Errorf("%w: job %q has matrix_labels, which go with a matrix_name and aren't empty", eventlog.ErrInvalid, j.Name)
		case len(j.Labels) == 0 && (j.When == WhenAlways || j.When == WhenNotCancelled || j.If != ""):
			return j.needsLabels()
		}
		if err := j.checkAlone(); err != nil {
			return err
		}
		if f, matrix := first[j.Key]; matrix && !f.inMatrixWith(j) {
			return fmt.Errorf("%w: the jobs of %q differ in needs, when, if, matrix_name, matrix_labels, fail_fast or max_parallel: they are one matrix", eventlog.ErrInvalid, j.Key)
		} else if !matrix {
			if err := j.checkIf(); err != nil {
				return err
			}
			first[j.Key] = j
		}
		names[j.Name] = true
	}
	for i, j := range p {
		unexpanded[p.unexpandedName(i+1)] = j.Key
	}
	for i, j := range p {
		for _, name := range []string{j.Name, p.unexpandedName(i + 1)} {
			if key, ok := unexpanded[name]; ok && key != j.Key {
				return Unmodelled("two jobs named %q in one workflow run (A10)", name)
			}
		}
	}
	if err := p.checkNeeds(first); err != nil {
		return err
	}
	return p.checkFollowing(RunJobs{}, StopNone)
}

// inMatrixWith says that two jobs of a key say the same of what is their matrix's.
func (j PlannedJob) inMatrixWith(o PlannedJob) bool {
	return j.When == o.When && j.If == o.If && j.MatrixName == o.MatrixName && j.failsFast() == o.failsFast() && j.MaxParallel == o.MaxParallel &&
		slices.Equal(j.Needs, o.Needs) && slices.Equal(j.MatrixLabels, o.MatrixLabels)
}

// checkAlone refuses what a job can't say, whatever the others do.
func (j PlannedJob) checkAlone() error {
	switch {
	case j.TimeoutMinutes < 0:
		return fmt.Errorf("%w: job %q times out after %d minutes", eventlog.ErrInvalid, j.Name, j.TimeoutMinutes)
	case j.MaxParallel < 0:
		return fmt.Errorf("%w: job %q has max_parallel %d", eventlog.ErrInvalid, j.Name, j.MaxParallel)
	}
	switch j.When {
	case "", WhenSuccess, WhenAlways, WhenFailure, WhenNotCancelled, WhenNever:
	default:
		return fmt.Errorf("%w: job %q runs when %q", eventlog.ErrInvalid, j.Name, j.When)
	}
	if err := orgdomain.CheckJobPermissions(j.Permissions); err != nil {
		return fmt.Errorf("job %q: %w", j.Name, err)
	}
	if err := j.Environment.check(j.Name); err != nil {
		return err
	}
	return j.Concurrency.check(fmt.Sprintf("job %q", j.Name))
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
