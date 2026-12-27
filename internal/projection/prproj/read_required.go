package prproj

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// RequiredChecks are the contexts that a branch's layers require, for GraphQL's
// isRequired and REST's required (believed, docs/domain-checks.md "isRequired").
type RequiredChecks []RequiredCheck

// RequiredChecks are what the layers of a branch require, its protection rule and
// every ruleset that matches it. ok is false for a branch without a layer.
func (r *Reader) RequiredChecks(ctx context.Context, v Viewer, repoID int64, branch string) (checks RequiredChecks, ok bool, err error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return nil, false, err
	}
	if _, err := e.repo(ctx, repoID); err != nil {
		return nil, false, err
	}
	if err := e.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM branch_layers WHERE repo_id = ? AND branch = ?)`, repoID, branch).Scan(&ok); err != nil {
		return nil, false, fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	if !ok {
		return nil, false, nil
	}
	checks, err = e.requiredChecks(ctx, map[int64]orgproj.App{}, `branch_layer_checks WHERE repo_id = ? AND branch = ? ORDER BY ruleset_id, rule_id, position`, repoID, branch)
	return checks, err == nil, err
}

// HasStatus says whether a status of this context by this creator is among them:
// a context named, compared ignoring case as statuses' contexts are, and where it
// is an App's, a status its bot posted.
func (r RequiredChecks) HasStatus(st Status) bool {
	for _, c := range r {
		if !strings.EqualFold(c.Context, st.Context) {
			continue
		}
		if c.App == nil || (st.Creator.Kind == orgproj.KindBot && strings.EqualFold(st.Creator.Login, c.App.Slug+orgdomain.BotSuffix)) {
			return true
		}
	}
	return false
}

// HasRun says whether a check run of this name by this App is among them: a
// context named, exactly, and where it is an App's, the run's App.
func (r RequiredChecks) HasRun(run CheckRun) bool {
	for _, c := range r {
		if c.Context == run.Name && (c.App == nil || c.App.ID == run.App.ID) {
			return true
		}
	}
	return false
}

// MeetsRequired says whether a run, that the viewer has read, can meet a required check at
// all: not the job of a workflow run for an event whose checks aren't evaluated for a pull
// request, as one that was dispatched (prdomain.EventsOfChecks). One of an older run can, by
// its name: the merge gate reads the newest alone (believed, A36).
func (r *Reader) MeetsRequired(ctx context.Context, v Viewer, run CheckRun) (bool, error) {
	e, err := r.checkEnv(ctx, v, run.RepoID)
	if err != nil {
		return false, err
	}
	events, err := queryAll(ctx, e.db, scanOne[string], `SELECT wr.event FROM check_runs c JOIN workflow_runs wr ON wr.suite_id = c.suite_id WHERE c.id = ? AND c.job IS NOT NULL`, run.ID)
	return len(events) == 0 || slices.Contains(prdomain.EventsOfChecks(), events[0]), err
}
