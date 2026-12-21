package prdomain

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// GitHub Actions as a check source (card 146, docs/domain-checks.md
// "Causes"). The twin doesn't run workflows: a story or a harness says what
// Actions did, as GitHub Actions' bot (orgdomain.ActionsBot) through the
// seed or /_twin/events, which no API request can act as. A workflow run is
// a check suite of Actions' with a WorkflowRun, and each of its jobs a check
// run in that suite, with steps. Re-runs are refused by name. Every rule here is believed
// from GitHub's docs and pinned schema; none is captured yet (card 147).

// WorkflowRun is what a check suite of GitHub Actions' says of the workflow
// run it is: the workflow file and its name, the event that triggered it,
// its run number and attempt, and the title GitHub shows for it. The run's
// database ID is ids.Child(sequence, 2) of its event; the workflow's is
// ids.Child(sequence, 3) of the first event that names its path.
type WorkflowRun struct {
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
	// RunNumber counts the workflow's runs in the repository; a first
	// attempt's is greater than every earlier run's of the workflow (believed:
	// it counts up from 1, and a story replaying real runs may skip numbers).
	RunNumber int `json:"run_number"`
	// RunAttempt is 1: a re-run's later attempts are refused
	// (ErrCheckUnmodelled) until card 147 records whether GitHub makes each
	// attempt a check suite of its own.
	RunAttempt int `json:"run_attempt"`
	// DisplayTitle is the title GitHub shows for the run: the workflow's
	// run-name if it has one, else the pull request's title or the head
	// commit's subject (believed; DefaultDisplayTitle).
	DisplayTitle string `json:"display_title"`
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

// checkWorkflowRun checks an Actions suite's workflow run against the
// repository's workflows.
func (cs *checkState) checkWorkflowRun(w *WorkflowRun) error {
	switch {
	case !workflowPath.MatchString(w.Path):
		return fmt.Errorf("%w: workflow path %q is not a file in .github/workflows", eventlog.ErrInvalid, w.Path)
	case w.Name == "":
		return fmt.Errorf("%w: a workflow run needs its workflow's name", eventlog.ErrInvalid)
	case !eventName.MatchString(w.Event):
		return fmt.Errorf("%w: workflow run event %q", eventlog.ErrInvalid, w.Event)
	case w.DisplayTitle == "":
		return fmt.Errorf("%w: a workflow run needs a display title", eventlog.ErrInvalid)
	case w.RunNumber < 1 || w.RunAttempt < 1:
		return fmt.Errorf("%w: run number %d, attempt %d", eventlog.ErrInvalid, w.RunNumber, w.RunAttempt)
	}
	wf := cs.workflow(w.Path)
	if wf != nil && wf.name != w.Name {
		return unmodelled("workflow %s renamed from %q to %q", w.Path, wf.name, w.Name)
	}
	if w.RunAttempt != 1 {
		// A re-run: whether GitHub makes it a check suite of its own or
		// runs it in the run's suite, and so what the rollup and
		// CheckSuite.workflowRun show, isn't known (card 147 captures it).
		return unmodelled("attempt %d of run %d of %s: re-runs are not modelled", w.RunAttempt, w.RunNumber, w.Path)
	}
	if wf != nil && w.RunNumber <= wf.maxRun {
		return fmt.Errorf("%w: run number %d of %s, which has run %d", eventlog.ErrInvalid, w.RunNumber, w.Path, wf.maxRun)
	}
	return nil
}

// addWorkflowRun records an Actions suite's run.
func (cs *checkState) addWorkflowRun(w *WorkflowRun) {
	wf := cs.workflow(w.Path)
	if wf == nil {
		wf = &workflow{name: w.Name}
		cs.workflows[w.Path] = wf
	}
	wf.maxRun = w.RunNumber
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

// checkActionsSuite checks the check suite a GitHub Actions job names: an
// Actions suite of the repository, for the job's commit.
func (cs *checkState) checkActionsSuite(suite int64, sha string) error {
	s := cs.suite[suite]
	if s == nil || s.app != orgdomain.ActionsApp {
		return fmt.Errorf("%w: GitHub Actions' check suite %d", eventlog.ErrReference, suite)
	}
	if s.sha != sha {
		return fmt.Errorf("%w: check suite %d is for %s, not %s", eventlog.ErrInvalid, suite, s.sha, sha)
	}
	return nil
}

// isActionsSuite reports whether a suite is GitHub Actions'.
func (s *checkSuite) isActions() bool { return s.app == orgdomain.ActionsApp }

// refuseActionsRerequest refuses rerequesting GitHub Actions' suite or job:
// on GitHub that re-runs the workflow as a new attempt, which the twin
// doesn't model yet (believed; WorkflowRun.RunAttempt).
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
	rs := d.current(repo)
	if rs == nil {
		return "", false
	}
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

// NextRunNumber is the run number a new run of a workflow takes: one more
// than its last run's, from 1 (believed). The story builder asks it.
func (d *Domain) NextRunNumber(repo, path string) int {
	rs := d.current(repo)
	if rs == nil || rs.check == nil || rs.check.workflow(path) == nil {
		return 1
	}
	return rs.check.workflow(path).maxRun + 1
}
