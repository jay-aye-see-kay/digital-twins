package prproj

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// ErrRunNotStarted means that a list would lack a workflow run, or a workflow, that GitHub
// has, or may have, and that the twin couldn't make (prdomain.NotStarted). The error names it
// and the reason.
var ErrRunNotStarted = errors.New("a workflow run that the twin couldn't start")

// KnowNotStarted gives the reader the runs that weren't started, by repository: the twin's
// domain has them, as they are no fact of GitHub's and no table's. A reader that isn't told
// takes there to be none.
func (r *Reader) KnowNotStarted(of func(repo string) []prdomain.NotStarted) { r.notStarted = of }

func (r *Reader) runsNotStarted(repo string) []prdomain.NotStarted {
	if r.notStarted == nil {
		return nil
	}
	return r.notStarted(repo)
}

// checkNoneMissing refuses a list of runs that one which couldn't be started would be in.
// Its state isn't known, so a filter by that doesn't leave it out.
func (e *env) checkNoneMissing(ctx context.Context, r *Reader, repoID int64, f WorkflowRunFilter) error {
	repo, err := e.repo(ctx, repoID)
	if err != nil {
		return err
	}
	missing := r.runsNotStarted(repo.FullName())
	if len(missing) == 0 || f.SuiteID != 0 {
		return nil
	}
	path := ""
	if f.WorkflowID != 0 {
		if path, err = one[string](ctx, e.db, `SELECT path FROM workflows WHERE id = ?`, f.WorkflowID); err != nil {
			return err
		}
	}
	for _, n := range missing {
		if n.None || path != "" && n.Path != path || f.Actor != "" && !strings.EqualFold(f.Actor, n.Actor) || f.Branch != "" && f.Branch != n.Branch ||
			f.Event != "" && f.Event != n.Event || f.HeadSHA != "" && f.HeadSHA != n.SHA || !f.From.IsZero() && n.At.Before(f.From) || !f.To.IsZero() && !n.At.Before(f.To) {
			continue
		}
		return notStartedError(n)
	}
	return nil
}

func notStartedError(n prdomain.NotStarted) error {
	return fmt.Errorf("%w: %s, for %s at %s of %s (event %d): %s. GET /_twin/actions has every such run", ErrRunNotStarted, n.Path, n.Event, n.SHA, n.Branch, n.Seq, strings.Join(n.Why, "; "))
}

// checkWorkflowKnown refuses the workflows of a repository, or one by its path, where a run
// that couldn't be started would have brought another.
func (e *env) checkWorkflowKnown(ctx context.Context, r *Reader, repoID int64, path string) error {
	repo, err := e.repo(ctx, repoID)
	if err != nil {
		return err
	}
	for _, n := range r.runsNotStarted(repo.FullName()) {
		if n.None || path != "" && n.Path != path {
			continue
		}
		there, err := one[bool](ctx, e.db, `SELECT EXISTS (SELECT 1 FROM workflows WHERE repo_id = ? AND path = ?)`, repoID, n.Path)
		if err != nil {
			return err
		}
		if !there {
			return notStartedError(n)
		}
	}
	return nil
}
