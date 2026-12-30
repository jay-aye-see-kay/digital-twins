package prproj

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// The workflow files of a repository's default branch (card 310,
// docs/actions.md#which-workflows-there-are). A workflow is there once the branch has its
// file, or a run names it. The tick only notes which blob each file is: what a file says
// is read when somebody asks (read_workflow_files.go), so that no file can fail a tick.

// workflowFileFeature has only tables: the workflow_files system writes their rows.
func workflowFileFeature() feature {
	return feature{Name: "workflow files", Tables: []string{
		// A workflow whose file is or was on the default branch: the file as the
		// branch last had it, when the branch last changed it, and when it went, NULL
		// while it is there.
		`CREATE TABLE workflow_files (
		workflow_id INTEGER PRIMARY KEY REFERENCES workflows (id) ON DELETE CASCADE,
		blob_sha TEXT NOT NULL REFERENCES git_blobs (sha) ON DELETE NO ACTION,
		changed_at TEXT NOT NULL,
		gone_at TEXT
	) STRICT`,
		// The default branch's tip that workflow_files was made from.
		`CREATE TABLE workflow_tips (
		repo_id INTEGER PRIMARY KEY REFERENCES repos (id) ON DELETE CASCADE,
		tip_sha TEXT
	) STRICT`,
	}}
}

// workflowDir is where a repository's workflow files are, and workflowPath what one is
// called: directly in it, and ending in .yml or .yaml (GitHub's docs).
const workflowDir = ".github/workflows/"

var workflowPath = regexp.MustCompile(`^\.github/workflows/[^/]+\.ya?ml$`)

// runWorkflowFiles is the workflow_files system. It runs after every system that moves a
// ref, and looks at the repositories whose default branch isn't where it was: what the
// event did to it doesn't matter.
func runWorkflowFiles(ctx context.Context, tx projection.Tx, ev eventlog.Event) error {
	if _, settings := ev.Payload.(orgdomain.RepoSettingsChanged); !settings && !prdomain.MovesRefs(ev.Payload) {
		return nil
	}
	type moved struct {
		repo int64
		tip  sql.NullString
	}
	repos, err := queryAll(ctx, tx, func(r *sql.Rows) (moved, error) {
		var x moved
		return x, scanErr(r.Scan(&x.repo, &x.tip))
	}, `SELECT r.id, b.tip_sha FROM repos r LEFT JOIN git_branches b ON b.repo_id = r.id AND b.name = r.default_branch
		LEFT JOIN workflow_tips t ON t.repo_id = r.id WHERE b.tip_sha IS NOT t.tip_sha ORDER BY r.id`)
	if err != nil {
		return err
	}
	for _, r := range repos {
		if err := noteWorkflowFiles(ctx, tx, ev, r.repo, r.tip.String); err != nil {
			return err
		}
		if err := exec(ctx, tx, `INSERT INTO workflow_tips (repo_id, tip_sha) VALUES (?, ?)
			ON CONFLICT (repo_id) DO UPDATE SET tip_sha = excluded.tip_sha`, r.repo, r.tip); err != nil {
			return err
		}
	}
	return nil
}

// noteWorkflowFiles makes a repository's workflow_files what a commit has, "" for none.
func noteWorkflowFiles(ctx context.Context, tx projection.Tx, ev eventlog.Event, repo int64, tip string) error {
	type file struct{ path, blob string }
	files, err := queryAll(ctx, tx, func(r *sql.Rows) (file, error) {
		var f file
		return f, scanErr(r.Scan(&f.path, &f.blob))
	}, `SELECT path, blob_sha FROM git_files WHERE repo_id = ? AND sha = ? AND path > ? AND path < ? AND mode IN (?, ?) ORDER BY path`,
		repo, tip, workflowDir, workflowDir+"\U0010FFFF", string(gitmodel.ModeFile), string(gitmodel.ModeExec))
	if err != nil {
		return err
	}
	there := map[string]bool{}
	for _, f := range files {
		if !workflowPath.MatchString(f.path) {
			continue
		}
		there[f.path] = true
		if err := addWorkflow(ctx, tx, repo, f.path, f.path, ids.Child(ev.Seq, len(there)), ts(ev)); err != nil {
			return err
		}
		if err := exec(ctx, tx, `INSERT INTO workflow_files (workflow_id, blob_sha, changed_at)
			SELECT id, ?, ? FROM workflows WHERE repo_id = ? AND path = ?
			ON CONFLICT (workflow_id) DO UPDATE SET blob_sha = excluded.blob_sha, changed_at = excluded.changed_at, gone_at = NULL
				WHERE blob_sha <> excluded.blob_sha OR gone_at IS NOT NULL`, f.blob, ts(ev), repo, f.path); err != nil {
			return err
		}
	}
	had, err := queryAll(ctx, tx, func(r *sql.Rows) (struct {
		id   int64
		path string
	}, error) {
		var x struct {
			id   int64
			path string
		}
		return x, scanErr(r.Scan(&x.id, &x.path))
	}, `SELECT w.id, w.path FROM workflow_files f JOIN workflows w ON w.id = f.workflow_id WHERE w.repo_id = ? AND f.gone_at IS NULL ORDER BY w.id`, repo)
	if err != nil {
		return err
	}
	for _, w := range had {
		if there[w.path] {
			continue
		}
		if err := execOne(ctx, tx, `UPDATE workflow_files SET changed_at = ?, gone_at = ? WHERE workflow_id = ?`, ts(ev), ts(ev), w.id); err != nil {
			return err
		}
	}
	return nil
}

// addWorkflow adds a workflow to a repository, if it hasn't the path yet. Its ID is the
// one asked for, or, where an event has added more than it has children for
// (ids.ChildrenPerSequence), the next one free: so IDs always rise.
func addWorkflow(ctx context.Context, tx projection.Tx, repo int64, path, name string, id int64, at string) error {
	if err := exec(ctx, tx, `INSERT INTO workflows (id, repo_id, path, name, created_at)
		SELECT max(?, (SELECT COALESCE(max(id), 0) + 1 FROM workflows)), ?, ?, ?, ?
		WHERE NOT EXISTS (SELECT 1 FROM workflows WHERE repo_id = ? AND path = ?)`, id, repo, path, name, at, repo, path); err != nil {
		return fmt.Errorf("workflow %s: %w", path, err)
	}
	return nil
}
