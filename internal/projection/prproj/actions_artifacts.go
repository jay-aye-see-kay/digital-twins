package prproj

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The artifacts of workflow runs (card 331, docs/actions.md#artifacts). The bytes are the
// blob store's.

func actionsArtifactsFeature() feature {
	return feature{
		Name: "Actions artifacts",
		Tables: []string{
			// What a run's jobs left, in any attempt, until it is deleted. id is
			// ids.Child(sequence, i) of the report that told it. One that has expired
			// stays, and is read as expired.
			`CREATE TABLE workflow_artifacts (
		id INTEGER PRIMARY KEY,
		suite_id INTEGER NOT NULL REFERENCES check_suites (id) ON DELETE CASCADE,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		attempt INTEGER NOT NULL, -- the run's, of the job that left it
		name TEXT NOT NULL,
		digest TEXT NOT NULL,
		size INTEGER NOT NULL,
		created_at TEXT NOT NULL,
		expires_at TEXT NOT NULL
	) STRICT`,
			`CREATE INDEX workflow_artifacts_by_suite ON workflow_artifacts (suite_id, id)`,
			`CREATE INDEX workflow_artifacts_by_repo ON workflow_artifacts (repo_id, id)`,
		},
		Writes: map[eventlog.Type]projection.Write{
			prdomain.TypeWorkflowArtifactDeleted: projection.Unchecked(applyWorkflowArtifactDeleted),
		},
		Bumps: map[eventlog.Type]rule{
			prdomain.TypeWorkflowArtifactDeleted: none(projection.Believed, "an artifact is no part of the run, its suite or a pull request"),
		},
	}
}

// reportArtifacts records the artifacts in a report on a job.
func reportArtifacts(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.CheckRunUpdated) error {
	if len(p.Artifacts) == 0 {
		return nil
	}
	// The days are the repository's as the artifact is uploaded: a later change of the
	// setting is for later artifacts (believed, V16).
	var repo int64
	if err := tx.QueryRowContext(ctx, `SELECT s.repo_id FROM check_runs c JOIN check_suites s ON s.id = c.suite_id WHERE c.id = ?`, p.Run).Scan(&repo); err != nil {
		return fmt.Errorf("the repository of job %d: %w", p.Run, err)
	}
	settings, err := orgproj.ActionsSettingsOf(ctx, tx, repo)
	if err != nil {
		return err //nolint:wrapcheck // it names the repository
	}
	for i, a := range p.Artifacts {
		ref := a.Ref()
		if err := execOne(ctx, tx, `INSERT INTO workflow_artifacts (id, suite_id, repo_id, attempt, name, digest, size, created_at, expires_at)
			SELECT ?, s.id, s.repo_id, c.attempt, ?, ?, ?, ?, ? FROM check_runs c JOIN check_suites s ON s.id = c.suite_id WHERE c.id = ?`,
			ids.Child(ev.Seq, i+1), a.Name, ref.Digest.String(), ref.Size, ts(ev), projection.FormatTime(ev.At.Add(a.Kept(settings.RetentionDays))), p.Run); err != nil {
			return err
		}
	}
	return nil
}

func applyWorkflowArtifactDeleted(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.WorkflowArtifactDeleted) error {
	return execOne(ctx, tx, `DELETE FROM workflow_artifacts WHERE id = ?`, p.Artifact)
}

// Artifact is an artifact of a workflow run.
type Artifact struct {
	ID     int64
	Name   string
	Digest digest.Digest // of its archive, as is Size
	Size   int64
	// ExpiresAt is when it can't be downloaded any more (Expired).
	CreatedAt, ExpiresAt time.Time
	// Run is the workflow run it is of, in its latest attempt, with that run's commit and
	// branch or tag.
	Run        WorkflowRun
	HeadSHA    string
	HeadBranch *string

	suite int64
}

// Expired is whether its time is up.
func (a Artifact) Expired(now time.Time) bool { return !now.Before(a.ExpiresAt) }

// NodeID is the artifact's node ID, in the old format, as the description's example has it.
func (a Artifact) NodeID() string { return ids.LegacyNode("Artifact", a.ID) }

// ArtifactFilter is which of a repository's artifacts a list has. The zero value keeps all.
type ArtifactFilter struct {
	// Run is a workflow run's ID, ErrNotFound if the repository hasn't it.
	Run int64
	// Name is compared exactly.
	Name string
}

const (
	artifactColumns = `a.id, a.suite_id, a.name, a.digest, a.size, a.created_at, a.expires_at, s.head_sha, s.head_branch`
	artifactFrom    = `FROM workflow_artifacts a JOIN check_suites s ON s.id = a.suite_id`
)

func scanArtifact(scan func(dest ...any) error) (Artifact, error) {
	var a Artifact
	var created, expires string
	var branch sql.NullString
	if err := scan(&a.ID, &a.suite, &a.Name, &a.Digest, &a.Size, &created, &expires, &a.HeadSHA, &branch); err != nil {
		return a, scanErr(err)
	}
	a.HeadBranch = optional(branch)
	var err [2]error
	a.CreatedAt, err[0] = parseTime(created, "artifact created_at", a.ID)
	a.ExpiresAt, err[1] = parseTime(expires, "artifact expires_at", a.ID)
	return a, errors.Join(err[:]...)
}

// Artifacts lists a repository's artifacts, those a filter keeps, in the order they were
// made, newest first unless oldest.
func (r *Reader) Artifacts(ctx context.Context, v Viewer, repoID int64, f ArtifactFilter, oldest bool, page projection.PageArgs) (projection.Paged[Artifact], error) {
	none := projection.Paged[Artifact]{}
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return none, err
	}
	where, args := []string{`a.repo_id = ?`}, []any{repoID}
	if f.Run != 0 {
		suite, err := e.suiteOfRun(ctx, repoID, f.Run)
		if err != nil {
			return none, err
		}
		where, args = append(where, `a.suite_id = ?`), append(args, suite)
	}
	if f.Name != "" {
		where, args = append(where, `a.name = ?`), append(args, f.Name)
	}
	list, err := projection.Paginate(ctx, e.db, projection.Spec[Artifact]{
		Select: artifactColumns, From: artifactFrom, Where: where, Args: args,
		ID: `a.id`, Descending: !oldest, Page: page, Scan: scanArtifact,
	})
	if err != nil {
		return none, fmt.Errorf("list artifacts: %w", err)
	}
	return list, e.runsOfArtifacts(ctx, list.Items)
}

// Artifact is the repository's artifact with the database ID, or ErrNotFound.
func (r *Reader) Artifact(ctx context.Context, v Viewer, repoID, id int64) (Artifact, error) {
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return Artifact{}, err
	}
	list, err := r.artifactsWhere(ctx, `a.repo_id = ? AND a.id = ?`, repoID, id)
	if err == nil && len(list) == 0 {
		err = fmt.Errorf("%w: artifact %d", ErrNotFound, id)
	}
	if err != nil {
		return Artifact{}, err
	}
	return list[0], e.runsOfArtifacts(ctx, list)
}

// ArtifactFile is an artifact by its ID, without its run, or ErrNotFound. It asks nobody who
// is reading: whoever has a link to it was let have it (docs/actions.md#artifacts), and an
// operation asks Artifact first.
func (r *Reader) ArtifactFile(ctx context.Context, id int64) (Artifact, error) {
	list, err := r.artifactsWhere(ctx, `a.id = ?`, id)
	if err == nil && len(list) == 0 {
		err = fmt.Errorf("%w: artifact %d", ErrNotFound, id)
	}
	if err != nil {
		return Artifact{}, err
	}
	return list[0], nil
}

func (r *Reader) artifactsWhere(ctx context.Context, cond string, args ...any) ([]Artifact, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read artifacts: %w", err)
	}
	return queryAll(ctx, db, func(rows *sql.Rows) (Artifact, error) { return scanArtifact(rows.Scan) },
		`SELECT `+artifactColumns+` `+artifactFrom+` WHERE `+cond+` ORDER BY a.id`, args...)
}

// runsOfArtifacts gives each its workflow run, as the viewer reads it.
func (e *env) runsOfArtifacts(ctx context.Context, list []Artifact) error {
	suites := make([]int64, len(list))
	for i, a := range list {
		suites[i] = a.suite
	}
	runs, err := e.workflowRuns(ctx, suites, latestAttempt)
	if err != nil {
		return err
	}
	for i := range list {
		list[i].Run = *runs[list[i].suite]
	}
	return nil
}

// ArtifactsOfRunOf are the artifacts of the workflow run that a job is of, in any attempt,
// the newest first, without their run. It asks nobody who is reading: it is for the job's
// own runner (docs/actions.md#artifacts), which GitHub gives them in a protocol of its own.
func (r *Reader) ArtifactsOfRunOf(ctx context.Context, job int64) ([]Artifact, error) {
	list, err := r.artifactsWhere(ctx, `a.suite_id = (SELECT c.suite_id FROM check_runs c WHERE c.id = ? AND c.job IS NOT NULL)`, job)
	slices.Reverse(list)
	return list, err
}
