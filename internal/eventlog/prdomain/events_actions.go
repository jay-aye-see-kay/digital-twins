package prdomain

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// GitHub Actions (cards 146, 296, 308, 309 and 313, docs/actions.md). The twin plays GitHub's
// half and never a runner's: a workflow run is requested, with its jobs planned
// in it (WorkflowRunRequested), and the twin queues or skips each job as those it
// needs finish (followRuns), as a check run in the run's suite made by GitHub
// Actions' bot. A runner, which is a story or a harness, reports the rest with
// CheckRunUpdated as that bot, through the seed or /_twin/events: no API request
// can act as it. A run can be asked to stop (WorkflowRunCancelRequested) and run again
// (WorkflowRunRerequested, in events_actions_rerun.go), and time ends what nobody reports
// on (actions_limits.go). How sure each rule is stands in the design doc; none is captured
// (card 147).

// Event types for GitHub Actions.
const (
	// TypeWorkflowRunRequested is something triggering a workflow.
	TypeWorkflowRunRequested eventlog.Type = "workflow_run_requested"
	// TypeWorkflowRunCancelRequested is someone, or a run's time, asking it to stop.
	TypeWorkflowRunCancelRequested eventlog.Type = "workflow_run_cancel_requested"
	// TypeWorkflowRunRerequested is someone running a run that is over again.
	TypeWorkflowRunRerequested eventlog.Type = "workflow_run_rerequested"
	// TypeWorkflowRunDeleted is a run deleted, with its jobs.
	TypeWorkflowRunDeleted eventlog.Type = "workflow_run_deleted"
	// TypeWorkflowDisabled and TypeWorkflowEnabled turn a workflow off and on.
	TypeWorkflowDisabled eventlog.Type = "workflow_disabled"
	TypeWorkflowEnabled  eventlog.Type = "workflow_enabled"
)

func actionsEnvironmentPayloads() []eventlog.Payload {
	return []eventlog.Payload{DeploymentsReviewed{}}
}

func actionsPayloads() []eventlog.Payload {
	return []eventlog.Payload{WorkflowRunRequested{}, WorkflowRunCancelRequested{}, WorkflowRunRerequested{}, WorkflowRunDeleted{}, WorkflowDisabled{}, WorkflowEnabled{}, WorkflowRunLogsDeleted{}, WorkflowArtifactDeleted{}, JobTokenIssued{}, WorkflowDispatched{}, RepositoryDispatched{}, WorkflowScheduleDue{}, WorkflowSchedulesLeftOut{}, WorkflowRunsDue{}}
}

// Why a workflow run or a workflow can't be changed so, each wrapped with an eventlog
// kind.
var (
	// ErrWorkflowRunOver means a run has completed, so it can't be cancelled.
	ErrWorkflowRunOver = errors.New("the workflow run has completed")
	// ErrWorkflowRunYoung means a run isn't over nor WorkflowRunDeletable old, so it
	// can't be deleted. What GitHub answers isn't known (A11).
	ErrWorkflowRunYoung = errors.New("the workflow run isn't over, nor more than two weeks old")
	// ErrWorkflowDisabled means a workflow is turned off, so nothing triggers it.
	ErrWorkflowDisabled = errors.New("the workflow is disabled")
	// ErrWorkflowAsIs means a workflow is turned off, or on, already: a command handler
	// appends nothing.
	ErrWorkflowAsIs = errors.New("the workflow is so already")
)

// WorkflowRunDeletable is how old a run has to be to be deleted before it is over:
// "completed, or is more than two weeks old".
const WorkflowRunDeletable = 14 * 24 * time.Hour

// WorkflowState is whether a workflow can be triggered, in REST's words. A fork and
// inactivity have states of their own, which nothing brings about here.
type WorkflowState string

// The states a workflow of the twin's has.
const (
	WorkflowActive           WorkflowState = "active"
	WorkflowDisabledManually WorkflowState = "disabled_manually"
	WorkflowDeleted          WorkflowState = "deleted" // its file has gone from the default branch
)

// WorkflowRunRequested is a run of a workflow on a commit, whoever told of it.
// Its actor is who triggered it. The run's check suite is ids.Child(sequence, 1),
// the run ids.Child(sequence, 2), and the workflow, if nothing brought its path before,
// ids.Child(sequence, 3).
type WorkflowRunRequested struct {
	Repo string `json:"repo"`
	// Path is the workflow file, ".github/workflows/<file>.yml" (or .yaml).
	// Whether the commit has that file isn't checked.
	Path string `json:"path"`
	// Name is the workflow's name in the file it ran (its name:, else its path, as
	// GitHub shows it). Whether the file says so isn't checked.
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
	RunNumber int `json:"run_number,omitempty"`
	// Concurrency is the group it waits for its turn in (the file's `concurrency`), nil for
	// none.
	Concurrency *Concurrency `json:"concurrency,omitempty"`
	// ByRun is the run whose workflow_run started this one, 0 for none and for one that
	// nobody told of.
	ByRun int64 `json:"by_run,omitempty"`
	Jobs  Plan  `json:"jobs"`
}

// EventType implements eventlog.Payload.
func (WorkflowRunRequested) EventType() eventlog.Type { return TypeWorkflowRunRequested }

// WorkflowRunCancelRequested is someone with write, or an App with actions at write,
// asking a workflow run to stop before it is over, by its database ID. What follows is
// the twin's to make: its jobs end one by one, each an event of its own
// (docs/actions.md#cancelling). With Force no job goes on, whatever its if: says.
//
// GitHub Actions' own bot is its actor when the run is out of time
// (WorkflowRunTimeout), which only the twin says.
type WorkflowRunCancelRequested struct {
	Repo  string `json:"repo"`
	Run   int64  `json:"run"`
	Force bool   `json:"force,omitempty"`
}

// EventType implements eventlog.Payload.
func (WorkflowRunCancelRequested) EventType() eventlog.Type { return TypeWorkflowRunCancelRequested }

// WorkflowRunDeleted is someone with write, or an App with actions at write, deleting a
// workflow run by its database ID. Its jobs go with it, and their check runs and suite
// (believed, A11), so whatever the commit's checks held or let through is asked again.
type WorkflowRunDeleted struct {
	Repo string `json:"repo"`
	Run  int64  `json:"run"`
}

// EventType implements eventlog.Payload.
func (WorkflowRunDeleted) EventType() eventlog.Type { return TypeWorkflowRunDeleted }

// WorkflowDisabled is someone with write, or an App with actions at write, turning a
// workflow off, by its file's path: nothing triggers it any more. Its runs go on.
type WorkflowDisabled struct {
	Repo string `json:"repo"`
	Path string `json:"path"`
}

// EventType implements eventlog.Payload.
func (WorkflowDisabled) EventType() eventlog.Type { return TypeWorkflowDisabled }

// WorkflowEnabled is the same turning it on again.
type WorkflowEnabled struct {
	Repo string `json:"repo"`
	Path string `json:"path"`
}

// EventType implements eventlog.Payload.
func (WorkflowEnabled) EventType() eventlog.Type { return TypeWorkflowEnabled }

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
	// Log is what the step wrote so far. A later report that has the step without one
	// leaves it as it was (events_actions_log.go).
	Log *blob.Content `json:"log,omitempty"`
}

// workflowPath is the shape of a workflow file's path: directly in
// .github/workflows, ending .yml or .yaml (GitHub's docs).
var workflowPath = regexp.MustCompile(`^\.github/workflows/[^/]+\.ya?ml$`)

// eventName is the shape of a webhook event's name.
var eventName = regexp.MustCompile(`^[a-z][a-z_]*$`)

// workflow is what the domain knows of a repository's workflow, for its
// rules: its last run's number, deleted or not, and whether it is off. It has one once a
// run names it or somebody turns it off or on.
type workflow struct {
	maxRun   int
	disabled bool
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
	if err := p.checkRun(d, ev); err != nil {
		return err
	}
	if d.isStarting(ev) {
		return nil
	}
	return p.checkNotStarted(d, d.state(p.Repo))
}

// checkRun is the check of a run whoever tells of it, the twin too.
func (p WorkflowRunRequested) checkRun(d *Domain, ev eventlog.Event) error {
	if orgdomain.IsActions(ev.Actor) && !isDispatch(p.Event) && !isOfNobody(p.Event) {
		// What a job does with its own token starts no run, but for the two dispatches.
		return unmodelled("a workflow run triggered by GitHub Actions itself")
	}
	a, err := d.triggerAccess(ev, p.Repo)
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
	case p.ByRun != 0 && (p.Event != eventWorkflowRun || a.rs.checks().workflowRuns[p.ByRun] == 0):
		return fmt.Errorf("%w: run %d, whose workflow_run is to start one for %s", eventlog.ErrReference, p.ByRun, p.Event)
	}
	if _, ok := d.git(a.rs).Commit(p.SHA); !ok {
		return fmt.Errorf("%w: commit %s in %s", eventlog.ErrReference, p.SHA, p.Repo)
	}
	if !d.runsFor(a.rs, p.Branch) {
		return fmt.Errorf("%w: %q is no branch or tag of %s, nor the head of a pull request to it", eventlog.ErrReference, p.Branch, p.Repo)
	}
	if wf := a.rs.checks().workflow(p.Path); wf != nil {
		if wf.disabled {
			return fmt.Errorf("%w: %w: %s in %s", eventlog.ErrNotAllowed, ErrWorkflowDisabled, p.Path, p.Repo)
		}
		if p.RunNumber != 0 && p.RunNumber <= wf.maxRun {
			return fmt.Errorf("%w: run number %d of %s, which has run %d", eventlog.ErrInvalid, p.RunNumber, p.Path, wf.maxRun)
		}
	}
	if err := p.Concurrency.check("the run"); err != nil {
		return err
	}
	if err := p.Jobs.check(); err != nil {
		return err
	}
	return p.Jobs.checkEnvironments(a.rs, p.Event)
}

// triggerAccess is where somebody may trigger a run: whoever can see the repository, and
// the merge queue's bot and GitHub Actions' own, which GitHub has in every one.
func (d *Domain) triggerAccess(ev eventlog.Event, repo string) (access, error) {
	if p, ok := ev.Payload.(WorkflowRunRequested); orgdomain.IsMergeQueue(ev.Actor) || orgdomain.IsActions(ev.Actor) || ok && isOfNobody(p.Event) {
		return d.actionsAccess(repo)
	}
	return d.repoAccess(ev, repo, orgdomain.Read)
}

// isOfNobody says that nobody does what starts a run for the event as it starts, so that it
// doesn't matter what its actor, who did something once, may do now: "removing a user from an
// organization will not prevent scheduled workflows which had that user as their actor from
// running" (documented; of another run's end, believed).
func isOfNobody(event string) bool {
	return event == workflowfile.EventSchedule || event == eventWorkflowRun
}

// chainedOf is how many runs before one started each other by their workflow_run.
func (cs *checkState) chainedOf(p WorkflowRunRequested) int {
	if p.Event != eventWorkflowRun {
		return 0
	}
	if by := cs.suite[cs.workflowRuns[p.ByRun]]; by != nil {
		return by.chained + 1
	}
	return 1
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
		wf = &workflow{}
		cs.workflows[p.Path] = wf
	}
	wf.maxRun = max(wf.maxRun+1, p.RunNumber)
	suite, run := ids.Child(ev.Seq, 1), ids.Child(ev.Seq, 2)
	cs.suite[suite] = &checkSuite{
		app: orgdomain.ActionsApp, sha: p.SHA, workflow: p.Path, event: p.Event, name: p.Name, branch: p.Branch, group: p.Concurrency, plan: p.Jobs, triggerActor: fold(ev.Actor), run: run, created: ev.At, from: d.originOf(rs, p),
		attempt: 1, requested: ev.At, jobs: map[int]int64{}, title: p.Title, number: wf.maxRun, by: ev.Actor, chained: cs.chainedOf(p),
	}
	cs.workflowRuns[run] = suite
	if !d.isStarting(ev) { // which is another than one that is missing for the same event
		rs.told(p)
		d.toldHeld(rs, p)
	}
	d.running = append(d.running, runningRun{rs, suite})
	d.runComes(rs, suite, ev.At)
}

// runComes has a workflow run come into its group, if it has one, as it or another attempt of
// it is requested, and works out what comes next of it.
func (d *Domain) runComes(rs *repoState, suite int64, at time.Time) {
	if s := rs.check.suite[suite]; s.group != nil {
		d.comes(rs, GroupMember{Suite: suite}, *s.group, at)
	}
	d.runChanged(rs, suite, at)
}

// actionsWriter is who may change a repository's runs and workflows: who can write to
// it, and an App with actions at write (documented), and not where it is archived.
func (d *Domain) actionsWriter(ev eventlog.Event, repo string) (access, error) {
	if !d.org.IsBot(ev.Actor) {
		return d.repoAccess(ev, repo, orgdomain.Write)
	}
	a, err := d.repoAccess(ev, repo, orgdomain.Read)
	if err == nil && orgdomain.LevelRank(d.org.BotGrant(ev, repo, "actions")) < orgdomain.LevelRank("write") {
		err = fmt.Errorf("%w: %q needs actions at write on %s", eventlog.ErrNotAllowed, ev.Actor, repo)
	}
	return a, err
}

// workflowRun is the suite a workflow run of the repository is, by the run's ID.
func (rs *repoState) workflowRun(id int64) (*checkSuite, error) {
	cs := rs.checks()
	suite, ok := cs.workflowRuns[id]
	if !ok {
		return nil, fmt.Errorf("%w: workflow run %d in %s", eventlog.ErrReference, id, rs.fullName)
	}
	return cs.suite[suite], nil
}

// runOver says a workflow run has completed.
func (cs *checkState) runOver(s *checkSuite) bool {
	status, _ := s.state(cs.jobs(s))
	return status == CheckCompleted
}

func (p WorkflowRunCancelRequested) check(d *Domain, ev eventlog.Event) error {
	var a access
	var err error
	if byActions(ev) {
		a, err = d.actionsAccess(p.Repo)
	} else {
		a, err = d.actionsWriter(ev, p.Repo)
	}
	if err != nil {
		return err
	}
	s, err := a.rs.workflowRun(p.Run)
	if err != nil {
		return err
	}
	if byActions(ev) {
		if !s.theTwins(a.rs.fullName, ev.At, func(next eventlog.Payload) bool { return next == eventlog.Payload(p) }) {
			return fmt.Errorf("%w: GitHub Actions cancels workflow run %d once it is out of time, and it isn't", eventlog.ErrInvalid, p.Run)
		}
		return nil
	}
	if a.rs.check.runOver(s) {
		return fmt.Errorf("%w: %w: %d", eventlog.ErrInvalid, ErrWorkflowRunOver, p.Run)
	}
	return nil
}

// apply asks the run to stop. Asked again it changes nothing, unless the second asks
// harder: a job already told to stop has the time it had.
func (p WorkflowRunCancelRequested) apply(d *Domain, ev eventlog.Event) {
	rs := d.state(p.Repo)
	suite := rs.checks().workflowRuns[p.Run]
	s := rs.check.suite[suite]
	switch {
	case p.Force:
		s.stop = StopForced
	case s.stop == StopNone:
		s.stop = StopAsked
	}
	d.runChanged(rs, suite, ev.At)
}

func (p WorkflowRunDeleted) check(d *Domain, ev eventlog.Event) error {
	a, err := d.actionsWriter(ev, p.Repo)
	if err != nil {
		return err
	}
	s, err := a.rs.workflowRun(p.Run)
	if err != nil {
		return err
	}
	if !a.rs.check.runOver(s) && ev.At.Sub(s.created) <= WorkflowRunDeletable {
		return fmt.Errorf("%w: %w: %d", eventlog.ErrInvalid, ErrWorkflowRunYoung, p.Run)
	}
	return nil
}

func (p WorkflowRunDeleted) apply(d *Domain, ev eventlog.Event) {
	rs := d.state(p.Repo)
	cs := rs.checks()
	suite := cs.workflowRuns[p.Run]
	d.allLeave(rs, suite, ev.At)
	for _, id := range cs.suite[suite].runs {
		d.withdraw(id)
		delete(cs.names, nameKey{suite, cs.runs[id].name})
		delete(cs.runs, id)
	}
	maps.DeleteFunc(cs.artifacts, func(_ int64, a artifact) bool { return a.suite == suite })
	maps.DeleteFunc(cs.taken, func(a artifact, _ bool) bool { return a.suite == suite })
	delete(cs.suite, suite)
	delete(cs.workflowRuns, p.Run)
	d.forgetRun(rs, suite)
}

func (p WorkflowDisabled) check(d *Domain, ev eventlog.Event) error {
	return d.checkSwitch(ev, p.Repo, p.Path, true)
}

func (p WorkflowEnabled) check(d *Domain, ev eventlog.Event) error {
	return d.checkSwitch(ev, p.Repo, p.Path, false)
}

// checkSwitch checks turning a workflow off or on.
func (d *Domain) checkSwitch(ev eventlog.Event, repo, path string, off bool) error {
	a, err := d.actionsWriter(ev, repo)
	if err != nil {
		return err
	}
	wf := a.rs.checks().workflow(path)
	switch {
	case wf == nil && !d.hasWorkflowFile(a, path):
		return fmt.Errorf("%w: workflow %q in %s, whose default branch hasn't the file, and which no run has named", eventlog.ErrReference, path, repo)
	case wf == nil && a.info.Fork:
		return nil // what state it was in isn't known (A33), and what it is in then is
	case off == (wf != nil && wf.disabled):
		return fmt.Errorf("%w: %w: %s in %s", eventlog.ErrInvalid, ErrWorkflowAsIs, path, repo)
	}
	return nil
}

// hasWorkflowFile says the repository's default branch has a workflow file at a path, as
// the projection's workflow_files system finds them.
func (d *Domain) hasWorkflowFile(a access, path string) bool {
	tip, ok := d.git(a.rs).Tip(a.info.DefaultBranch)
	if !ok || !workflowPath.MatchString(path) {
		return false
	}
	_, there := tip.Files[path]
	mode := tip.ModeOf(path)
	return there && (mode == gitmodel.ModeFile || mode == gitmodel.ModeExec)
}

func (p WorkflowDisabled) apply(d *Domain, _ eventlog.Event) {
	d.state(p.Repo).checks().switchWorkflow(p.Path, true)
}

func (p WorkflowEnabled) apply(d *Domain, _ eventlog.Event) {
	d.state(p.Repo).checks().switchWorkflow(p.Path, false)
}

func (cs *checkState) switchWorkflow(path string, off bool) {
	if cs.workflow(path) == nil {
		cs.workflows[path] = &workflow{}
	}
	cs.workflows[path].disabled = off
}

// runningRun is a workflow run that isn't over.
type runningRun struct {
	rs    *repoState
	suite int64
}

// followRuns is what GitHub Actions does next of a workflow run by itself, in the order
// the runs were requested (Domain.Follow): it ends the queued jobs that are to stop, in
// the plan's order, then queues, skips or cancels those whose needs are over, and those whose
// turn has come (actions_concurrency.go).
func (d *Domain) followRuns(last eventlog.Event, skip eventlog.Skip) (eventlog.Draft, bool) {
	for _, r := range d.running {
		s := r.rs.check.suite[r.suite]
		if s.next == nil || !d.reportable(r.rs) {
			continue // nothing to do, or not now
		}
		next := eventlog.Draft{Actor: cmp.Or(s.nextBy, orgdomain.ActionsBot), Payload: s.next(r.rs.fullName)}
		if !skip(last.At, next) {
			return next, true
		}
	}
	return eventlog.Draft{}, false
}

// jobs are the jobs of a workflow run's latest attempt as its events left them, by their
// place in the plan. One that isn't run again and still has to be copied counts as if it
// had been.
func (cs *checkState) jobs(s *checkSuite) RunJobs {
	out := RunJobs{}
	for place, id := range s.jobs {
		r := cs.runs[id]
		out[place] = SuiteRun{Status: r.status, Conclusion: r.conclusion, Copied: r.copied || r.attempt < s.attempt, Unexpanded: r.unexpanded, Outputs: r.outputs, Ended: r.ended}
	}
	return out
}

// runChanged works out what comes next of the workflow run a suite is, and forgets it
// once it is over. Another App's suite is no run.
func (d *Domain) runChanged(rs *repoState, suite int64, at time.Time) {
	if !rs.check.suite[suite].isActions() {
		return
	}
	over := rs.check.runChanged(suite, at)
	d.tellRunners(rs, suite, at)
	if !over {
		return
	}
	d.over = append(d.over, runningRun{rs, suite})
	d.forgetRun(rs, suite)
	d.leaves(rs, GroupMember{Suite: suite}, rs.check.suite[suite].group.name(), at)
}

func (d *Domain) forgetRun(rs *repoState, suite int64) {
	d.running = slices.DeleteFunc(d.running, func(r runningRun) bool { return r.rs == rs && r.suite == suite })
}

// checkJobMade checks a job of a workflow run: the one the twin makes next, as
// it makes it. A log that has it is that log (docs/event-log.md); nobody else
// says which jobs a run has.
func (p CheckRunCreated) checkJobMade(rs *repoState) error {
	s := rs.checks().suite[p.CheckSuite]
	if s == nil || !s.isActions() {
		return fmt.Errorf("%w: GitHub Actions' check suite %d", eventlog.ErrReference, p.CheckSuite)
	}
	if p.Job < 1 || p.Job > len(s.plan) || p.Name != s.plan[p.Job-1].Name && p.Name != s.plan.unexpandedName(p.Job) {
		return fmt.Errorf("%w: job %d, %q, isn't in the plan of the workflow run", eventlog.ErrInvalid, p.Job, p.Name)
	}
	p.Repo = rs.fullName
	if s.next == nil || !reflect.DeepEqual(s.next(rs.fullName), eventlog.Payload(p)) {
		return fmt.Errorf("%w: GitHub Actions queues and skips a workflow run's jobs itself, and doesn't make %q so now", eventlog.ErrInvalid, p.Name)
	}
	return nil
}

// checkJobReport checks what a runner says of a job: that it started, and on
// which runner, its steps, and how it ended, once, and with which outputs; and that the
// twin can make the jobs its end brings on. The twin's own, which ends a job that is to stop or is out of
// time, looks like a report and isn't held to the last: what it could queue without labels was
// refused before (Plan.checkFollowing).
func (p CheckRunUpdated) checkJobReport(cs *checkState, run *checkRun, repo string, at time.Time) error {
	twins := p.isTwins(cs.suite[run.suite], repo, at)
	switch {
	case twins && p.Conclusion == "": // a pending job's turn has come
		return nil
	case !twins && (p.Status == CheckPending || p.Status == CheckWaiting || p.Concurrency != ""):
		return fmt.Errorf("%w: GitHub Actions says itself when a job is pending or waiting, and in which concurrency group", eventlog.ErrInvalid)
	case !twins && (run.status == CheckPending || run.status == CheckWaiting):
		return fmt.Errorf("%w: job %d is %s, and no runner gets it before its turn", eventlog.ErrInvalid, p.Run, run.status)
	}
	if err := p.checkReported(run); err != nil {
		return err
	}
	if env := cs.suite[run.suite].plan[run.job-1].Environment; p.EnvironmentURL != nil && (twins || env == nil || env.URLExpr == "") {
		return fmt.Errorf("%w: job %d has no environment whose url its runner works out", eventlog.ErrInvalid, p.Run)
	}
	if err := p.checkOutputs(cs, run); err != nil || p.Conclusion == "" {
		return err
	}
	s := cs.suite[run.suite]
	if twins {
		return nil
	}
	jobs := cs.jobs(s)
	jobs[run.job] = SuiteRun{Status: CheckCompleted, Conclusion: p.Conclusion, Outputs: p.outputsOf(run), Ended: lastToEnd}
	return s.plan.checkFollowing(jobs, s.stop)
}

// isTwins says the report is the one the twin itself makes now of a workflow run.
func (p CheckRunUpdated) isTwins(s *checkSuite, repo string, at time.Time) bool {
	p.Repo = repo
	return s.isActions() && s.theTwins(repo, at, func(next eventlog.Payload) bool { return reflect.DeepEqual(next, eventlog.Payload(p)) })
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

// WorkflowJob is the check run of a job of a workflow run's latest attempt, by the run's
// check suite and the job's name; ok is false until GitHub Actions has made it. The story
// builder asks it.
func (d *Domain) WorkflowJob(repo string, suite int64, name string) (id int64, ok bool) {
	rs := d.current(repo)
	if rs == nil || rs.check == nil || rs.check.suite[suite] == nil {
		return 0, false
	}
	for _, id := range rs.check.suite[suite].jobs {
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
