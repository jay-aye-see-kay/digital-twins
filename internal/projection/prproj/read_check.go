package prproj

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Reads of check runs and suites (card 140), for both APIs. Each needs only
// read on the repository; whether an installation token holds checks read is
// the API's to check, as for statuses.

// MaxSuitesForRef is how many of a commit's suites a listing of its check
// runs looks at, the newest (the operation's description: "will only return
// check runs from the 1000 most recent check suites").
const MaxSuitesForRef = 1000

// CheckRunOutput is a run's output as read: what its events last gave
// (nil when never given) and how many annotations they added.
type CheckRunOutput struct {
	Title, Summary, Text *string
	AnnotationsCount     int
}

// CheckRun is a check run as a viewer reads it now.
type CheckRun struct {
	ID, RepoID, SuiteID int64
	HeadSHA             string
	Name                string
	// App is the App that made it.
	App orgproj.App
	// Status is as read now: an incomplete run CheckRunStaleAfter old reads
	// completed, with the conclusion stale (believed, GitHub's docs).
	Status prdomain.CheckStatus
	// Conclusion is "" (null) until completed.
	Conclusion prdomain.CheckConclusion
	// StartedAt is the time given, else the run's creation (believed).
	StartedAt *time.Time
	// CompletedAt is the time given, else the event's that completed it;
	// for a stale run, the moment it went stale (believed).
	CompletedAt *time.Time
	// DetailsURL is as given, nil if never: REST then shows the App's
	// homepage (the create body's description).
	DetailsURL *string
	ExternalID *string
	Output     CheckRunOutput
	CreatedAt  time.Time
}

// NodeID is the run's node ID (ids.CheckRun).
func (c CheckRun) NodeID() string { return ids.NodeInRepo(ids.CheckRun, c.RepoID, c.ID) }

// CheckSuite is a check suite as a viewer reads it: card 140's minimum,
// which card 141 extends with its derived status and conclusion.
type CheckSuite struct {
	ID, RepoID int64
	App        orgproj.App
	HeadSHA    string
	// UpdatedAt moves with its runs (believed).
	CreatedAt, UpdatedAt time.Time
}

// NodeID is the suite's node ID (ids.CheckSuite).
func (s CheckSuite) NodeID() string { return ids.NodeInRepo(ids.CheckSuite, s.RepoID, s.ID) }

// CheckRunFilter is what a listing of check runs keeps (REST's query
// parameters).
type CheckRunFilter struct {
	// Name keeps the runs with that name (check_name), compared exactly
	// (believed); "" keeps all.
	Name string
	// Status keeps the runs whose status, as read now, is this one
	// (queued, in_progress or completed); "" keeps all.
	Status prdomain.CheckStatus
	// All keeps every run (filter=all). Otherwise (latest, the default)
	// only the newest run of each name in each suite is kept, before the
	// other filters (believed: "latest returns the most recent check runs";
	// a rerun hides the run it replaced).
	All bool
	// AppID keeps the runs of that App (app_id); 0 keeps all.
	AppID int64
}

// staleNow is SQL for "run c is incomplete and stale as the read sees it".
const staleNow = `(c.status != 'completed' AND c.stale_at <= ` + projection.ReadNow + `)`

// checkRunColumns are a run's columns as read now, in scanCheckRun's order.
const checkRunColumns = `c.id, c.repo_id, c.suite_id, c.app_id, c.head_sha, c.name,
	CASE WHEN ` + staleNow + ` THEN 'completed' ELSE c.status END,
	CASE WHEN ` + staleNow + ` THEN 'stale' ELSE c.conclusion END,
	c.started_at,
	CASE WHEN ` + staleNow + ` THEN c.stale_at ELSE c.completed_at END,
	c.details_url, c.external_id, c.output_title, c.output_summary, c.output_text, c.annotations_count, c.created_at`

type checkRunRow struct {
	run                  CheckRun
	appID                int64
	status               string
	conclusion           sql.NullString
	started, completed   sql.NullString
	details, external    sql.NullString
	title, summary, text sql.NullString
	created              string
}

func scanCheckRun(rows *sql.Rows) (checkRunRow, error) {
	var x checkRunRow
	r := &x.run
	err := rows.Scan(&r.ID, &r.RepoID, &r.SuiteID, &x.appID, &r.HeadSHA, &r.Name, &x.status, &x.conclusion,
		&x.started, &x.completed, &x.details, &x.external, &x.title, &x.summary, &x.text, &r.Output.AnnotationsCount, &x.created)
	return x, scanErr(err)
}

// app is an App by ID, read once per read.
func (e *env) app(ctx context.Context, id int64, apps map[int64]orgproj.App) (orgproj.App, error) {
	if a, ok := apps[id]; ok {
		return a, nil
	}
	a, err := e.r.org.AppByID(ctx, id)
	if err != nil {
		return orgproj.App{}, fmt.Errorf("check App: %w", err)
	}
	apps[id] = a
	return a, nil
}

// checkRuns reads the runs a condition on c keeps, newest first, applying
// the filter.
func (e *env) checkRuns(ctx context.Context, f CheckRunFilter, cond string, args ...any) ([]CheckRun, error) {
	rows, err := queryAll(ctx, e.db, scanCheckRun, `SELECT `+checkRunColumns+` FROM check_runs c WHERE `+cond+` ORDER BY c.id DESC`, args...)
	if err != nil {
		return nil, err
	}
	type latestKey struct {
		suite int64
		name  string
	}
	seen := map[latestKey]bool{}
	apps := map[int64]orgproj.App{}
	out := []CheckRun{}
	for _, x := range rows {
		if !f.All {
			k := latestKey{x.run.SuiteID, x.run.Name}
			if seen[k] {
				continue
			}
			seen[k] = true
		}
		if (f.Name != "" && x.run.Name != f.Name) || (f.Status != "" && x.status != string(f.Status)) || (f.AppID != 0 && x.appID != f.AppID) {
			continue
		}
		run, err := x.finish(ctx, e, apps)
		if err != nil {
			return nil, err
		}
		out = append(out, run)
	}
	return out, nil
}

func (x checkRunRow) finish(ctx context.Context, e *env, apps map[int64]orgproj.App) (CheckRun, error) {
	r := x.run
	var err error
	if r.App, err = e.app(ctx, x.appID, apps); err != nil {
		return CheckRun{}, err
	}
	r.Status, r.Conclusion = prdomain.CheckStatus(x.status), prdomain.CheckConclusion(x.conclusion.String)
	if r.StartedAt, err = parseOptionalTime(x.started, "check run started_at", r.ID); err != nil {
		return CheckRun{}, err
	}
	if r.CompletedAt, err = parseOptionalTime(x.completed, "check run completed_at", r.ID); err != nil {
		return CheckRun{}, err
	}
	if r.CreatedAt, err = parseTime(x.created, "check run created_at", r.ID); err != nil {
		return CheckRun{}, err
	}
	r.DetailsURL, r.ExternalID = optional(x.details), optional(x.external)
	r.Output.Title, r.Output.Summary, r.Output.Text = optional(x.title), optional(x.summary), optional(x.text)
	return r, nil
}

// checkEnv is a read of a repository the viewer must see.
func (r *Reader) checkEnv(ctx context.Context, v Viewer, repoID int64) (*env, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return nil, err
	}
	if _, err := e.repo(ctx, repoID); err != nil {
		return nil, err
	}
	return e, nil
}

// CheckRun is the repository's check run with the ID, or ErrNotFound (also
// for another repository's run).
func (r *Reader) CheckRun(ctx context.Context, v Viewer, repoID, id int64) (CheckRun, error) {
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return CheckRun{}, err
	}
	runs, err := e.checkRuns(ctx, CheckRunFilter{All: true}, `c.repo_id = ? AND c.id = ?`, repoID, id)
	if err != nil {
		return CheckRun{}, err
	}
	if len(runs) == 0 {
		return CheckRun{}, fmt.Errorf("%w: check run %d", ErrNotFound, id)
	}
	return runs[0], nil
}

// CheckRunsForRef lists the check runs on a commit of the repository,
// newest first (believed, docs/domain-checks.md C10), from its
// MaxSuitesForRef newest suites.
func (r *Reader) CheckRunsForRef(ctx context.Context, v Viewer, repoID int64, sha string, f CheckRunFilter) ([]CheckRun, error) {
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return nil, err
	}
	return e.checkRuns(ctx, f, `c.repo_id = ? AND c.head_sha = ? AND c.suite_id IN
		(SELECT s.id FROM check_suites s WHERE s.repo_id = ? AND s.head_sha = ? ORDER BY s.id DESC LIMIT ?)`,
		repoID, sha, repoID, sha, MaxSuitesForRef)
}

// CheckRunsForSuite lists a suite's check runs, newest first; f.AppID is
// ignored (the operation has no app_id). An unknown suite is ErrNotFound.
func (r *Reader) CheckRunsForSuite(ctx context.Context, v Viewer, repoID, suiteID int64, f CheckRunFilter) ([]CheckRun, error) {
	if _, err := r.CheckSuite(ctx, v, repoID, suiteID); err != nil {
		return nil, err
	}
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return nil, err
	}
	f.AppID = 0
	return e.checkRuns(ctx, f, `c.repo_id = ? AND c.suite_id = ?`, repoID, suiteID)
}

// CheckSuite is the repository's check suite with the ID, or ErrNotFound.
func (r *Reader) CheckSuite(ctx context.Context, v Viewer, repoID, id int64) (CheckSuite, error) {
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return CheckSuite{}, err
	}
	var s CheckSuite
	var app int64
	var created, updated string
	err = e.db.QueryRowContext(ctx, `SELECT id, repo_id, app_id, head_sha, created_at, updated_at FROM check_suites WHERE repo_id = ? AND id = ?`,
		repoID, id).Scan(&s.ID, &s.RepoID, &app, &s.HeadSHA, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return CheckSuite{}, fmt.Errorf("%w: check suite %d", ErrNotFound, id)
	}
	if err != nil {
		return CheckSuite{}, scanErr(err)
	}
	if s.App, err = e.app(ctx, app, map[int64]orgproj.App{}); err != nil {
		return CheckSuite{}, err
	}
	if s.CreatedAt, err = parseTime(created, "check suite created_at", s.ID); err != nil {
		return CheckSuite{}, err
	}
	if s.UpdatedAt, err = parseTime(updated, "check suite updated_at", s.ID); err != nil {
		return CheckSuite{}, err
	}
	return s, nil
}

// CheckAnnotation is one of a run's annotations.
type CheckAnnotation struct {
	Path                   string
	StartLine, EndLine     int
	StartColumn, EndColumn *int
	Level                  prdomain.AnnotationLevel
	Message                string
	Title, RawDetails      *string
}

// CheckRunAnnotations lists a run's annotations in the order its events
// gave them (believed, C10). An unknown run is ErrNotFound.
func (r *Reader) CheckRunAnnotations(ctx context.Context, v Viewer, repoID, runID int64) ([]CheckAnnotation, error) {
	if _, err := r.CheckRun(ctx, v, repoID, runID); err != nil {
		return nil, err
	}
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return nil, err
	}
	return queryAll(ctx, e.db, func(rows *sql.Rows) (CheckAnnotation, error) {
		var a CheckAnnotation
		var sc, ec sql.NullInt64
		var level string
		var title, raw sql.NullString
		err := rows.Scan(&a.Path, &a.StartLine, &a.EndLine, &sc, &ec, &level, &a.Message, &title, &raw)
		a.StartColumn, a.EndColumn = optionalInt(sc), optionalInt(ec)
		a.Level, a.Title, a.RawDetails = prdomain.AnnotationLevel(level), optional(title), optional(raw)
		return a, scanErr(err)
	}, `SELECT path, start_line, end_line, start_column, end_column, level, message, title, raw_details
		FROM check_annotations WHERE run_id = ? ORDER BY pos`, runID)
}

func optionalInt(n sql.NullInt64) *int {
	if !n.Valid {
		return nil
	}
	i := int(n.Int64)
	return &i
}

// CheckRunPulls are a run's pull_requests: the open pull requests of its
// repository, not from a fork, whose head as read now is the run's commit,
// by number (believed: the operations say a fork's head isn't detected).
func (r *Reader) CheckRunPulls(ctx context.Context, v Viewer, run CheckRun) ([]Pull, error) {
	e, err := r.checkEnv(ctx, v, run.RepoID)
	if err != nil {
		return nil, err
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (pullRow, error) { return scanPull(rows.Scan) },
		`SELECT `+pullColumns+` `+pullFrom+` WHERE `+orgproj.RepoVisible+` AND p.repo_id = ? AND p.head_repo_id IS p.repo_id
		AND i.state = 'open' AND (`+shownHeadSHA+`) = ? ORDER BY p.number`,
		orgproj.AccessKey(ctx, e.v), run.RepoID, run.HeadSHA)
	if err != nil {
		return nil, err
	}
	out := make([]Pull, 0, len(rows))
	for _, x := range rows {
		p, err := e.pull(ctx, x)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}
