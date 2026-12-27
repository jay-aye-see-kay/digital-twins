package prproj

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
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

// missingOn are the runs that couldn't be started on a commit of a repository.
func (e *env) missingOn(ctx context.Context, repoID int64, sha string) ([]prdomain.NotStarted, error) {
	if e.r.notStarted == nil {
		return nil, nil
	}
	repo, err := e.repo(ctx, repoID)
	if err != nil {
		return nil, err
	}
	var out []prdomain.NotStarted
	for _, n := range e.r.runsNotStarted(repo.FullName()) {
		if n.SHA == sha && !n.None {
			out = append(out, n)
		}
	}
	return out, nil
}

// MissingRuns are the workflow runs that an answer lacks: those that couldn't be started on
// the commits whose checks it read. Whoever answers says so beside it (docs/checks.md#a-check-that-is-missing).
type MissingRuns struct{ found, pulls []prdomain.NotStarted }

type missingRunsKey struct{}

// WithMissingRuns has the reads under the context note what is missing, unless one around it
// does already, and gives the notes.
func WithMissingRuns(ctx context.Context) (context.Context, *MissingRuns) {
	if m, ok := ctx.Value(missingRunsKey{}).(*MissingRuns); ok {
		return ctx, m
	}
	m := &MissingRuns{}
	return context.WithValue(ctx, missingRunsKey{}, m), m
}

// Runs are the runs noted, each once, in the order they went missing. mergeStates says that
// the answer has the merge states of the pull requests it read, which such a run would change.
func (m *MissingRuns) Runs(mergeStates bool) []prdomain.NotStarted {
	if mergeStates {
		m.found = append(m.found, m.pulls...)
	}
	slices.SortStableFunc(m.found, func(a, b prdomain.NotStarted) int {
		return cmp.Or(cmp.Compare(a.Seq, b.Seq), cmp.Compare(a.Path, b.Path), cmp.Compare(a.Event, b.Event), cmp.Compare(a.Activity, b.Activity))
	})
	return slices.CompactFunc(m.found, func(a, b prdomain.NotStarted) bool {
		return a.Seq == b.Seq && a.Path == b.Path && a.Event == b.Event && a.Activity == b.Activity && a.SHA == b.SHA
	})
}

// NoteMissing notes that an answer tells of the checks of a commit: what reads them does,
// and whoever shows what was made of them.
func (r *Reader) NoteMissing(ctx context.Context, repo orgproj.Repo, sha string) {
	r.noteMissing(ctx, repo, sha, false)
}

func (r *Reader) noteMissing(ctx context.Context, repo orgproj.Repo, sha string, pull bool) {
	m, ok := ctx.Value(missingRunsKey{}).(*MissingRuns)
	if !ok {
		return
	}
	told, named := missingShown(ctx, repo, pull)
	if !told {
		return
	}
	for _, n := range r.runsNotStarted(repo.FullName()) {
		if !named {
			n.Path, n.Why = "", nil
		}
		switch {
		case n.SHA != sha || n.None:
		case pull:
			m.pulls = append(m.pulls, n)
		default:
			m.found = append(m.found, n)
		}
	}
}

// missingShown says whether an App's token is told that a run is missing on a commit of a
// repository, or on a pull request's head there, and whether the workflow file is named: of
// a private one, only by a permission that shows the commit, and the file. The read may be
// of something that is refused once it is found.
func missingShown(ctx context.Context, repo orgproj.Repo, pull bool) (told, named bool) {
	g := orgproj.CredentialFrom(ctx).Installation
	if g == nil || !repo.Private() {
		return true, true
	}
	held := func(names ...string) bool {
		return slices.ContainsFunc(names, func(n string) bool { return g.Permissions[n] != "" })
	}
	if pull {
		told = held(permPulls, "contents")
		return told, told
	}
	named = held(permPulls, "contents", "checks", "actions")
	return named || held("statuses"), named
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
