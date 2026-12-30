package prdomain

import (
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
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
	// the event that ended it, for those that need it. A read has neither, as
	// what it asks of a plan depends on neither.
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
// conclusion, whatever its runs say. A suite of GitHub Actions' has its workflow run's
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

// Rerequestable refuses to reset a non-completed suite or rerequest a
// non-completed run. The docs describe rerequesting completed checks but
// don't settle which other states GitHub accepts.
func Rerequestable(status CheckStatus, what string, id int64) error {
	if status != CheckCompleted {
		return Unmodelled("rerequesting %s %d, which is %s", what, id, status)
	}
	return nil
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
