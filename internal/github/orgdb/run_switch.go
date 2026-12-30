package orgdb

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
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
		Writes: map[write.Type]statedb.Change{
			orgdomain.TypeWorkflowRunsSet: statedb.Checked(checkWorkflowRunsSet, applyWorkflowRunsSet),
		},
		Bumps: map[write.Type]rule{
			orgdomain.TypeWorkflowRunsSet: none("the harness's setting, not GitHub's"),
		},
	}
}

func checkWorkflowRunsSet(db statedb.DB, w write.Write, p orgdomain.WorkflowRunsSet) error {
	if w.Actor != orgdomain.HarnessActor {
		return fmt.Errorf("%w: only the harness (%q) says whether the twin starts workflow runs, not %q", write.ErrNotAllowed, orgdomain.HarnessActor, w.Actor)
	}
	if p.Repo == "" {
		return nil
	}
	_, err := InRepo(db, w, p.Repo)
	return err
}

func applyWorkflowRunsSet(_ context.Context, tx statedb.Tx, _ write.Write, p orgdomain.WorkflowRunsSet) error {
	if p.Repo == "" {
		tx.Exec(`INSERT INTO run_switches (id, starts) VALUES (0, ?) ON CONFLICT DO UPDATE SET starts = excluded.starts`, p.Start)
		return nil
	}
	tx.Exec(`INSERT INTO run_switches (id, repo_id, starts) SELECT r.id, r.id AS repo, ? FROM repos r WHERE full_name_key = ? ON CONFLICT DO UPDATE SET starts = excluded.starts`, p.Start, key(p.Repo))
	return nil
}

// StartsRuns says whether the twin starts workflow runs in a repository by itself: where GitHub
// Actions is on, as the harness said last of the repository, or else of them all, but for a
// fork's, as on GitHub "Workflows don't run in forked repositories by default".
func StartsRuns(db statedb.DB, repo int64) (starts bool) {
	on, err := actionsPermissionsOf(db.Context(), db, repo)
	if err != nil || !on.Enabled {
		return false // there is no such repository, or GitHub makes none (docs/actions-config.md#whether-actions-is-on)
	}
	db.Get(`SELECT COALESCE((SELECT starts FROM run_switches WHERE id = r.id), COALESCE((SELECT starts FROM run_switches WHERE id = 0), 1) AND NOT r.fork) FROM repos r WHERE r.id = ?`, []any{repo}, &starts)
	return starts
}

// RunSwitches are what the harness said of starting runs: of the whole twin, and of the
// repositories it named, by name.
func RunSwitches(db statedb.DB) (starts bool, repos map[string]bool) {
	starts, repos = true, map[string]bool{}
	db.Get(`SELECT starts FROM run_switches WHERE id = 0`, nil, &starts)
	type named struct {
		repo   string
		starts bool
	}
	for _, r := range statedb.All(db, func(r *sql.Rows) (n named, err error) { return n, r.Scan(&n.repo, &n.starts) },
		`SELECT o.login || '/' || r.name, s.starts FROM run_switches s JOIN repos r ON r.id = s.repo_id JOIN actors o ON o.id = r.owner_id ORDER BY s.id`) {
		repos[r.repo] = r.starts
	}
	return starts, repos
}
