package prdomain

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// Check runs (card 140, docs/domain-checks.md): an App creates a run on a
// commit, which joins that App's check suite for the commit (made by the
// first run, implicitly), and updates it as it queues, starts and completes.
// Every rule here is believed from GitHub's pinned descriptions and docs: no
// capture has a check run yet (card 147).

// Event types of check runs.
const (
	// TypeCheckRunCreated is an App creating a check run
	// (POST /repos/{owner}/{repo}/check-runs).
	TypeCheckRunCreated eventlog.Type = "check_run_created"
	// TypeCheckRunUpdated is the App that made a run updating it
	// (PATCH /repos/{owner}/{repo}/check-runs/{check_run_id}).
	TypeCheckRunUpdated eventlog.Type = "check_run_updated"
	// TypeCheckRunActionRequested is someone pressing a button a completed run
	// offers (CheckAction), on github.com: no API does it.
	TypeCheckRunActionRequested eventlog.Type = "check_run_action_requested"
)

func checkPayloads() []eventlog.Payload {
	return []eventlog.Payload{CheckRunCreated{}, CheckRunUpdated{}, CheckRunActionRequested{}}
}

// CheckStatus is a check run's status.
type CheckStatus string

// A check run's statuses. Waiting, requested and pending are GitHub Actions'
// own ("Only GitHub Actions can set a status of waiting, pending, or
// requested"): an event with one is refused (ErrCheckUnmodelled), even
// GitHub Actions' (card 146).
const (
	CheckQueued     CheckStatus = "queued"
	CheckInProgress CheckStatus = "in_progress"
	CheckCompleted  CheckStatus = "completed"
	CheckWaiting    CheckStatus = "waiting"
	CheckRequested  CheckStatus = "requested"
	CheckPending    CheckStatus = "pending"
)

// CheckConclusion is a completed check run's conclusion.
type CheckConclusion string

// A check run's conclusions. Stale is GitHub's alone ("You cannot change a
// check run conclusion to stale, only GitHub can set this"): the projection
// shows it for a run left incomplete (CheckRunStaleAfter). Startup failure
// is Actions' and never accepted in an event; it is here for the readers.
const (
	ConclusionActionRequired CheckConclusion = "action_required"
	ConclusionCancelled      CheckConclusion = "cancelled"
	ConclusionFailure        CheckConclusion = "failure"
	ConclusionNeutral        CheckConclusion = "neutral"
	ConclusionSuccess        CheckConclusion = "success"
	ConclusionSkipped        CheckConclusion = "skipped"
	ConclusionStale          CheckConclusion = "stale"
	ConclusionTimedOut       CheckConclusion = "timed_out"
	ConclusionStartupFailure CheckConclusion = "startup_failure"
)

// AnnotationLevel is a check run annotation's level.
type AnnotationLevel string

// The levels an annotation may have.
const (
	AnnotationNotice  AnnotationLevel = "notice"
	AnnotationWarning AnnotationLevel = "warning"
	AnnotationFailure AnnotationLevel = "failure"
)

// The documented limits of a check run's request (the create and update
// bodies' descriptions).
const (
	// MaxAnnotationsPerRequest is how many annotations one create or update
	// may add ("a maximum of 50 per API request").
	MaxAnnotationsPerRequest = 50
	// MaxRunsPerName is how many runs of one name a suite may have. GitHub
	// deletes the oldest beyond it (believed, docs/domain-checks.md "Not
	// modelled"); the twin refuses the next one instead (ErrCheckUnmodelled).
	MaxRunsPerName = 1000
	// MaxOutputText is the most characters an output's summary or text may
	// have.
	MaxOutputText = 65535
	// MaxActions is how many requested actions a run may have.
	MaxActions = 3
	// maxActionLabel, maxActionDescription and maxActionIdentifier are a
	// requested action's fields' limits, in characters.
	maxActionLabel       = 20
	maxActionDescription = 40
	maxActionIdentifier  = 20
	// maxAnnotationText is an annotation's message's and raw details' limit
	// ("The maximum size is 64 KB"), in bytes, and maxAnnotationTitle its
	// title's ("255 characters").
	maxAnnotationText  = 64 * 1024
	maxAnnotationTitle = 255
)

// CheckRunStaleAfter is how long a check run may stay incomplete: one not
// completed this long after it was made reads completed with the conclusion
// stale (GitHub's docs: "GitHub automatically changes incomplete check runs
// to stale after 14 days"). A visibility rule the projection applies at read
// time, on the simulated clock.
const CheckRunStaleAfter = 14 * 24 * time.Hour

var (
	// ErrCheckNeedsApp is a check run written by something other than an
	// App's bot: a user's token (GitHub: 403 "You must authenticate via a
	// GitHub App", believed wording). It wraps eventlog.ErrNotAllowed.
	ErrCheckNeedsApp = fmt.Errorf("%w: only a GitHub App may write check runs", eventlog.ErrNotAllowed)
	// ErrCheckPermission is an App's bot whose installation doesn't give it
	// checks at write on the repository (GitHub: 403 "Resource not
	// accessible by integration"). It wraps eventlog.ErrNotAllowed.
	ErrCheckPermission = fmt.Errorf("%w: no checks write permission", eventlog.ErrNotAllowed)
	// ErrCheckRunApp is an update of a run another App made (believed: a
	// 404, as for a run that doesn't exist). It wraps eventlog.ErrReference.
	ErrCheckRunApp = fmt.Errorf("%w: the check run is another App's", eventlog.ErrReference)
	// ErrCheckIncomplete is a run completed (its status, or a completed_at)
	// with no conclusion ("Required if you provide completed_at or a status
	// of completed"). It wraps eventlog.ErrInvalid.
	ErrCheckIncomplete = fmt.Errorf("%w: a completed check run needs a conclusion", eventlog.ErrInvalid)
	// ErrCheckConclusionStale is a conclusion of stale, which only GitHub
	// sets. It wraps eventlog.ErrInvalid.
	ErrCheckConclusionStale = fmt.Errorf("%w: only GitHub sets a check run's conclusion to stale", eventlog.ErrInvalid)
	// ErrCheckTooManyAnnotations is more than MaxAnnotationsPerRequest in
	// one event. It wraps eventlog.ErrInvalid.
	ErrCheckTooManyAnnotations = fmt.Errorf("%w: more than %d annotations in one request", eventlog.ErrInvalid, MaxAnnotationsPerRequest)
	// ErrCheckNoAction is a button pressed that isn't there: the run has no
	// action with the identifier, or hasn't completed ("The button appears after
	// the check run completes"). It wraps eventlog.ErrInvalid.
	ErrCheckNoAction = fmt.Errorf("%w: the check run shows no such action", eventlog.ErrInvalid)
	// ErrCheckUnmodelled is a check run write whose answer no capture or
	// document settles, refused by name rather than guessed: an Actions-only
	// status, a suite's 1001st run of a name, reopening a completed run,
	// updating a stale one, and annotations outside the documented shape. It
	// is wrapped with eventlog.ErrInvalid.
	ErrCheckUnmodelled = errors.New("check run write not modelled")
)

// CheckAnnotation is one annotation on a check run's output: a level and a
// message on lines of a file.
type CheckAnnotation struct {
	Path        string          `json:"path"`
	StartLine   int             `json:"start_line"`
	EndLine     int             `json:"end_line"`
	StartColumn *int            `json:"start_column,omitempty"`
	EndColumn   *int            `json:"end_column,omitempty"`
	Level       AnnotationLevel `json:"annotation_level"`
	Message     string          `json:"message"`
	Title       *string         `json:"title,omitempty"`
	RawDetails  *string         `json:"raw_details,omitempty"`
}

// CheckImage is an image on a check run's output. Nothing reads it yet: the
// REST check run shows no images (kept for the web UI and webhooks).
type CheckImage struct {
	Alt      string  `json:"alt"`
	ImageURL string  `json:"image_url"`
	Caption  *string `json:"caption,omitempty"`
}

// CheckOutput is what a create or update says of a run's output. A create
// needs Title and Summary; an update needs Summary, and its Title or Text
// left nil keeps the run's (believed). Annotations and Images are appended
// to the run's, never replaced (the docs: "annotations are appended to the
// list of annotations that already exist").
type CheckOutput struct {
	Title       *string           `json:"title,omitempty"`
	Summary     *string           `json:"summary"` // required, but the in-progress OpenAPI example sends ""
	Text        *string           `json:"text,omitempty"`
	Annotations []CheckAnnotation `json:"annotations,omitempty"`
	Images      []CheckImage      `json:"images,omitempty"`
}

// CheckAction is a requested action: a button the App offers, on github.com
// alone. No API reads a run's actions back; CheckRunActionRequested presses one.
type CheckAction struct {
	Label       string `json:"label"`
	Description string `json:"description"`
	Identifier  string `json:"identifier"`
}

// CheckRunCreated is an App creating a check run on a commit of a
// repository. The run joins the App's check suite for the commit, which the
// first run makes (docs/domain-checks.md). Status "" is queued, the body's
// default; a conclusion makes the run completed whatever Status says ("
// Providing conclusion will automatically set the status parameter to
// completed"). The run's database ID is the event's sequence, and a suite it
// makes is ids.Child(sequence, 1).
type CheckRunCreated struct {
	Repo        string          `json:"repo"`
	HeadSHA     string          `json:"head_sha"`
	Name        string          `json:"name"`
	Status      CheckStatus     `json:"status,omitempty"`
	Conclusion  CheckConclusion `json:"conclusion,omitempty"`
	StartedAt   *time.Time      `json:"started_at,omitempty"`
	CompletedAt *time.Time      `json:"completed_at,omitempty"`
	DetailsURL  *string         `json:"details_url,omitempty"`
	ExternalID  *string         `json:"external_id,omitempty"`
	Output      *CheckOutput    `json:"output,omitempty"`
	Actions     []CheckAction   `json:"actions,omitempty"`
	// CheckSuite is the workflow run's (an Actions suite) that a GitHub
	// Actions job is in, and 0 for another App's run, which joins its App's
	// one suite for the commit. The twin makes the jobs (Domain.Follow).
	CheckSuite int64 `json:"check_suite_id,omitempty"`
	// Job is a GitHub Actions job's place in its run's plan, from 1.
	Job int `json:"job,omitempty"`
	// CopyOf is the check run, of the last attempt, that a job not run again is copied from
	// into a new one: it has a new ID, and that one's times, runner, steps and output.
	CopyOf int64 `json:"copy_of,omitempty"`
	// Concurrency is the group that a GitHub Actions job comes into with this, "" for none:
	// it is pending if the group is taken.
	Concurrency string `json:"concurrency,omitempty"`
}

// EventType implements eventlog.Payload.
func (CheckRunCreated) EventType() eventlog.Type { return TypeCheckRunCreated }

// CheckRunUpdated is the App that made a check run changing it. A field left
// nil (or "") is not given and keeps the run's value; Output's annotations
// and images are appended; Actions, when given, replace the run's.
type CheckRunUpdated struct {
	Repo        string          `json:"repo"`
	Run         int64           `json:"run"`
	Name        *string         `json:"name,omitempty"`
	Status      CheckStatus     `json:"status,omitempty"`
	Conclusion  CheckConclusion `json:"conclusion,omitempty"`
	StartedAt   *time.Time      `json:"started_at,omitempty"`
	CompletedAt *time.Time      `json:"completed_at,omitempty"`
	DetailsURL  *string         `json:"details_url,omitempty"`
	ExternalID  *string         `json:"external_id,omitempty"`
	Output      *CheckOutput    `json:"output,omitempty"`
	Actions     []CheckAction   `json:"actions,omitempty"`
	// Steps, when given, replace a GitHub Actions job's steps with the
	// job's steps as they are now.
	Steps []CheckStep `json:"steps,omitempty"`
	// Runner is the runner a GitHub Actions job is on, in the report that
	// starts it.
	Runner *JobRunner `json:"runner,omitempty"`
	// Log is what a GitHub Actions job wrote so far, all of it, for a runner that doesn't
	// say which step wrote what (events_actions_log.go).
	Log *blob.Content `json:"log,omitempty"`
	// Outputs are what a GitHub Actions job set for the jobs that need it, in the report
	// that ends it: {} says that it set none, and left out that nobody told, which is
	// refused if the if: of one reads them (docs/actions.md#outputs-of-a-job).
	Outputs map[string]string `json:"outputs,omitzero"`
	// Concurrency is the group that a GitHub Actions job which waited for something else
	// comes into with this, "" for none (CheckRunCreated). Only the twin says it.
	Concurrency string `json:"concurrency,omitempty"`
	// Artifacts are what a GitHub Actions job left since its last report
	// (events_actions_artifact.go): these are added to what it left before.
	Artifacts []JobArtifact `json:"artifacts,omitempty"`
	// EnvironmentURL is what the url of a GitHub Actions job's environment came to, where
	// the file's is an expression: its runner says so, by the report that ends the job at
	// the latest, and the job's deployment statuses have it from then on
	// (actions_environment.go).
	EnvironmentURL *string `json:"environment_url,omitempty"`
}

// EventType implements eventlog.Payload.
func (CheckRunUpdated) EventType() eventlog.Type { return TypeCheckRunUpdated }

// CheckRunActionRequested is a user with write pressing a button of a completed
// check run, by the identifier its App gave it. It changes nothing: the App is
// told by its webhook (docs/webhooks.md#events), and what it does then is its
// own.
type CheckRunActionRequested struct {
	Repo       string `json:"repo"`
	Run        int64  `json:"run"`
	Identifier string `json:"identifier"`
}

// EventType implements eventlog.Payload.
func (CheckRunActionRequested) EventType() eventlog.Type { return TypeCheckRunActionRequested }

// checkRun is what the domain knows of a check run, for its rules.
type checkRun struct {
	app        string // the App's slug, case-folded
	suite      int64
	name       string
	status     CheckStatus
	conclusion CheckConclusion
	created    time.Time
	actions    []CheckAction
	// A GitHub Actions job's place in its run's plan, when a runner took it, and when it
	// was told to stop, by a cancelled run or by a failure in its matrix.
	job               int
	started, stopping time.Time
	// maker is the place of the job that made this check run with its token, 0 for a job
	// itself and for another App's, and replaced that its run runs that job again.
	maker    int
	replaced bool
	// queued is when it was, after it was pending perhaps. entered is that it came into its
	// concurrency group, and superseded that another there is to end it.
	queued              time.Time
	entered, superseded bool
	logs                jobLogs
	// The attempt of its run it is of, and what SuiteRun has of it.
	attempt            int
	copied, unexpanded bool
	outputs            map[string]string
	ended              int64
	// deployment is the deployment of a job that deploys to an environment, 0 until it is
	// made, and deployed the state of the last status the twin gave it (actions_environment.go).
	deployment int64
	deployed   DeploymentStatusState
	// gate is what a job that waits for its environment waits for, nil for any other.
	gate *jobGate
	// gated says its deployment was made for an environment that had a protection: it has
	// a status as the job waits and is let go, and all of them are shown.
	gated bool
	// environmentURL is what its runner said its environment's url came to, "" for nothing.
	environmentURL string
}

// suiteKey is an App's suite for a commit: one per App per head SHA.
type suiteKey struct{ app, sha string }

// nameKey is a suite's runs of one name, for MaxRunsPerName.
type nameKey struct {
	suite int64
	name  string
}

// checkState is a repository's check runs and suites, made on first use.
type checkState struct {
	// of is the repository they are of, whose environments hold its jobs.
	of     *repoState
	runs   map[int64]*checkRun
	suites map[suiteKey]int64
	names  map[nameKey]int
	// suite is each suite by ID (card 141), and prefs the Apps whose
	// auto-trigger preference was set, by App ID.
	suite map[int64]*checkSuite
	prefs map[int64]bool
	// workflows are GitHub Actions' workflows (card 146), by path.
	workflows map[string]*workflow
	// started are the workflow runs that the twin started itself, deleted ones too, by the
	// run's ID.
	started map[runKey]int64
	// workflowRuns are the suites workflow runs are, by the run's ID.
	workflowRuns map[int64]int64
	// groups are the concurrency groups that something is in, by their names, case-folded:
	// what came first holds it (actions_concurrency.go).
	groups map[string][]GroupMember
	// artifacts are those that workflow runs' jobs left, by ID, and taken the names they have:
	// one is of one artifact.
	artifacts map[int64]artifact
	taken     map[artifact]bool
}

func (rs *repoState) checks() *checkState {
	if rs.check == nil {
		rs.check = &checkState{
			of:   rs,
			runs: map[int64]*checkRun{}, suites: map[suiteKey]int64{}, names: map[nameKey]int{},
			suite: map[int64]*checkSuite{}, prefs: map[int64]bool{}, workflowRuns: map[int64]int64{}, started: map[runKey]int64{}, groups: map[string][]GroupMember{}, artifacts: map[int64]artifact{}, taken: map[artifact]bool{},
		}
	}
	return rs.check
}

// appSlug is the App whose bot login is, case-folded.
func appSlug(login string) string { return fold(strings.TrimSuffix(login, orgdomain.BotSuffix)) }

// checkAccess is who may write a check run (believed from the operations'
// descriptions): an App's bot, through an installation that gives it checks
// at write on the repository. A user is refused before anything else
// (ErrCheckNeedsApp), so the answer says nothing of the repository.
func (d *Domain) checkAccess(ev eventlog.Event, repo string) (access, error) {
	if !d.org.ActorExists(ev.Actor) {
		return access{}, fmt.Errorf("%w: actor %q", eventlog.ErrReference, ev.Actor)
	}
	if byActions(ev) {
		return d.actionsAccess(repo)
	}
	if !d.org.IsBot(ev.Actor) {
		return access{}, fmt.Errorf("%w: %q is not an App", ErrCheckNeedsApp, ev.Actor)
	}
	a, err := d.repoAccess(ev, repo, orgdomain.Read)
	if err != nil {
		return access{}, err
	}
	if orgdomain.LevelRank(d.org.BotGrant(ev, repo, "checks")) < orgdomain.LevelRank("write") {
		return access{}, fmt.Errorf("%w: %q on %s", ErrCheckPermission, ev.Actor, repo)
	}
	return a, nil
}

func unmodelled(format string, args ...any) error {
	return fmt.Errorf("%w: %w: %s", eventlog.ErrInvalid, ErrCheckUnmodelled, fmt.Sprintf(format, args...))
}

// checkStatusGiven checks a status a create or update names ("" for none), by GitHub Actions
// or another App.
func checkStatusGiven(s CheckStatus, actions bool) error {
	switch s {
	case "", CheckQueued, CheckInProgress, CheckCompleted:
		return nil
	case CheckWaiting, CheckRequested, CheckPending:
		// Actions' own: a job waiting for its environment (actions_environment.go) or for
		// its turn (actions_concurrency.go), which the twin alone says.
		if (s == CheckPending || s == CheckWaiting) && actions {
			return nil // which checkJobReport holds to the twin's own
		}
		return unmodelled("status %q is GitHub Actions' own", s)
	default:
		return fmt.Errorf("%w: check run status %q", eventlog.ErrInvalid, s)
	}
}

// checkConclusionGiven checks a conclusion a create or update names.
func checkConclusionGiven(c CheckConclusion) error {
	switch c {
	case "", ConclusionActionRequired, ConclusionCancelled, ConclusionFailure, ConclusionNeutral,
		ConclusionSuccess, ConclusionSkipped, ConclusionTimedOut:
		return nil
	case ConclusionStale:
		return ErrCheckConclusionStale
	case ConclusionStartupFailure:
		return fmt.Errorf("%w: conclusion %q is GitHub Actions' own", eventlog.ErrInvalid, c)
	default:
		return fmt.Errorf("%w: check run conclusion %q", eventlog.ErrInvalid, c)
	}
}

// checkTimes checks the times a create or update gives.
func checkTimes(started, completed *time.Time) error {
	if err := requireWholeSecond(started, "started_at"); err != nil {
		return err
	}
	return requireWholeSecond(completed, "completed_at")
}

// checkOutput checks an output; create says whether it is a create's, which
// needs a title.
func checkOutput(o *CheckOutput, create bool) error {
	if o == nil {
		return nil
	}
	if create && o.Title == nil {
		return fmt.Errorf("%w: a check run's output needs a title", eventlog.ErrInvalid)
	}
	if o.Summary == nil {
		return fmt.Errorf("%w: a check run's output needs a summary", eventlog.ErrInvalid)
	}
	if utf8.RuneCountInString(*o.Summary) > MaxOutputText || (o.Text != nil && utf8.RuneCountInString(*o.Text) > MaxOutputText) {
		return fmt.Errorf("%w: an output's summary and text have at most %d characters", eventlog.ErrInvalid, MaxOutputText)
	}
	if len(o.Annotations) > MaxAnnotationsPerRequest {
		return fmt.Errorf("%w: %d", ErrCheckTooManyAnnotations, len(o.Annotations))
	}
	for i, a := range o.Annotations {
		if err := checkAnnotation(a); err != nil {
			return fmt.Errorf("annotation %d: %w", i, err)
		}
	}
	for i, im := range o.Images {
		if im.Alt == "" || im.ImageURL == "" {
			return fmt.Errorf("%w: image %d needs alt and image_url", eventlog.ErrInvalid, i)
		}
	}
	return nil
}

// checkAnnotation checks one annotation: the documented required fields and
// level are invalid without them; a shape the docs only advise against
// (columns across lines) or don't describe (lines out of order, over-long
// text) is refused as unmodelled.
func checkAnnotation(a CheckAnnotation) error {
	if a.Path == "" || a.Message == "" {
		return fmt.Errorf("%w: an annotation needs a path and a message", eventlog.ErrInvalid)
	}
	switch a.Level {
	case AnnotationNotice, AnnotationWarning, AnnotationFailure:
	default:
		return fmt.Errorf("%w: annotation level %q", eventlog.ErrInvalid, a.Level)
	}
	switch {
	case a.StartLine < 1 || a.EndLine < a.StartLine:
		return unmodelled("annotation lines %d to %d", a.StartLine, a.EndLine)
	case (a.StartColumn != nil || a.EndColumn != nil) && a.StartLine != a.EndLine:
		return unmodelled("annotation columns across lines %d to %d", a.StartLine, a.EndLine)
	case a.StartColumn != nil && *a.StartColumn < 1, a.EndColumn != nil && *a.EndColumn < 1,
		a.StartColumn != nil && a.EndColumn != nil && *a.EndColumn < *a.StartColumn:
		return unmodelled("annotation columns out of range")
	case len(a.Message) > maxAnnotationText, a.RawDetails != nil && len(*a.RawDetails) > maxAnnotationText,
		a.Title != nil && utf8.RuneCountInString(*a.Title) > maxAnnotationTitle:
		return unmodelled("an annotation beyond the documented sizes")
	}
	return nil
}

// checkActions checks requested actions against the documented limits.
func checkActions(as []CheckAction) error {
	if len(as) > MaxActions {
		return fmt.Errorf("%w: at most %d actions", eventlog.ErrInvalid, MaxActions)
	}
	for _, a := range as {
		if a.Label == "" || a.Description == "" || a.Identifier == "" ||
			utf8.RuneCountInString(a.Label) > maxActionLabel || utf8.RuneCountInString(a.Description) > maxActionDescription ||
			utf8.RuneCountInString(a.Identifier) > maxActionIdentifier {
			return fmt.Errorf("%w: an action needs a label (at most %d characters), a description (%d) and an identifier (%d)",
				eventlog.ErrInvalid, maxActionLabel, maxActionDescription, maxActionIdentifier)
		}
	}
	return nil
}

// checkRequest checks what a create and an update share: the status,
// conclusion, times, output and actions given.
func checkRequest(status CheckStatus, conclusion CheckConclusion, started, completed *time.Time, out *CheckOutput, actions []CheckAction, create, byActions bool) error {
	if err := checkStatusGiven(status, byActions); err != nil {
		return err
	}
	if err := checkConclusionGiven(conclusion); err != nil {
		return err
	}
	if err := checkTimes(started, completed); err != nil {
		return err
	}
	if err := checkOutput(out, create); err != nil {
		return err
	}
	return checkActions(actions)
}

func (p CheckRunCreated) check(d *Domain, ev eventlog.Event) error {
	a, err := d.checkAccess(ev, p.Repo)
	if err != nil {
		return err
	}
	if p.Name == "" {
		return fmt.Errorf("%w: a check run needs a name", eventlog.ErrInvalid)
	}
	if err := checkRequest(p.Status, p.Conclusion, p.StartedAt, p.CompletedAt, p.Output, p.Actions, true, byActions(ev)); err != nil {
		return err
	}
	if p.Conclusion == "" && (p.Status == CheckCompleted || p.CompletedAt != nil) {
		return ErrCheckIncomplete
	}
	if _, ok := d.git(a.rs).Commit(p.HeadSHA); !ok {
		return fmt.Errorf("%w: commit %s in %s", eventlog.ErrReference, p.HeadSHA, p.Repo)
	}
	if byActions(ev) {
		return p.checkJobMade(a.rs)
	}
	if p.CheckSuite != 0 || p.Job != 0 || p.CopyOf != 0 || p.Concurrency != "" {
		return fmt.Errorf("%w: only GitHub Actions names a check run's suite and job", eventlog.ErrInvalid)
	}
	cs := a.rs.checks()
	suite, ok := cs.suites[suiteKey{appSlug(ev.Actor), p.HeadSHA}]
	if ev.Job != 0 {
		if suite, ok = cs.suiteOfJob(ev.Job, p.HeadSHA); !ok {
			return unmodelled("a check run by a job's token on another commit than its run's, %s: which suite GitHub puts it in isn't known (A53)", p.HeadSHA)
		}
	}
	if ok && cs.names[nameKey{suite, p.Name}] >= MaxRunsPerName {
		return unmodelled("the suite already has %d runs named %q", MaxRunsPerName, p.Name)
	}
	return nil
}

func (p CheckRunCreated) apply(d *Domain, ev eventlog.Event) {
	cs := d.state(p.Repo).checks()
	k := suiteKey{appSlug(ev.Actor), p.HeadSHA}
	suite, ok := cs.suites[k]
	switch {
	case ev.Job != 0:
		suite, _ = cs.suiteOfJob(ev.Job, p.HeadSHA)
	case p.CheckSuite != 0:
		suite = p.CheckSuite
	case !ok:
		suite = cs.addSuite(k, ids.Child(ev.Seq, 1), ev.Actor)
	}
	status := p.Status
	if p.Conclusion != "" {
		status = CheckCompleted
	} else if status == "" {
		status = CheckQueued
	}
	run := &checkRun{
		app: k.app, suite: suite, name: p.Name, status: status,
		conclusion: p.Conclusion, created: ev.At, queued: ev.At, actions: p.Actions, job: p.Job,
	}
	if maker := cs.runs[ev.Job]; maker != nil {
		run.maker = maker.job
	}
	if status == CheckWaiting {
		run.gate = &jobGate{since: ev.At}
	}
	cs.runs[ev.Seq] = run
	cs.names[nameKey{suite, p.Name}]++
	s := cs.suite[suite]
	if p.Job != 0 {
		run.attempt = s.attempt
		if p.Conclusion != "" {
			run.unexpanded = s.plan.Unexpanded(cs.jobs(s), p.Job)
			run.outputs, run.ended = map[string]string{}, ev.Seq
		}
		if p.CopyOf != 0 {
			of := cs.runs[p.CopyOf]
			run.copied, run.unexpanded, run.logs, run.outputs, run.ended = true, of.unexpanded, of.logs, of.outputs, of.ended
		}
		s.jobs[p.Job] = ev.Seq
	}
	s.runs = append(s.runs, ev.Seq)
	s.rerequested = false
	d.jobComes(d.state(p.Repo), ev.Seq, p.Concurrency, ev.At)
	d.runChanged(d.state(p.Repo), suite, ev.At)
}

func (p CheckRunUpdated) check(d *Domain, ev eventlog.Event) error {
	a, err := d.checkAccess(ev, p.Repo)
	if err != nil {
		return err
	}
	run := a.rs.checks().runs[p.Run]
	if run == nil {
		return fmt.Errorf("%w: check run %d in %s", eventlog.ErrReference, p.Run, p.Repo)
	}
	if run.app != appSlug(ev.Actor) {
		return fmt.Errorf("%w: run %d", ErrCheckRunApp, p.Run)
	}
	if p.Name != nil && *p.Name == "" {
		return fmt.Errorf("%w: a check run needs a name", eventlog.ErrInvalid)
	}
	if err := checkRequest(p.Status, p.Conclusion, p.StartedAt, p.CompletedAt, p.Output, p.Actions, false, byActions(ev)); err != nil {
		return err
	}
	if err := checkSteps(ev.Actor, p.Steps); err != nil {
		return err
	}
	if (run.job == 0) != (ev.Job != 0) && orgdomain.IsActions(ev.Actor) {
		if run.job == 0 {
			return fmt.Errorf("%w: check run %d is no job, so no runner reports on it: the token that made it does", eventlog.ErrInvalid, p.Run)
		}
		return unmodelled("a job's token changing check run %d, which is a job's (A53)", p.Run)
	}
	if byActions(ev) {
		if err := p.checkJobReport(a.rs.checks(), run, a.rs.fullName, ev.At); err != nil {
			return err
		}
	} else if p.Runner != nil || p.Outputs != nil || len(p.Steps) > 0 || len(p.Artifacts) > 0 || p.Concurrency != "" {
		return fmt.Errorf("%w: only GitHub Actions' jobs have a runner, outputs and artifacts", eventlog.ErrInvalid)
	}
	if err := p.checkLogs(d, ev.Actor, run, p.isTwins(a.rs.checks().suite[run.suite], a.rs.fullName, ev.At)); err != nil {
		return err
	}
	if err := p.checkArtifacts(d, a.rs.checks(), run); err != nil {
		return err
	}
	completed := run.status == CheckCompleted
	if !completed && run.staleAt(ev.At) {
		return unmodelled("run %d went stale at %s", p.Run, run.created.Add(CheckRunStaleAfter).Format(time.RFC3339))
	}
	if p.Conclusion == "" {
		switch {
		case completed && (p.Status == CheckQueued || p.Status == CheckInProgress):
			return unmodelled("reopening completed run %d", p.Run)
		case !completed && (p.Status == CheckCompleted || p.CompletedAt != nil):
			return ErrCheckIncomplete
		}
	}
	if p.Name != nil && *p.Name != run.name && a.rs.checks().names[nameKey{run.suite, *p.Name}] >= MaxRunsPerName {
		return unmodelled("the suite already has %d runs named %q", MaxRunsPerName, *p.Name)
	}
	return nil
}

func (p CheckRunUpdated) apply(d *Domain, ev eventlog.Event) {
	cs := d.state(p.Repo).checks()
	run := cs.runs[p.Run]
	if p.Name != nil && *p.Name != run.name {
		cs.names[nameKey{run.suite, run.name}]--
		run.name = *p.Name
		cs.names[nameKey{run.suite, run.name}]++
	}
	if p.EnvironmentURL != nil {
		run.environmentURL = *p.EnvironmentURL
	}
	switch {
	case p.Conclusion != "" && run.job != 0:
		run.ended, run.outputs = ev.Seq, p.outputsOf(run)
		d.org.EndJobToken(p.Run)
		if p.isTwins(cs.suite[run.suite], d.state(p.Repo).fullName, ev.At) {
			run.outputs = map[string]string{}
		}
	case p.Status == CheckQueued && (run.status == CheckPending || run.status == CheckWaiting):
		run.queued, run.gate = ev.At, nil
	case p.Status == CheckWaiting:
		run.gate = &jobGate{since: ev.At}
	}
	if p.Conclusion != "" {
		run.status, run.conclusion = CheckCompleted, p.Conclusion
	} else if p.Status != "" {
		run.status = p.Status
	}
	if p.Runner != nil {
		run.started = ev.At
	}
	if len(p.Actions) > 0 {
		run.actions = p.Actions
	}
	p.applyLogs(run)
	p.applyArtifacts(cs, run, ev.Seq)
	cs.suite[run.suite].rerequested = false
	d.jobComes(d.state(p.Repo), p.Run, p.Concurrency, ev.At)
	if p.Conclusion != "" && run.entered {
		d.leaves(d.state(p.Repo), GroupMember{run.suite, p.Run}, cs.suite[run.suite].plan[run.job-1].Concurrency.name(), ev.At)
	}
	d.runChanged(d.state(p.Repo), run.suite, ev.At)
}

func (p CheckRunActionRequested) check(d *Domain, ev eventlog.Event) error {
	a, err := d.repoAccess(ev, p.Repo, orgdomain.Write)
	if err != nil {
		return err
	}
	if d.org.IsBot(ev.Actor) {
		return fmt.Errorf("%w: %q is an App, and a person presses a check run's button", eventlog.ErrNotAllowed, ev.Actor)
	}
	run := a.rs.checks().runs[p.Run]
	if run == nil {
		return fmt.Errorf("%w: check run %d in %s", eventlog.ErrReference, p.Run, p.Repo)
	}
	// A run gone stale never completed by its App's word: whether GitHub then
	// shows its buttons isn't documented, so it is refused with the rest.
	if run.status != CheckCompleted {
		return fmt.Errorf("%w: run %d is %s", ErrCheckNoAction, p.Run, run.status)
	}
	if !slices.ContainsFunc(run.actions, func(a CheckAction) bool { return a.Identifier == p.Identifier }) {
		return fmt.Errorf("%w: %q on run %d", ErrCheckNoAction, p.Identifier, p.Run)
	}
	return nil
}

func (CheckRunActionRequested) apply(*Domain, eventlog.Event) {}

// CheckRunInfo is what the index says of a check run, for tests that
// compare it with the projection. It is not served.
type CheckRunInfo struct {
	App        string
	Suite      int64
	Name       string
	Completed  bool
	Conclusion CheckConclusion
}

// CheckRun returns what the index says of a check run in a repository.
func (d *Domain) CheckRun(repo string, id int64) (CheckRunInfo, bool) {
	rs := d.current(repo)
	if rs == nil || rs.check == nil || rs.check.runs[id] == nil {
		return CheckRunInfo{}, false
	}
	r := rs.check.runs[id]
	return CheckRunInfo{App: r.app, Suite: r.suite, Name: r.name, Completed: r.status == CheckCompleted, Conclusion: r.conclusion}, true
}
