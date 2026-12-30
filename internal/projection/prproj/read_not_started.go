package prproj

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// ErrRunNotStarted means that a list would lack a workflow run, or a workflow, that GitHub
// has, or may have, and that the twin couldn't make (prdomain.NotStarted). The error names it
// and the reason.
var ErrRunNotStarted = errors.New("a workflow run that the twin couldn't start")

// runsNotStarted are those of a repository on a commit that a list, or a check, would have
// (NotStarted.None), and on any commit if it is "", oldest first.
func runsNotStarted(ctx context.Context, q projection.Querier, repo int64, sha string) ([]prdomain.NotStarted, error) {
	return queryAll(ctx, q, func(rows *sql.Rows) (prdomain.NotStarted, error) {
		var n prdomain.NotStarted
		return n, scanErr(rows.Scan(projection.ScanJSON(&n)))
	}, `SELECT told FROM runs_not_started WHERE repo_id = ?1 AND (?2 = '' OR sha = ?2) AND NOT none ORDER BY id`, repo, sha)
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
	db, err := r.p.Read(ctx)
	if err != nil {
		return // which the read that this is beside says too
	}
	missing, _ := runsNotStarted(ctx, db, repo.ID, sha)
	for _, n := range missing {
		if !named {
			n.Path, n.Why = "", nil
		}
		if pull {
			m.pulls = append(m.pulls, n)
		} else {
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
func (e *env) checkNoneMissing(ctx context.Context, repoID int64, f WorkflowRunFilter) error {
	missing, err := runsNotStarted(ctx, e.db, repoID, "")
	if err != nil || len(missing) == 0 || f.SuiteID != 0 {
		return err
	}
	path := ""
	if f.WorkflowID != 0 {
		if path, err = one[string](ctx, e.db, `SELECT path FROM workflows WHERE id = ?`, f.WorkflowID); err != nil {
			return err
		}
	}
	for _, n := range missing {
		if path != "" && n.Path != path || f.Actor != "" && !strings.EqualFold(f.Actor, n.Actor) || f.Branch != "" && f.Branch != n.Branch ||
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
func (e *env) checkWorkflowKnown(ctx context.Context, repoID int64, path string) error {
	missing, err := runsNotStarted(ctx, e.db, repoID, "")
	if err != nil {
		return err
	}
	for _, n := range missing {
		if path != "" && n.Path != path {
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
