package prdomain

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// Check suites (card 141, docs/domain-checks.md): an App's suite for a
// commit, made by its first run (card 140), explicitly, or by a push for
// each App that may write checks and whose auto-trigger preference is on; a
// rerequest of the suite or of one of its runs, which sends the suite back to
// queued until a run changes; and a repository's auto-trigger preferences.
// Every rule here is believed from GitHub's pinned descriptions and docs: no
// capture has a check suite yet (card 147).

// Event types of check suites.
const (
	// TypeCheckSuiteCreated is an App creating its suite for a commit
	// (POST /repos/{owner}/{repo}/check-suites).
	TypeCheckSuiteCreated eventlog.Type = "check_suite_created"
	// TypeCheckSuiteRerequested is someone rerequesting a suite
	// (POST /repos/{owner}/{repo}/check-suites/{check_suite_id}/rerequest).
	TypeCheckSuiteRerequested eventlog.Type = "check_suite_rerequested"
	// TypeCheckRunRerequested is someone rerequesting a check run
	// (POST /repos/{owner}/{repo}/check-runs/{check_run_id}/rerequest).
	TypeCheckRunRerequested eventlog.Type = "check_run_rerequested"
	// TypeCheckSuitePreferencesSet is an admin setting which Apps a push
	// makes a suite for (PATCH /repos/{owner}/{repo}/check-suites/preferences).
	TypeCheckSuitePreferencesSet eventlog.Type = "check_suite_preferences_set"
)

func checkSuitePayloads() []eventlog.Payload {
	return []eventlog.Payload{CheckSuiteCreated{}, CheckSuiteRerequested{}, CheckRunRerequested{}, CheckSuitePreferencesSet{}}
}

var (
	// ErrCheckSuiteExists is a suite created for a commit its App already
	// has one for: one suite per App per head SHA (the operation answers
	// 200 "when the suite already exists"). It wraps eventlog.ErrExists.
	ErrCheckSuiteExists = fmt.Errorf("%w: the App already has a check suite for the commit", eventlog.ErrExists)
	// ErrCheckRerequestApp is an App rerequesting another App's run or
	// suite (the run operation: 403 "if the check run ... doesn't belong
	// to the authenticated GitHub App"; believed the same for a suite). It
	// wraps eventlog.ErrNotAllowed.
	ErrCheckRerequestApp = fmt.Errorf("%w: the check run or suite is another App's", eventlog.ErrNotAllowed)
)

// CheckSuiteCreated is an App creating its check suite for a commit, queued
// and with no runs. Its database ID is ids.Child(sequence, 1).
//
// GitHub Actions' suites aren't made by it: each is a workflow run's
// (WorkflowRunRequested). A commit may have many of them, one per run, so they
// aren't the App's one suite for the commit that a run of another App joins.
type CheckSuiteCreated struct {
	Repo    string `json:"repo"`
	HeadSHA string `json:"head_sha"`
}

// EventType implements eventlog.Payload.
func (CheckSuiteCreated) EventType() eventlog.Type { return TypeCheckSuiteCreated }

// CheckSuiteRerequested is the suite's App, or a user with write,
// rerequesting a suite: it reads queued, with no conclusion, until one of
// its runs is created or updated ("its status is reset to queued and the
// conclusion is cleared"). Its runs are not touched.
type CheckSuiteRerequested struct {
	Repo  string `json:"repo"`
	Suite int64  `json:"suite"`
}

// EventType implements eventlog.Payload.
func (CheckSuiteRerequested) EventType() eventlog.Type { return TypeCheckSuiteRerequested }

// CheckRunRerequested is the run's App, or a user with write, rerequesting
// a check run: its suite is reset as by CheckSuiteRerequested ("the status
// of the check suite it belongs to is reset to queued and the conclusion is
// cleared. The check run itself is not updated").
type CheckRunRerequested struct {
	Repo string `json:"repo"`
	Run  int64  `json:"run"`
}

// EventType implements eventlog.Payload.
func (CheckRunRerequested) EventType() eventlog.Type { return TypeCheckRunRerequested }

// AutoTrigger is one App's auto-trigger preference: whether a push makes a
// suite for it. An App never set is on ("Enabled by default").
type AutoTrigger struct {
	AppID   int64 `json:"app_id"`
	Setting bool  `json:"setting"`
}

// CheckSuitePreferencesSet is an admin of the repository setting Apps'
// auto-trigger preferences; the Apps it doesn't name keep theirs. An App
// named twice is refused (ErrCheckUnmodelled): which one wins isn't known.
type CheckSuitePreferencesSet struct {
	Repo              string        `json:"repo"`
	AutoTriggerChecks []AutoTrigger `json:"auto_trigger_checks,omitempty"`
}

// EventType implements eventlog.Payload.
func (CheckSuitePreferencesSet) EventType() eventlog.Type { return TypeCheckSuitePreferencesSet }

// checkSuite is what the domain knows of a check suite, for its rules.
type checkSuite struct {
	app          string // the App's slug, case-folded
	sha          string // its head commit
	workflow     string // an Actions suite's workflow file, else ""
	event        string // what triggered an Actions suite's run
	triggerActor string // the actor of the event that first created the suite, case-folded
	// runs are the suite's runs, oldest first.
	runs []int64
	// rerequested is set by a rerequest and cleared when a run in the
	// suite is created or updated.
	rerequested bool

	// The workflow run an Actions suite is: its jobs, its ID and when it was requested.
	plan    Plan
	run     int64
	name    string // its workflow's then
	branch  string
	group   *Concurrency // what the run waits for its turn in, nil for none
	created time.Time
	from    runOrigin // whose branch it is of
	title   string
	number  int
	by      string // who asked for its latest attempt
	chained int    // how many runs before it each started the next by its workflow_run
	// Its latest attempt: its number, from 1, when it was asked for, whether it was asked
	// to stop, and its jobs that exist, by place: until one that isn't run again has been
	// copied (checkSuite.copying), the last attempt's.
	attempt   int
	requested time.Time
	stop      Stop
	jobs      map[int]int64
	// waits is that its concurrency group is taken, or was when it was asked to stop, and
	// superseded that what came into the group is to end it (actions_concurrency.go).
	waits, superseded bool
	// What comes next of it by itself (checkState.runChanged), nil for nothing.
	next runStep
	// nextBy is who next is by, where it isn't GitHub Actions' bot: a job's deployment and
	// its statuses are by who asked for the attempt.
	nextBy string
	due    runDeadline
	// hand is what the twin knew of the run as it started it, nil for one that somebody told.
	hand *runHand
}

// state is the status and the conclusion of the workflow run it is, given its jobs.
func (s *checkSuite) state(jobs RunJobs) (CheckStatus, CheckConclusion) {
	return s.plan.State(jobs, s.stop, s.waits)
}

// stopping is how the workflow run it is stops: one that never had its group's turn runs
// nothing any more, whatever its jobs' if: says (believed).
func (s *checkSuite) stopping() Stop {
	if s.waits && s.stop != StopNone {
		return StopForced
	}
	return s.stop
}

// addSuite records a new suite of an App for a commit.
func (cs *checkState) addSuite(k suiteKey, id int64, actor string) int64 {
	cs.suites[k] = id
	cs.suite[id] = &checkSuite{app: k.app, sha: k.sha, triggerActor: fold(actor)}
	return id
}

// SuiteRun is what a suite's state reads of one of its runs: its status and
// conclusion as read now (a stale run reads completed and stale).
type SuiteRun struct {
	Status     CheckStatus
	Conclusion CheckConclusion
	// Copied is of a GitHub Actions job that the attempt of its run it is read in didn't
	// run: an earlier one did. Unexpanded is of one that stands for its whole matrix,
	// skipped or cancelled before that was expanded.
	Copied, Unexpanded bool
	// Outputs are a GitHub Actions job's that is over, nil if nobody told them, and Ended
	// the event that ended it, for those that need it. Only the domain has them: what the
	// projection asks of a plan depends on neither.
	Outputs map[string]string
	Ended   int64
}

// SuiteConclusionPrecedence orders the conclusions a completed suite may
// take from its runs, the most severe first (believed: the order of
// GitHub's check suite webhook docs; docs/domain-checks.md C1).
// startup_failure is GitHub Actions' and no event makes it (card 146
// leaves it refused: a workflow that fails to start has no jobs).
func SuiteConclusionPrecedence() []CheckConclusion {
	return []CheckConclusion{
		ConclusionActionRequired, ConclusionCancelled, ConclusionTimedOut, ConclusionFailure,
		ConclusionNeutral, ConclusionSuccess, ConclusionSkipped, ConclusionStale,
	}
}

// SuiteState is a suite's status and conclusion from the latest run of each
// name in it (believed, docs/domain-checks.md "Derived state"): queued while
// none has started (or it has none), in progress while any hasn't completed,
// else completed with the most severe of their conclusions by
// SuiteConclusionPrecedence. A rerequested suite reads queued, with no
// conclusion, whatever its runs say. The domain and the projection both ask
// it, so the rule exists once. A suite of GitHub Actions' has its workflow run's
// state instead (Plan.State).
func SuiteState(latest []SuiteRun, rerequested bool) (CheckStatus, CheckConclusion) {
	if rerequested {
		return CheckQueued, ""
	}
	started, done := false, true
	for _, r := range latest {
		started = started || r.Status != CheckQueued
		done = done && r.Status == CheckCompleted
	}
	switch {
	case !started:
		return CheckQueued, ""
	case !done:
		return CheckInProgress, ""
	}
	order := SuiteConclusionPrecedence()
	best := -1
	for _, r := range latest {
		i := slices.Index(order, r.Conclusion)
		if i >= 0 && (best < 0 || i < best) {
			best = i
		}
	}
	if best < 0 {
		return CheckCompleted, ""
	}
	return CheckCompleted, order[best]
}

// staleAt says the run, if it isn't completed, is stale by a moment. A GitHub Actions job
// never is: its run has limits of its own (actions_limits.go).
func (r *checkRun) staleAt(at time.Time) bool {
	return r.job == 0 && !at.Before(r.created.Add(CheckRunStaleAfter))
}

// runNow is a run's status and conclusion at a moment: one left incomplete
// CheckRunStaleAfter reads completed and stale.
func (r *checkRun) runNow(at time.Time) SuiteRun {
	switch {
	case r.status == CheckCompleted:
		return SuiteRun{Status: CheckCompleted, Conclusion: r.conclusion}
	case r.staleAt(at):
		return SuiteRun{Status: CheckCompleted, Conclusion: ConclusionStale}
	default:
		return SuiteRun{Status: r.status}
	}
}

// suiteStatus is a suite's status at a moment, for the rerequest rules.
func (cs *checkState) suiteStatus(id int64, at time.Time) CheckStatus {
	s := cs.suite[id]
	if s.isActions() {
		status, _ := s.state(cs.jobs(s))
		return status
	}
	seen := map[string]bool{}
	var latest []SuiteRun
	for _, id := range slices.Backward(s.runs) {
		r := cs.runs[id]
		if seen[r.name] {
			continue
		}
		seen[r.name] = true
		latest = append(latest, r.runNow(at))
	}
	status, _ := SuiteState(latest, s.rerequested)
	return status
}

func (p CheckSuiteCreated) check(d *Domain, ev eventlog.Event) error {
	a, err := d.checkAccess(ev, p.Repo)
	if err != nil {
		return err
	}
	if _, ok := d.git(a.rs).Commit(p.HeadSHA); !ok {
		return fmt.Errorf("%w: commit %s in %s", eventlog.ErrReference, p.HeadSHA, p.Repo)
	}
	if orgdomain.IsActions(ev.Actor) {
		return fmt.Errorf("%w: a check suite of GitHub Actions' is a workflow run's (%s)", eventlog.ErrInvalid, TypeWorkflowRunRequested)
	}
	if id, ok := a.rs.checks().suites[suiteKey{appSlug(ev.Actor), p.HeadSHA}]; ok {
		return fmt.Errorf("%w: suite %d", ErrCheckSuiteExists, id)
	}
	return nil
}

func (p CheckSuiteCreated) apply(d *Domain, ev eventlog.Event) {
	d.state(p.Repo).checks().addSuite(suiteKey{appSlug(ev.Actor), p.HeadSHA}, ids.Child(ev.Seq, 1), ev.Actor)
}

// rerequestAccess is who may rerequest a run or suite of app (believed,
// docs/domain-checks.md "Causes"): that App, through an installation that
// gives it checks at write, or a user with write. Another App is
// ErrCheckRerequestApp.
func (d *Domain) rerequestAccess(ev eventlog.Event, repo string) (access, error) {
	if !d.org.IsBot(ev.Actor) {
		return d.repoAccess(ev, repo, orgdomain.Write)
	}
	return d.checkAccess(ev, repo)
}

// rerequestable refuses to reset a non-completed suite or rerequest a
// non-completed run. The docs describe rerequesting completed checks but
// don't settle which other states GitHub accepts.
func rerequestable(status CheckStatus, what string, id int64) error {
	if status != CheckCompleted {
		return Unmodelled("rerequesting %s %d, which is %s", what, id, status)
	}
	return nil
}

func (p CheckSuiteRerequested) check(d *Domain, ev eventlog.Event) error {
	a, err := d.rerequestAccess(ev, p.Repo)
	if err != nil {
		return err
	}
	cs := a.rs.checks()
	s := cs.suite[p.Suite]
	if s == nil {
		return fmt.Errorf("%w: check suite %d in %s", eventlog.ErrReference, p.Suite, p.Repo)
	}
	if d.org.IsBot(ev.Actor) && s.app != appSlug(ev.Actor) {
		return fmt.Errorf("%w: suite %d", ErrCheckRerequestApp, p.Suite)
	}
	if s.isActions() {
		return fmt.Errorf("%w: rerequesting a check suite of GitHub Actions' re-runs its workflow run (%s)", eventlog.ErrInvalid, TypeWorkflowRunRerequested)
	}
	return rerequestable(cs.suiteStatus(p.Suite, ev.At), "suite", p.Suite)
}

func (p CheckSuiteRerequested) apply(d *Domain, _ eventlog.Event) {
	d.state(p.Repo).checks().suite[p.Suite].rerequested = true
}

func (p CheckRunRerequested) check(d *Domain, ev eventlog.Event) error {
	a, err := d.rerequestAccess(ev, p.Repo)
	if err != nil {
		return err
	}
	cs := a.rs.checks()
	run := cs.runs[p.Run]
	if run == nil {
		return fmt.Errorf("%w: check run %d in %s", eventlog.ErrReference, p.Run, p.Repo)
	}
	if d.org.IsBot(ev.Actor) && run.app != appSlug(ev.Actor) {
		return fmt.Errorf("%w: run %d", ErrCheckRerequestApp, p.Run)
	}
	switch {
	case !cs.suite[run.suite].isActions():
	case run.job == 0:
		return Unmodelled("rerequesting check run %d, which a job of GitHub Actions' made with its token: it would reset its check suite, which is the job's workflow run, and what becomes of that isn't known (A53)", p.Run)
	default:
		return Unmodelled("rerequesting check run %d, a job of GitHub Actions': its suite says runs_rerequestable is false, and with which answer GitHub refuses isn't known (A4). Re-run the job", p.Run)
	}
	if err := rerequestable(run.runNow(ev.At).Status, "run", p.Run); err != nil {
		return err
	}
	// Only the latest attempt of each name contributes to the suite's state.
	// The effect of rerequesting an older attempt is unmodelled, even if the
	// latest attempt is complete. Runs are ordered by creation sequence.
	for _, id := range slices.Backward(cs.suite[run.suite].runs) {
		if id == p.Run {
			break
		}
		if cs.runs[id].name == run.name {
			return Unmodelled("rerequesting run %d, which is superseded by run %d", p.Run, id)
		}
	}
	return rerequestable(cs.suiteStatus(run.suite, ev.At), "suite", run.suite)
}

func (p CheckRunRerequested) apply(d *Domain, _ eventlog.Event) {
	cs := d.state(p.Repo).checks()
	cs.suite[cs.runs[p.Run].suite].rerequested = true
}

func (p CheckSuitePreferencesSet) check(d *Domain, ev eventlog.Event) error {
	if _, err := d.repoAccess(ev, p.Repo, orgdomain.Admin); err != nil {
		return err
	}
	seen := map[int64]bool{}
	for _, t := range p.AutoTriggerChecks {
		if _, ok := d.org.AppSlug(t.AppID); !ok {
			return fmt.Errorf("%w: App %d", eventlog.ErrReference, t.AppID)
		}
		if seen[t.AppID] {
			return Unmodelled("App %d named twice in auto_trigger_checks", t.AppID)
		}
		seen[t.AppID] = true
	}
	return nil
}

func (p CheckSuitePreferencesSet) apply(d *Domain, _ eventlog.Event) {
	cs := d.state(p.Repo).checks()
	for _, t := range p.AutoTriggerChecks {
		cs.prefs[t.AppID] = t.Setting
	}
}

// PushOf is the repository and branch a push moves, for the push system of
// check suites: commits pushed, a contents write (a file committed or
// deleted, a branch committed), a merge of branches and a fork's sync name it; a pull
// request's merge moves its base, which the caller looks up from number
// (non-zero then, and branch ""). ok is false for every other event,
// directly moved refs included (believed: docs/domain-checks.md lists
// commits pushed, merges and contents writes).
func PushOf(p eventlog.Payload) (repo, branch string, number int, ok bool) {
	switch p := p.(type) {
	case CommitsPushed:
		return p.Repo, p.Branch, 0, true
	case FileCommitted:
		return p.Repo, p.Branch, 0, true
	case FileDeleted:
		return p.Repo, p.Branch, 0, true
	case BranchCommitted:
		return p.Repo, p.Branch, 0, true
	case BranchesMerged:
		return p.Repo, p.Base, 0, true
	case ForkSynced:
		return p.Repo, p.Branch, 0, true
	case PRMerged:
		return p.Repo, "", p.Number, true
	case MergeGroupMerged:
		return p.Repo, p.Branch, 0, true
	}
	return "", "", 0, false
}

// pushSuites is the push system (believed, docs/domain-checks.md
// "Causes"): after a push, each App installed on the repository with checks
// at write (orgdomain.AppsGranted, by App ID) whose auto-trigger preference
// isn't off gets a queued suite for the branch's new head, unless it has
// one for that commit already. The i'th App (from 0) of that list, before
// the preference and existing suites are left out, has suite
// ids.Child(sequence, i+1), so its ID doesn't depend on the others'.
func (d *Domain) pushSuites(ev eventlog.Event) {
	repo, branch, number, ok := PushOf(ev.Payload)
	if !ok {
		return
	}
	rs := d.state(repo)
	if number != 0 {
		branch = rs.prs[number].base
	}
	tip, ok := d.git(rs).Tip(branch)
	if !ok {
		return
	}
	for i, app := range d.org.AppsGranted(repo, "checks", "write") {
		cs := rs.checks()
		k := suiteKey{fold(app.Slug), tip.SHA}
		if on, set := cs.prefs[app.ID]; (set && !on) || cs.suites[k] != 0 {
			continue
		}
		cs.addSuite(k, ids.Child(ev.Seq, i+1), ev.Actor)
	}
}

// CheckSuiteInfo is what the index says of a check suite, for tests that
// compare it with the projection. It is not served.
type CheckSuiteInfo struct {
	App string
	// Workflow is the workflow file of an Actions suite, "" for another App's.
	Workflow     string
	HeadSHA      string
	TriggerActor string
	Runs         []int64
	Rerequested  bool
	// Plan and Jobs are a workflow run's, as its events left them, Attempt its latest and
	// Stop whether that was asked to stop. Waits is that its concurrency group is taken.
	Plan    Plan
	Jobs    RunJobs
	Attempt int
	Stop    Stop
	Waits   bool
}

// ConcurrencyGroups are those of a repository that something is in, by their names,
// case-folded, for tests that compare them with the projection's.
func (d *Domain) ConcurrencyGroups(repo string) map[string][]GroupMember {
	rs := d.current(repo)
	if rs == nil || rs.check == nil {
		return nil
	}
	return maps.Clone(rs.check.groups)
}

// CheckSuites returns what the index says of a repository's check suites,
// by ID.
func (d *Domain) CheckSuites(repo string) map[int64]CheckSuiteInfo {
	rs := d.current(repo)
	if rs == nil || rs.check == nil {
		return nil
	}
	out := map[int64]CheckSuiteInfo{}
	for id, s := range rs.check.suite {
		out[id] = CheckSuiteInfo{
			App: s.app, Workflow: s.workflow, HeadSHA: s.sha, TriggerActor: s.triggerActor, Runs: slices.Clone(s.runs), Rerequested: s.rerequested,
			Plan: s.plan, Jobs: rs.check.jobs(s), Attempt: s.attempt, Stop: s.stop, Waits: s.waits,
		}
	}
	return out
}
