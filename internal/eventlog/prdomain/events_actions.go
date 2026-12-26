package prdomain

import (
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// GitHub Actions (cards 146 and 296, docs/actions.md). The twin plays GitHub's
// half and never a runner's: a workflow run is requested, with its jobs planned
// in it (WorkflowRunRequested), and the twin queues or skips each job as those it
// needs finish (followRuns), as a check run in the run's suite made by GitHub
// Actions' bot. A runner, which is a story or a harness, reports the rest with
// CheckRunUpdated as that bot, through the seed or /_twin/events: no API request
// can act as it. Re-runs and cancelling aren't modelled. How sure each rule is
// stands in the design doc; none is captured (card 147).

// TypeWorkflowRunRequested is something triggering a workflow.
const TypeWorkflowRunRequested eventlog.Type = "workflow_run_requested"

func actionsPayloads() []eventlog.Payload { return []eventlog.Payload{WorkflowRunRequested{}} }

// WorkflowRunRequested is a run of a workflow on a commit, whoever told of it.
// Its actor is who triggered it. The run's check suite is ids.Child(sequence, 1),
// the run ids.Child(sequence, 2), and the workflow ids.Child(sequence, 3) of the
// first run that names its path.
type WorkflowRunRequested struct {
	Repo string `json:"repo"`
	// Path is the workflow file, ".github/workflows/<file>.yml" (or .yaml).
	// Whether the commit has that file isn't checked: the twin doesn't read
	// workflows.
	Path string `json:"path"`
	// Name is the workflow's name (its file's name:, else its path, as GitHub
	// shows it). A workflow keeps the name its first run gave it: a rename
	// is refused (ErrCheckUnmodelled).
	Name string `json:"name"`
	// Event is the webhook event that triggered the run (push, pull_request,
	// workflow_dispatch, ...).
	Event string `json:"event"`
	// SHA is the run's head commit: a pull request's head, not its test merge.
	SHA string `json:"sha"`
	// Branch is the branch or tag it ran for; a pull request's head branch.
	Branch string `json:"branch"`
	// Title is the title GitHub shows for the run: the workflow's run-name if it
	// has one, else the pull request's title or the head commit's subject
	// (believed; DefaultDisplayTitle).
	Title string `json:"title"`
	// RunNumber is for replaying a real run's: greater than the workflow's last.
	// Left out, it is one more than that.
	RunNumber int  `json:"run_number,omitempty"`
	Jobs      Plan `json:"jobs"`
}

// EventType implements eventlog.Payload.
func (WorkflowRunRequested) EventType() eventlog.Type { return TypeWorkflowRunRequested }

// JobRunner is the runner a job was assigned to.
type JobRunner struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	GroupID   int64  `json:"group_id"`
	GroupName string `json:"group_name"`
}

// CheckStep is one step of a GitHub Actions job (a check run of Actions'),
// as its job reports it.
type CheckStep struct {
	Name        string          `json:"name"`
	Number      int             `json:"number"`
	Status      CheckStatus     `json:"status"`
	Conclusion  CheckConclusion `json:"conclusion,omitempty"`
	StartedAt   *time.Time      `json:"started_at,omitempty"`
	CompletedAt *time.Time      `json:"completed_at,omitempty"`
	ExternalID  *string         `json:"external_id,omitempty"`
}

// workflowPath is the shape of a workflow file's path: directly in
// .github/workflows, ending .yml or .yaml (GitHub's docs).
var workflowPath = regexp.MustCompile(`^\.github/workflows/[^/]+\.ya?ml$`)

// eventName is the shape of a webhook event's name.
var eventName = regexp.MustCompile(`^[a-z][a-z_]*$`)

// workflow is what the domain knows of a repository's workflow, for its
// rules: its name, and its last run's number.
type workflow struct {
	name   string
	maxRun int
}

func (cs *checkState) workflow(path string) *workflow {
	if cs.workflows == nil {
		cs.workflows = map[string]*workflow{}
	}
	return cs.workflows[path]
}

// actionsAccess is where GitHub Actions may report: any repository, as
// Actions runs in every repository (believed; whether Actions is turned off
// for a repository isn't modelled), but not an archived one.
func (d *Domain) actionsAccess(repo string) (access, error) {
	info, ok := d.org.Repo(repo)
	if !ok {
		return access{}, fmt.Errorf("%w: repository %q", eventlog.ErrReference, repo)
	}
	if info.Archived {
		return access{}, fmt.Errorf("%w: %s is archived", eventlog.ErrNotAllowed, repo)
	}
	return access{rs: d.state(repo), info: info}, nil
}

func (p WorkflowRunRequested) check(d *Domain, ev eventlog.Event) error {
	if orgdomain.IsActions(ev.Actor) {
		// What a job does with its own token starts no run, but for the two
		// dispatches, which the twin doesn't have yet.
		return unmodelled("a workflow run triggered by GitHub Actions itself")
	}
	a, err := d.repoAccess(ev, p.Repo, orgdomain.Read)
	if err != nil {
		return err
	}
	switch {
	case !workflowPath.MatchString(p.Path):
		return fmt.Errorf("%w: workflow path %q is not a file in .github/workflows", eventlog.ErrInvalid, p.Path)
	case p.Name == "":
		return fmt.Errorf("%w: a workflow run needs its workflow's name", eventlog.ErrInvalid)
	case !eventName.MatchString(p.Event):
		return fmt.Errorf("%w: workflow run event %q", eventlog.ErrInvalid, p.Event)
	case p.Title == "":
		return fmt.Errorf("%w: a workflow run needs a title", eventlog.ErrInvalid)
	case p.RunNumber < 0:
		return fmt.Errorf("%w: run number %d", eventlog.ErrInvalid, p.RunNumber)
	}
	if _, ok := d.git(a.rs).Commit(p.SHA); !ok {
		return fmt.Errorf("%w: commit %s in %s", eventlog.ErrReference, p.SHA, p.Repo)
	}
	if !d.runsFor(a.rs, p.Branch) {
		return fmt.Errorf("%w: %q is no branch or tag of %s, nor the head of a pull request to it", eventlog.ErrReference, p.Branch, p.Repo)
	}
	if wf := a.rs.checks().workflow(p.Path); wf != nil {
		if wf.name != p.Name {
			return unmodelled("workflow %s renamed from %q to %q", p.Path, wf.name, p.Name)
		}
		if p.RunNumber != 0 && p.RunNumber <= wf.maxRun {
			return fmt.Errorf("%w: run number %d of %s, which has run %d", eventlog.ErrInvalid, p.RunNumber, p.Path, wf.maxRun)
		}
	}
	return p.Jobs.check()
}

// runsFor says a workflow can run for a branch or tag: one there is, or the head
// of a pull request to the repository, which may be a fork's.
func (d *Domain) runsFor(rs *repoState, branch string) bool {
	g := d.git(rs)
	if _, ok := g.Tip(branch); ok {
		return true
	}
	if _, ok := g.Ref(gitmodel.TagsPrefix + branch); ok {
		return true
	}
	for _, pr := range rs.prs {
		if pr.head == branch {
			return true
		}
	}
	return false
}

func (p WorkflowRunRequested) apply(d *Domain, ev eventlog.Event) {
	rs := d.state(p.Repo)
	cs := rs.checks()
	wf := cs.workflow(p.Path)
	if wf == nil {
		wf = &workflow{name: p.Name}
		cs.workflows[p.Path] = wf
	}
	wf.maxRun = max(wf.maxRun+1, p.RunNumber)
	suite := ids.Child(ev.Seq, 1)
	cs.suite[suite] = &checkSuite{app: orgdomain.ActionsApp, sha: p.SHA, workflow: p.Path, plan: p.Jobs, triggerActor: fold(ev.Actor)}
	d.running = append(d.running, runningRun{rs, suite})
}

// runningRun is a workflow run some of whose jobs GitHub has still to make.
type runningRun struct {
	rs    *repoState
	suite int64
}

// followRuns is the next job GitHub Actions queues or skips, in the order the
// runs were requested, then the plan's (Domain.Follow).
func (d *Domain) followRuns(last eventlog.Event) (eventlog.Draft, bool) {
	for _, r := range d.running {
		if d.current(r.rs.fullName) != r.rs {
			continue // deleted
		}
		if job, ok := r.rs.nextJob(r.suite); ok {
			if next, ok := d.allowed(last, orgdomain.ActionsBot, job); ok {
				return next, true
			}
		}
	}
	return eventlog.Draft{}, false
}

// nextJob is the check run GitHub Actions makes next in a workflow run.
func (rs *repoState) nextJob(suite int64) (CheckRunCreated, bool) {
	s := rs.check.suite[suite]
	place, skipped, ok := s.plan.Next(rs.check.jobs(s, nil))
	if !ok {
		return CheckRunCreated{}, false
	}
	run := CheckRunCreated{Repo: rs.fullName, HeadSHA: s.sha, Name: s.plan[place-1].Name, Status: CheckQueued, CheckSuite: suite, Job: place}
	if skipped {
		run.Name, run.Status, run.Conclusion = s.plan.skippedName(place), CheckCompleted, ConclusionSkipped
	}
	return run, true
}

// jobs are a workflow run's jobs as read at a moment, or, without one, as its
// events left them: what is queued next can't depend on what time it is.
func (cs *checkState) jobs(s *checkSuite, at *time.Time) RunJobs {
	out := RunJobs{}
	for _, id := range s.runs {
		r := cs.runs[id]
		if at != nil {
			out[r.job] = r.runNow(*at)
			continue
		}
		out[r.job] = SuiteRun{Status: r.status, Conclusion: r.conclusion}
	}
	return out
}

// runsPlanned forgets the runs whose jobs have all been made.
func (d *Domain) runsPlanned() {
	d.running = slices.DeleteFunc(d.running, func(r runningRun) bool {
		s := r.rs.check.suite[r.suite]
		return s.plan.planned(r.rs.check.jobs(s, nil))
	})
}

// checkJobMade checks a job of a workflow run: the one the twin makes next, as
// it makes it. A log that has it is that log (docs/event-log.md); nobody else
// says which jobs a run has.
func (p CheckRunCreated) checkJobMade(rs *repoState) error {
	s := rs.checks().suite[p.CheckSuite]
	if s == nil || !s.isActions() {
		return fmt.Errorf("%w: GitHub Actions' check suite %d", eventlog.ErrReference, p.CheckSuite)
	}
	if p.Job < 1 || p.Job > len(s.plan) || p.Name != s.plan[p.Job-1].Name && p.Name != s.plan.skippedName(p.Job) {
		return fmt.Errorf("%w: job %d, %q, isn't in the plan of the workflow run", eventlog.ErrInvalid, p.Job, p.Name)
	}
	next, ok := rs.nextJob(p.CheckSuite)
	p.Repo = rs.fullName
	if !ok || !reflect.DeepEqual(next, p) {
		return fmt.Errorf("%w: GitHub Actions queues and skips a workflow run's jobs itself, and doesn't make %q so now", eventlog.ErrInvalid, p.Name)
	}
	return nil
}

// checkJobReport checks what a runner says of a job: that it started, and on
// which runner, its steps, and how it ended, once; and that the twin can make the
// jobs its end brings on.
func (p CheckRunUpdated) checkJobReport(cs *checkState, run *checkRun) error {
	if err := p.checkReported(run); err != nil || p.Conclusion == "" {
		return err
	}
	s := cs.suite[run.suite]
	jobs := cs.jobs(s, nil)
	jobs[run.job] = SuiteRun{Status: CheckCompleted, Conclusion: p.Conclusion}
	return s.plan.checkFollowing(jobs)
}

func (p CheckRunUpdated) checkReported(run *checkRun) error {
	starts := run.status == CheckQueued && (p.Status == CheckInProgress || p.Conclusion != "")
	switch {
	case run.status == CheckCompleted:
		return unmodelled("a report on job %d, which has finished", p.Run)
	case p.Name != nil && *p.Name != run.name:
		return unmodelled("renaming job %d", p.Run)
	case p.Status == CheckQueued && run.status != CheckQueued:
		return unmodelled("queuing job %d again", p.Run)
	case run.status == CheckQueued && !starts && (len(p.Steps) > 0 || p.StartedAt != nil):
		return fmt.Errorf("%w: job %d has steps or a start in a report that doesn't start it: say %q, and its runner", eventlog.ErrInvalid, p.Run, CheckInProgress)
	case p.Runner != nil && !starts:
		return fmt.Errorf("%w: job %d gets its runner as it starts", eventlog.ErrInvalid, p.Run)
	case p.Runner == nil && starts && p.Conclusion != ConclusionCancelled:
		return fmt.Errorf("%w: job %d started without saying on which runner", eventlog.ErrInvalid, p.Run)
	case p.Runner != nil && (p.Runner.Name == "" || p.Runner.GroupName == "" || p.Runner.ID < 0 || p.Runner.GroupID < 0):
		return fmt.Errorf("%w: a runner needs a name and a group, and IDs that aren't negative", eventlog.ErrInvalid)
	}
	switch p.Conclusion { //nolint:exhaustive // the rest are refused below
	case "", ConclusionSuccess, ConclusionFailure, ConclusionCancelled, ConclusionTimedOut:
		return nil
	case ConclusionSkipped:
		return fmt.Errorf("%w: GitHub skips a job, by its run's plan, and no runner does", eventlog.ErrInvalid)
	}
	return unmodelled("a job's conclusion %q", p.Conclusion)
}

// checkSteps checks a job's steps: given only by GitHub Actions, numbered
// from 1 in order, each completed exactly when it has a conclusion, in
// whole seconds, and not completed before it started.
func checkSteps(actor string, steps []CheckStep) error {
	if len(steps) > 0 && !orgdomain.IsActions(actor) {
		return fmt.Errorf("%w: only GitHub Actions' jobs have steps", eventlog.ErrInvalid)
	}
	for i, s := range steps {
		if s.Number != i+1 || s.Name == "" {
			return fmt.Errorf("%w: step %d needs a name and the number %d", eventlog.ErrInvalid, i+1, i+1)
		}
		switch s.Status {
		case CheckQueued, CheckInProgress, CheckCompleted:
		case CheckWaiting, CheckRequested, CheckPending:
			return unmodelled("step %d's status %q", s.Number, s.Status)
		default:
			return fmt.Errorf("%w: step %d's status %q", eventlog.ErrInvalid, s.Number, s.Status)
		}
		if err := checkConclusionGiven(s.Conclusion); err != nil {
			return fmt.Errorf("step %d: %w", s.Number, err)
		}
		if (s.Status == CheckCompleted) != (s.Conclusion != "") || (s.CompletedAt != nil && s.Status != CheckCompleted) {
			return fmt.Errorf("%w: step %d is completed exactly when it has a conclusion", eventlog.ErrInvalid, s.Number)
		}
		if err := checkTimes(s.StartedAt, s.CompletedAt); err != nil {
			return fmt.Errorf("step %d: %w", s.Number, err)
		}
		if s.StartedAt != nil && s.CompletedAt != nil && s.CompletedAt.Before(*s.StartedAt) {
			return fmt.Errorf("%w: step %d completed before it started", eventlog.ErrInvalid, s.Number)
		}
	}
	return nil
}

// isActions reports whether a suite is GitHub Actions'.
func (s *checkSuite) isActions() bool { return s.app == orgdomain.ActionsApp }

// refuseActionsRerequest refuses rerequesting GitHub Actions' suite or job:
// on GitHub that re-runs the workflow as a new attempt, which the twin
// doesn't model yet (docs/actions.md A4).
func refuseActionsRerequest(s *checkSuite, what string, id int64) error {
	if s.isActions() {
		return unmodelled("rerequesting GitHub Actions' %s %d: a re-run is a new attempt, which isn't modelled", what, id)
	}
	return nil
}

// DefaultDisplayTitle is the title GitHub shows for a workflow run with no
// run-name (believed, GitHub's docs on run-name: "If run-name is omitted or
// is only whitespace, then the run name is set to event-specific
// information"): for a pull_request or pull_request_target run, the title
// of the open pull request of the repository whose head is the commit (the
// lowest number if several), else the commit's subject. ok is false if the
// repository has no such commit, or a pull request run no such pull request.
// The story builder asks it; the event records the result.
func (d *Domain) DefaultDisplayTitle(repo, sha, event string) (string, bool) {
	if _, there := d.org.Repo(repo); !there {
		return "", false
	}
	rs := d.state(repo)
	c, ok := d.git(rs).Commit(sha)
	if !ok {
		return "", false
	}
	if event != "pull_request" && event != "pull_request_target" {
		subject, _, _ := strings.Cut(c.Message, "\n")
		return subject, true
	}
	numbers := make([]int, 0, len(rs.prs))
	for n := range rs.prs {
		numbers = append(numbers, n)
	}
	slices.Sort(numbers)
	for _, n := range numbers {
		pr := rs.prs[n]
		if pr.state != Open {
			continue
		}
		if head, ok := d.liveHead(rs, pr); ok && head.SHA == sha {
			return pr.title, true
		}
	}
	return "", false
}

// WorkflowJob is the check run of a workflow run's job, by the run's check suite
// and the job's name; ok is false until GitHub Actions has made it. The story
// builder asks it.
func (d *Domain) WorkflowJob(repo string, suite int64, name string) (id int64, ok bool) {
	rs := d.current(repo)
	if rs == nil || rs.check == nil || rs.check.suite[suite] == nil {
		return 0, false
	}
	for _, id := range rs.check.suite[suite].runs {
		if rs.check.runs[id].name == name {
			return id, true
		}
	}
	return 0, false
}

// BranchAt is the one branch of a repository whose tip is the commit; ok is false
// if there is none, or several. The story builder asks it.
func (d *Domain) BranchAt(repo, sha string) (branch string, ok bool) {
	if _, there := d.org.Repo(repo); !there {
		return "", false
	}
	rs := d.state(repo) // one no event of this domain has touched has its auto_init commit
	for _, ref := range d.git(rs).Refs() {
		name, isBranch := strings.CutPrefix(ref, gitmodel.HeadsPrefix)
		if !isBranch {
			continue
		}
		if tip, _ := d.git(rs).Tip(name); tip == nil || tip.SHA != sha {
			continue
		}
		if ok {
			return "", false
		}
		branch, ok = name, true
	}
	return branch, ok
}
