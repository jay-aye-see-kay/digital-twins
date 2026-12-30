package orgproj

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// The harness's switch of the workflow runs that the twin starts by itself
// (docs/actions.md#the-switch).

func runSwitchFeature() feature {
	return feature{
		Name: "workflow runs' switch",
		Tables: []string{
			// What was said last of a repository, and without one of the whole twin.
			`CREATE TABLE run_switches (
			id INTEGER PRIMARY KEY, -- the repository's, 0 for the twin's
			repo_id INTEGER REFERENCES repos (id) ON DELETE CASCADE,
			starts INTEGER NOT NULL CHECK (starts IN (0, 1)),
			CHECK (id = COALESCE(repo_id, 0))
		) STRICT`,
		},
		Writes: map[eventlog.Type]projection.Write{
			orgdomain.TypeWorkflowRunsSet: projection.Checked(checkWorkflowRunsSet, applyWorkflowRunsSet),
		},
		Bumps: map[eventlog.Type]rule{
			orgdomain.TypeWorkflowRunsSet: none("the harness's setting, not GitHub's"),
		},
	}
}

func checkWorkflowRunsSet(db projection.DB, ev eventlog.Event, p orgdomain.WorkflowRunsSet) error {
	if ev.Actor != orgdomain.HarnessActor {
		return fmt.Errorf("%w: only the harness (%q) says whether the twin starts workflow runs, not %q", eventlog.ErrNotAllowed, orgdomain.HarnessActor, ev.Actor)
	}
	if p.Repo == "" {
		return nil
	}
	_, err := InRepo(db, ev, p.Repo)
	return err
}

func applyWorkflowRunsSet(_ context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.WorkflowRunsSet) error {
	if p.Repo == "" {
		tx.Exec(`INSERT INTO run_switches (id, starts) VALUES (0, ?) ON CONFLICT DO UPDATE SET starts = excluded.starts`, p.Start)
		return nil
	}
	switchRuns(tx, p.Repo, p.Start)
	return nil
}

func switchRuns(tx projection.Tx, repo string, start bool) {
	tx.Exec(`INSERT INTO run_switches (id, repo_id, starts) SELECT r.id, r.id AS repo, ? FROM repos r WHERE full_name_key = ? ON CONFLICT DO UPDATE SET starts = excluded.starts`, start, key(repo))
}

// StartsRuns says whether the twin starts workflow runs in a repository by itself: where GitHub
// Actions is on, as the harness said last of the repository, or else of them all, but for a
// fork's, as on GitHub "Workflows don't run in forked repositories by default".
func StartsRuns(db projection.DB, repo int64) (starts bool) {
	on, err := actionsPermissionsOf(db.Context(), db, repo)
	if err != nil || !on.Enabled {
		return false // there is no such repository, or GitHub makes none (docs/actions-config.md#whether-actions-is-on)
	}
	db.Get(`SELECT COALESCE((SELECT starts FROM run_switches WHERE id = r.id), COALESCE((SELECT starts FROM run_switches WHERE id = 0), 1) AND NOT r.fork) FROM repos r WHERE r.id = ?`, []any{repo}, &starts)
	return starts
}

// RunSwitches are what the harness said of starting runs: of the whole twin, and of the
// repositories it named, by name.
func RunSwitches(db projection.DB) (starts bool, repos map[string]bool) {
	starts, repos = true, map[string]bool{}
	db.Get(`SELECT starts FROM run_switches WHERE id = 0`, nil, &starts)
	type named struct {
		repo   string
		starts bool
	}
	for _, r := range projection.All(db, func(r *sql.Rows) (n named, err error) { return n, r.Scan(&n.repo, &n.starts) },
		`SELECT o.login || '/' || r.name, s.starts FROM run_switches s JOIN repos r ON r.id = s.repo_id JOIN actors o ON o.id = r.owner_id ORDER BY s.id`) {
		repos[r.repo] = r.starts
	}
	return starts, repos
}
