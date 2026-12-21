package prproj

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// Card 142: a commit's status check rollup, its statuses and check runs
// taken together, as GraphQL's StatusCheckRollup shows them. Derived when
// read from the statuses (Combine) and the runs (CheckRunsForRef, its
// latest filter), never stored. Every rule here is believed
// (docs/domain-checks.md#derived-state): no capture has a rollup yet.

// RollupState is a rollup's state, GraphQL's StatusState in lower case.
// "expected" (a required context that hasn't reported) is card 144's.
type RollupState string

// The rollup states the twin derives.
const (
	RollupError   RollupState = "error"
	RollupFailure RollupState = "failure"
	RollupPending RollupState = "pending"
	RollupSuccess RollupState = "success"
)

// ErrRollupState is a rollup whose state the documented rule doesn't
// settle: an error status beside another failing context (which of ERROR
// and FAILURE wins), or a stale run whose verdict would change the state
// (the rule names neither stale as failing nor as passing). Wrapped in
// ErrUnmodelled: the API answers not implemented, not a guess.
var ErrRollupState = fmt.Errorf("%w: rollup state", ErrUnmodelled)

// Rollup is a commit's statuses and check runs, as a viewer reads them now.
type Rollup struct {
	RepoID int64
	SHA    string
	// Statuses are the latest status of each context, in Combine's order
	// (by each context's latest status, newest first; C10).
	Statuses []Status
	// Runs are the latest run of each name in each suite, newest first, as
	// CheckRunsForRef's latest filter keeps them (a rerun hides the run it
	// replaced; C10), from the commit's MaxSuitesForRef newest suites.
	Runs []CheckRun
}

// RollupContext is one of a rollup's contexts: a status or a check run.
type RollupContext struct {
	Status *Status
	Run    *CheckRun
}

// Rollup reads the rollup of a commit of a repository the viewer can see.
func (r *Reader) Rollup(ctx context.Context, v Viewer, repoID int64, sha string) (Rollup, error) {
	statuses, err := r.Statuses(ctx, v, repoID, sha)
	if err != nil {
		return Rollup{}, err
	}
	runs, err := r.CheckRunsForRef(ctx, v, repoID, sha, CheckRunFilter{})
	if err != nil {
		return Rollup{}, err
	}
	return Rollup{RepoID: repoID, SHA: sha, Statuses: Combine(statuses).Latest, Runs: runs}, nil
}

// Empty is true for a commit with no status and no check run, whose
// rollup is null (believed, C3).
func (ru Rollup) Empty() bool { return len(ru.Statuses) == 0 && len(ru.Runs) == 0 }

// Contexts are the statuses, then the runs (believed, C10).
func (ru Rollup) Contexts() []RollupContext {
	out := make([]RollupContext, 0, len(ru.Statuses)+len(ru.Runs))
	for i := range ru.Statuses {
		out = append(out, RollupContext{Status: &ru.Statuses[i]})
	}
	for i := range ru.Runs {
		out = append(out, RollupContext{Run: &ru.Runs[i]})
	}
	return out
}

// failingConclusion is a completed run's conclusion that fails the rollup
// (docs/domain-checks.md: failure, timed_out, cancelled, action_required,
// startup_failure; neutral and skipped pass).
func failingConclusion(c prdomain.CheckConclusion) bool {
	switch c { //nolint:exhaustive // the rest pass, or are stale (State)
	case prdomain.ConclusionFailure, prdomain.ConclusionTimedOut, prdomain.ConclusionCancelled,
		prdomain.ConclusionActionRequired, prdomain.ConclusionStartupFailure:
		return true
	}
	return false
}

// State is the rollup's state: ERROR or FAILURE if a status's latest is
// error or failure, or a completed run's conclusion fails; else PENDING if
// a status is pending or a run hasn't completed; else SUCCESS (believed,
// docs/domain-checks.md#derived-state). Where the rule doesn't settle it,
// ErrRollupState. An empty rollup has no state (the rollup is null).
func (ru Rollup) State() (RollupState, error) {
	if ru.Empty() {
		return "", fmt.Errorf("%w: an empty rollup", ErrRollupState)
	}
	passing, err := ru.state(false)
	if err != nil {
		return "", err
	}
	failing, err := ru.state(true)
	if err != nil {
		return "", err
	}
	if passing != failing {
		return "", fmt.Errorf("%w: a stale run decides between %s and %s", ErrRollupState, passing, failing)
	}
	return passing, nil
}

// state is the rollup's state with a stale run counted as failing, or as
// passing.
func (ru Rollup) state(staleFails bool) (RollupState, error) {
	var errored, failed, pending bool
	for _, s := range ru.Statuses {
		switch s.State {
		case prdomain.StatusError:
			errored = true
		case prdomain.StatusFailure:
			failed = true
		case prdomain.StatusPending:
			pending = true
		case prdomain.StatusSuccess:
		}
	}
	for _, run := range ru.Runs {
		switch {
		case run.Status != prdomain.CheckCompleted:
			pending = true
		case failingConclusion(run.Conclusion), staleFails && run.Conclusion == prdomain.ConclusionStale:
			failed = true
		}
	}
	switch {
	case errored && failed:
		return "", fmt.Errorf("%w: an error status beside another failing context", ErrRollupState)
	case errored:
		return RollupError, nil
	case failed:
		return RollupFailure, nil
	case pending:
		return RollupPending, nil
	}
	return RollupSuccess, nil
}

// StateCount is how many of a rollup's contexts of one kind are in a state.
type StateCount struct {
	State string
	Count int
}

// RunCountsByState counts the runs, each by its conclusion when completed
// and by its status otherwise, leaving out states with none (believed, C5),
// in the order of the states' names (GraphQL's CheckRunState enum).
func (ru Rollup) RunCountsByState() []StateCount {
	states := make([]string, len(ru.Runs))
	for i, run := range ru.Runs {
		states[i] = string(run.Status)
		if run.Status == prdomain.CheckCompleted {
			states[i] = string(run.Conclusion)
		}
	}
	return countStates(states)
}

// StatusCountsByState counts the statuses by state, likewise.
func (ru Rollup) StatusCountsByState() []StateCount {
	states := make([]string, len(ru.Statuses))
	for i, s := range ru.Statuses {
		states[i] = string(s.State)
	}
	return countStates(states)
}

func countStates(states []string) []StateCount {
	out := []StateCount{}
	for _, s := range states {
		i := slices.IndexFunc(out, func(c StateCount) bool { return c.State == s })
		if i < 0 {
			out = append(out, StateCount{State: s})
			i = len(out) - 1
		}
		out[i].Count++
	}
	slices.SortFunc(out, func(a, b StateCount) int { return strings.Compare(a.State, b.State) })
	return out
}

// StatusByID is a status of the repository by its ID, superseded or not,
// for node(id:); ErrNotFound if there is none the viewer can see.
func (r *Reader) StatusByID(ctx context.Context, v Viewer, repoID, id int64) (Status, error) {
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return Status{}, err
	}
	shas, err := queryAll(ctx, e.db, func(rows *sql.Rows) (string, error) {
		var sha string
		return sha, scanErr(rows.Scan(&sha))
	}, `SELECT sha FROM commit_statuses WHERE repo_id = ? AND id = ?`, repoID, id)
	if err != nil {
		return Status{}, err
	}
	if len(shas) == 0 {
		return Status{}, fmt.Errorf("%w: status %d", ErrNotFound, id)
	}
	all, err := r.Statuses(ctx, v, repoID, shas[0])
	if err != nil {
		return Status{}, err
	}
	if i := slices.IndexFunc(all, func(s Status) bool { return s.ID == id }); i >= 0 {
		return all[i], nil
	}
	return Status{}, fmt.Errorf("%w: status %d vanished from its commit", ErrInconsistent, id)
}
