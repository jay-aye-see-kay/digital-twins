package prdomain

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// GitHub Actions (cards 146, 296, 308, 309 and 313, docs/actions.md). The twin plays GitHub's
// half and never a runner's: a workflow run is requested, with its jobs planned
// in it (WorkflowRunRequested), and the twin queues or skips each job as those it
// needs finish (RunNow.Next), as a check run in the run's suite made by GitHub
// Actions' bot. A runner, which is a story or a harness, reports the rest with
// CheckRunUpdated as that bot, through the seed or /__control/events: no API request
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
	return []eventlog.Payload{WorkflowRunRequested{}, WorkflowRunCancelRequested{}, WorkflowRunRerequested{}, WorkflowRunDeleted{}, WorkflowDisabled{}, WorkflowEnabled{}, WorkflowRunLogsDeleted{}, WorkflowArtifactDeleted{}, JobTokenIssued{}, WorkflowDispatched{}, RepositoryDispatched{}, WorkflowScheduleDue{}, WorkflowSchedulesLeftOut{}, WorkflowRunsDue{}, WorkflowRunsDismissed{}}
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

// Valid is what is wrong with the run itself, but for its jobs (ValidJobs).
func (p WorkflowRunRequested) Valid() error {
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
	return nil
}

// ValidJobs is what is wrong with the run's concurrency group and its plan.
func (p WorkflowRunRequested) ValidJobs() error {
	if err := p.Concurrency.check("the run"); err != nil {
		return err
	}
	return p.Jobs.check()
}

// StartedByAJob says that the run is told as GitHub Actions' own doing, which starts none but for
// the two dispatches ("events triggered by the GITHUB_TOKEN will not create a new workflow run").
func (p WorkflowRunRequested) StartedByAJob(actor string) error {
	if orgdomain.IsActions(actor) && !isDispatch(p.Event) && !p.OfNobody() {
		return Unmodelled("a workflow run triggered by GitHub Actions itself")
	}
	return nil
}

// OfNobody says that nobody does what starts the run as it starts (isOfNobody).
func (p WorkflowRunRequested) OfNobody() bool { return isOfNobody(p.Event) }

// isOfNobody says that nobody does what starts a run for the event as it starts, so that it
// doesn't matter what its actor, who did something once, may do now: "removing a user from an
// organization will not prevent scheduled workflows which had that user as their actor from
// running" (documented; of another run's end, believed).
func isOfNobody(event string) bool {
	return event == workflowfile.EventSchedule || event == "workflow_run"
}

// What the old domain still knows of a workflow run, as its jobs' check runs hold merges.

func (p WorkflowRunRequested) apply(d *Domain, ev eventlog.Event) {
	cs := d.state(p.Repo).checks()
	suite, run := ids.Child(ev.Seq, 1), ids.Child(ev.Seq, 2)
	cs.suite[suite] = &checkSuite{
		app: orgdomain.ActionsApp, sha: p.SHA, workflow: p.Path, event: p.Event, plan: p.Jobs, triggerActor: fold(ev.Actor), run: run, created: ev.At, attempt: 1, jobs: map[int]int64{},
	}
	cs.workflowRuns[run] = suite
}

func (p WorkflowRunCancelRequested) apply(d *Domain, _ eventlog.Event) {
	cs := d.state(p.Repo).checks()
	switch s := cs.suite[cs.workflowRuns[p.Run]]; {
	case p.Force:
		s.stop = StopForced
	case s.stop == StopNone:
		s.stop = StopAsked
	}
}

func (p WorkflowRunDeleted) apply(d *Domain, _ eventlog.Event) {
	cs := d.state(p.Repo).checks()
	suite := cs.workflowRuns[p.Run]
	for _, id := range cs.suite[suite].runs {
		delete(cs.names, nameKey{suite, cs.runs[id].name})
		delete(cs.runs, id)
	}
	delete(cs.suite, suite)
	delete(cs.workflowRuns, p.Run)
}

func (p WorkflowRunRerequested) apply(d *Domain, _ eventlog.Event) {
	cs := d.state(p.Repo).checks()
	s := cs.suite[cs.workflowRuns[p.Run]]
	place := 0
	if run := cs.runs[p.Job]; run != nil {
		place = run.job
	}
	again := s.plan.Rerun(cs.jobs(s), p.Failed, place)
	for _, place := range again {
		delete(s.jobs, place)
	}
	for _, id := range s.runs {
		if run := cs.runs[id]; run.maker != 0 && slices.Contains(again, run.maker) {
			run.replaced = true
		}
	}
	s.attempt, s.stop = s.attempt+1, StopNone
}

// jobs are the jobs of a workflow run's latest attempt as its events left them, by their
// place in the plan. One that isn't run again and still has to be copied counts as if it
// had been.
func (cs *checkState) jobs(s *checkSuite) RunJobs {
	out := RunJobs{}
	for place, id := range s.jobs {
		r := cs.runs[id]
		out[place] = SuiteRun{Status: r.status, Conclusion: r.conclusion, Copied: r.copied || r.attempt < s.attempt, Unexpanded: r.unexpanded}
	}
	return out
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
			return Unmodelled("step %d's status %q", s.Number, s.Status)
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
