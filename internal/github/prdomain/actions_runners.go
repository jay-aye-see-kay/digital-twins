package prdomain

import (
	"fmt"
	"hash/crc32"
	"maps"
	"math"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Runner rules that run GitHub Actions' jobs (card 343, docs/actions.md#rules-that-run-jobs):
// how the job goes that a rule has, and the reports that a runner would make of it
// (CheckRunUpdated). Which jobs there are to run, and when, is prdb's (run_rules.go).

// JobOutcome is how a runner rule has a job end, and what it leaves. Its fields are those of the
// report that ends the job, but for the steps, whose times follow from their lengths.
type JobOutcome struct {
	// Conclusion is success, failure, cancelled or timed_out, and has to be said.
	Conclusion CheckConclusion `json:"conclusion"`
	// Log is the whole job's, where its steps have none of their own.
	Log       *blob.Content     `json:"log,omitempty"`
	Steps     []OutcomeStep     `json:"steps,omitempty"`
	Outputs   map[string]string `json:"outputs,omitempty"`
	Output    *CheckOutput      `json:"output,omitempty"`
	Artifacts []JobArtifact     `json:"artifacts,omitempty"` // a "*" in a name is the job's name
}

// OutcomeStep is a step of the job, in its place.
type OutcomeStep struct {
	Name string `json:"name"`
	// Conclusion is success if it isn't said, or skipped after a step that failed.
	Conclusion CheckConclusion `json:"conclusion,omitempty"`
	// RunFor is how many seconds it takes. Those that don't say share what the others leave of
	// the job's time.
	RunFor *int64 `json:"run_for,omitempty"`
	// Always is that it runs after a step that failed, and in a job told to stop.
	Always bool          `json:"always,omitempty"`
	Log    *blob.Content `json:"log,omitempty"`
}

// Blobs implements blob.Namer.
func (o JobOutcome) Blobs() []blob.Ref {
	p := CheckRunUpdated{Log: o.Log, Artifacts: o.Artifacts}
	for _, s := range o.Steps {
		p.Steps = append(p.Steps, CheckStep{Log: s.Log})
	}
	return p.Blobs()
}

// ends are how the steps end in a job that nothing stops.
func (o JobOutcome) ends() []CheckConclusion {
	out := make([]CheckConclusion, len(o.Steps))
	failed := false
	for i, s := range o.Steps {
		switch {
		case s.Conclusion != "":
			out[i] = s.Conclusion
		case failed && !s.Always:
			out[i] = ConclusionSkipped
		default:
			out[i] = ConclusionSuccess
		}
		failed = failed || out[i] != ConclusionSuccess && out[i] != ConclusionSkipped
	}
	return out
}

// lengths are the seconds that each step takes of a job's, given how each ends: a skipped one
// takes none. left is what is over once every one that says has its own, less than 0 if they
// take too long.
func (o JobOutcome) lengths(runFor int64, ends []CheckConclusion) (out []int64, left int64) {
	out, left = make([]int64, len(o.Steps)), runFor
	unsaid := int64(0)
	for i, s := range o.Steps {
		switch {
		case ends[i] == ConclusionSkipped:
		case s.RunFor != nil:
			out[i] = *s.RunFor
			left -= out[i]
		default:
			unsaid++
		}
	}
	n := int64(0)
	for i, s := range o.Steps {
		if ends[i] != ConclusionSkipped && s.RunFor == nil {
			out[i] = left*(n+1)/unsaid - left*n/unsaid
			n++
		}
	}
	return out, left
}

// stopping is when a job that runs is told to stop, and when it has to be over, in seconds
// from its start.
type stopping struct{ at, by int64 }

func never() stopping { return stopping{math.MaxInt64, math.MaxInt64} }

// playedStep is a step of a job that is over, in seconds from the job's start.
type playedStep struct {
	starts, ends int64
	conclusion   CheckConclusion
	cut          bool // it was stopped
}

// played is a job that is over.
type played struct {
	steps []playedStep
	ends  int64
	// stopped is that it was told to stop before it would have ended.
	stopped bool
}

// plays is how a job goes that runs for so many seconds unless it is told to stop. The step that
// runs then is cancelled and those after it are skipped (observed), but for one that always
// runs, which takes its time ("the job will continue to run … steps that need to run"), as
// long as there is some.
func (o JobOutcome) plays(runFor int64, stop stopping) played {
	ends := o.ends()
	lengths, _ := o.lengths(runFor, ends)
	out := played{steps: make([]playedStep, len(o.Steps)), ends: runFor, stopped: stop.at < runFor}
	at, told := int64(0), false
	for i, s := range o.Steps {
		step := playedStep{starts: at, ends: at + lengths[i], conclusion: ends[i]}
		switch {
		case step.conclusion == ConclusionSkipped, step.ends <= stop.at:
		case told && (!s.Always || at >= stop.by):
			step.ends, step.conclusion = at, ConclusionSkipped
		case !s.Always:
			step.ends, step.conclusion, step.cut, told = stop.at, ConclusionCancelled, true, true
		default:
			told = true
			if step.ends > stop.by {
				step.ends, step.conclusion, step.cut = stop.by, ConclusionCancelled, true
			}
		}
		out.steps[i], at = step, step.ends
	}
	if out.stopped {
		out.ends = max(stop.at, at)
	}
	return out
}

// canceled is what a runner writes of a step it stopped, or of the job if it doesn't tell steps
// apart (remembered of GitHub's runner).
const canceled = "##[error]The operation was canceled.\n"

// reported are the steps as the report that ends the job has them.
func (o JobOutcome) reported(started time.Time, p played) []CheckStep {
	out := make([]CheckStep, 0, len(o.Steps))
	for i, s := range o.Steps {
		step := p.steps[i]
		begins, ends := started.Add(time.Duration(step.starts)*time.Second), started.Add(time.Duration(step.ends)*time.Second)
		told := CheckStep{Name: s.Name, Number: i + 1, Status: CheckCompleted, Conclusion: step.conclusion, StartedAt: &begins, CompletedAt: &ends, Log: s.Log}
		switch {
		case step.conclusion == ConclusionSkipped:
			told.Log = nil
		case step.cut && s.Log != nil:
			told.Log = new(blob.Text(canceled))
		}
		out = append(out, told)
	}
	return out
}

// beginning are the steps as the job starts: the first runs, and the others wait.
func (o JobOutcome) beginning(at time.Time) []CheckStep {
	out := make([]CheckStep, 0, len(o.Steps))
	for i, s := range o.Steps {
		out = append(out, CheckStep{Name: s.Name, Number: i + 1, Status: CheckQueued})
	}
	if len(out) > 0 {
		out[0].Status, out[0].StartedAt = CheckInProgress, &at
	}
	return out
}

// report is how the job called name ends.
func (o JobOutcome) report(started time.Time, name string, p played) CheckRunUpdated {
	out := CheckRunUpdated{Conclusion: o.Conclusion, Steps: o.reported(started, p), Log: o.Log, Outputs: map[string]string{}}
	if p.stopped {
		out.Conclusion = ConclusionCancelled
		if o.Log != nil {
			out.Log = new(blob.Text(canceled))
		}
		return out
	}
	maps.Copy(out.Outputs, o.Outputs)
	out.Output = o.Output
	for _, a := range o.Artifacts {
		a.Name = strings.ReplaceAll(a.Name, "*", inArtifact(name))
		out.Artifacts = append(out.Artifacts, a)
	}
	return out
}

// inArtifact is a job's name without what no artifact's name has.
func inArtifact(job string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(badInName+"/", r) {
			return '-'
		}
		return r
	}, job)
}

// failure is the end of a job that can't end as its rule says, because of what others did, such
// as an artifact of a name that is taken: it fails, as a job whose step can't do its work, and
// its log says why, since no answer to the harness can.
func (o JobOutcome) failure(started time.Time, p played, why error) CheckRunUpdated {
	words := "##[error]The runner rule's job couldn't end as the rule says: " + why.Error() + "\n"
	out := CheckRunUpdated{Conclusion: ConclusionFailure, Steps: o.reported(started, p), Outputs: map[string]string{}}
	last := -1
	bySteps := false
	for i, s := range out.Steps {
		if s.Conclusion != ConclusionSkipped {
			last = i
		}
		bySteps = bySteps || s.Log != nil
	}
	if last >= 0 {
		out.Steps[last].Conclusion = ConclusionFailure
	}
	if bySteps {
		out.Steps[last].Log = withWords(out.Steps[last].Log, words)
	} else {
		out.Log = withWords(o.Log, words)
	}
	return out
}

func withWords(log *blob.Content, words string) *blob.Content {
	if log != nil && log.Brought() {
		words = string(log.Data) + words
	}
	return new(blob.Text(words))
}

// CheckRunnerRule refuses a rule for what no job can come to, as it is scripted. What depends on the
// run, such as whether an artifact's name is free, is only known as the job ends (failure).
func CheckRunnerRule(blobs blob.Source, r runners.Rule[JobOutcome]) error {
	if r.Outcome == nil {
		return nil
	}
	o := *r.Outcome
	invalid := func(format string, args ...any) error {
		return fmt.Errorf("%w: outcome: %s", write.ErrInvalid, fmt.Sprintf(format, args...))
	}
	switch o.Conclusion { //nolint:exhaustive // the rest are refused
	case ConclusionSuccess, ConclusionFailure, ConclusionCancelled, ConclusionTimedOut:
	case "":
		return invalid(`say its conclusion: "success", "failure", "cancelled" or "timed_out"`)
	default:
		return invalid("no runner ends a job as %q", o.Conclusion)
	}
	ends := o.ends()
	for i, s := range o.Steps {
		switch s.Conclusion { //nolint:exhaustive // the rest are refused
		case "", ConclusionSuccess, ConclusionFailure, ConclusionCancelled, ConclusionSkipped:
		default:
			return invalid("step %d, %q, ends as %q", i+1, s.Name, s.Conclusion)
		}
		if s.RunFor != nil && (*s.RunFor < 0 || *s.RunFor > runners.MaxSeconds) {
			return invalid("step %d, %q, runs for %d seconds", i+1, s.Name, *s.RunFor)
		}
	}
	if _, left := o.lengths(*r.RunFor, ends); left < 0 {
		return invalid("its steps take %d seconds more than the job's run_for", -left)
	}
	if o.Conclusion == ConclusionFailure && len(ends) > 0 && !slices.Contains(ends, ConclusionFailure) {
		return invalid(`the job fails, and none of its steps does: say "conclusion": "failure" of one`)
	}
	return o.report(time.Unix(0, 0).UTC(), "job", o.plays(*r.RunFor, never())).checkAlone(blobs)
}

// checkAlone checks a report that ends a job that runs, but for what depends on the run.
func (p CheckRunUpdated) checkAlone(blobs blob.Source) error {
	if err := checkRequest(p.Status, p.Conclusion, nil, nil, p.Output, nil, false, true); err != nil {
		return err
	}
	if err := checkSteps(orgdomain.ActionsBot, p.Steps); err != nil {
		return err
	}
	if _, err := p.checkOutputNames(); err != nil {
		return err
	}
	return p.Leaves(blobs, orgdomain.ActionsBot, ReportedRun{Status: CheckInProgress})
}

// WorkflowRunNames are what a runner rule can call a workflow run by.
type WorkflowRunNames struct {
	Repo, Path, Name, Event, Branch string
	Attempt                         int
}

// Offered is a job of the run as a rule matches it.
func (n WorkflowRunNames) Offered(id string, j PlannedJob) runners.Job {
	out := runners.Job{ID: id, Names: []string{j.Name}, Labels: slices.Clone(j.Labels), Lane: n.Repo} // an archived one holds up all of its
	if j.Key != j.Name {
		out.Names = append(out.Names, j.Key)
	}
	out.Labels = append(out.Labels,
		"repo="+n.Repo, "workflow="+n.Path, "workflow="+path.Base(n.Path), "event="+n.Event, "branch="+n.Branch, "attempt="+strconv.Itoa(n.Attempt))
	if n.Name != n.Path {
		out.Labels = append(out.Labels, "workflow="+n.Name)
	}
	for _, name := range slices.Sorted(maps.Keys(j.Matrix)) {
		out.Labels = append(out.Labels, "matrix."+name+"="+j.Matrix[name])
	}
	return out
}

// stops is when a job that runs is told to stop, and when GitHub ends it itself: a job that is
// out of its own time has none left.
func (j JobNow) stops(planned PlannedJob) stopping {
	limit := int64(planned.timeout() / time.Second)
	if told := int64(j.Told.Sub(j.Began) / time.Second); !j.Told.IsZero() && told < limit {
		return stopping{told, min(told+int64(CancelTimeout/time.Second), limit)}
	}
	return stopping{limit, limit}
}

// Ruled is a job that a runner rule has, and what that has its runner do next.
type Ruled struct {
	JobNow

	Repo    string
	Planned PlannedJob
	Name    string // its check run's
	Due     runners.Due[JobOutcome]
}

func (r Ruled) plays() played { return r.Due.Outcome.plays(r.Due.RunFor, r.stops(r.Planned)) }

// StopsAt is when its runner is done with a job that is told to stop, or whose time is up, before
// it would have ended.
func (r Ruled) StopsAt() (at time.Time, ok bool) {
	if r.Due.Outcome == nil {
		return at, false
	}
	p := r.plays()
	return r.Began.Add(time.Duration(p.ends) * time.Second), p.stopped
}

// Reports is what the runner says next of it: that it starts, or how it ends.
func (r Ruled) Reports() CheckRunUpdated {
	if r.Due.Ends {
		return r.says(r.Due.Outcome.report(r.Began, r.Name, r.plays()))
	}
	up := CheckRunUpdated{Status: CheckInProgress, Runner: runnerOf(r.Due.Runner, r.Planned, r.ID)}
	if r.Due.Outcome != nil {
		up.Steps = r.Due.Outcome.beginning(r.Due.At)
	}
	return r.says(up)
}

func (r Ruled) says(up CheckRunUpdated) CheckRunUpdated {
	up.Repo, up.Run = r.Repo, r.ID
	return up
}

// Fails is what it says of one that can't end so, and why.
func (r Ruled) Fails(why error) CheckRunUpdated {
	return r.says(r.Due.Outcome.failure(r.Began, r.plays(), why))
}

// The runner that a rule's job is on where the rule doesn't say, as GitHub names its own: "GitHub
// Actions" and its ID, in the group 0 (observed). Of another nothing is known but that new
// runners are in the default group.
const (
	hostedGroup  = "GitHub Actions"
	defaultGroup = "Default"
)

// runnerOf is the runner a job is given: by the rule's name for it, in which a "*" is a number of
// the job's own, as a runner's that is made for one job is.
func runnerOf(named string, j PlannedJob, job int64) *JobRunner {
	switch {
	case named == "" && j.hosted():
		return &JobRunner{ID: job, Name: hostedGroup + " " + strconv.FormatInt(job, 10), GroupName: hostedGroup}
	case named == "":
		named = "runner-*"
	}
	if strings.Contains(named, "*") {
		return &JobRunner{ID: job, Name: strings.ReplaceAll(named, "*", strconv.FormatInt(job, 10)), GroupID: 1, GroupName: defaultGroup}
	}
	const ids = 1_000_000 // one of a name has one ID, wherever it runs
	return &JobRunner{ID: 1 + int64(crc32.ChecksumIEEE([]byte(named))%ids), Name: named, GroupID: 1, GroupName: defaultGroup}
}
