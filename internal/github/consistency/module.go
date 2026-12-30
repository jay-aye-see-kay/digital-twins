package consistency

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Module returns the consistency settings' module.
func Module() statedb.Module {
	return statedb.Module{
		Name: "consistency", Schema: schema(),
		Writes: []statedb.Change{statedb.Checked(checkSet, applySet)},
	}
}

// schema is one row, Default until set.
func schema() []string {
	def := Default()
	return []string{
		`CREATE TABLE consistency (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			updated_at_delay INTEGER NOT NULL,
			mergeable_delay INTEGER NOT NULL,
			mergeable_push_delay INTEGER NOT NULL,
			push_visibility_delay INTEGER NOT NULL,
			-- seconds an opened issue takes to reach the search index (card 098)
			search_delay INTEGER NOT NULL,
			-- 1 leaves pull requests out of REST's issue lists (card 093)
			issue_lists_exclude_pulls INTEGER NOT NULL,
			-- seconds the shared cache answers an anonymous read again
			anonymous_cache INTEGER NOT NULL,
			-- seconds after its cause a webhook delivery is due (card 190)
			webhook_delay INTEGER NOT NULL,
			-- seconds after its cause an event reaches the events feed (card 265)
			events_delay INTEGER NOT NULL,
			-- seconds GitHub takes to finish creating a repository (card 281)
			repo_setup_delay INTEGER NOT NULL,
			-- seconds after its cause a workflow run comes (card 346)
			workflow_run_delay INTEGER NOT NULL
		) STRICT`,
		`INSERT INTO consistency (id, updated_at_delay, mergeable_delay, mergeable_push_delay, push_visibility_delay, search_delay, issue_lists_exclude_pulls, anonymous_cache, webhook_delay, events_delay, repo_setup_delay, workflow_run_delay) VALUES (1, 0, 0, 0, 0, 0, 0, 0, 0, 0, ` + strconv.Itoa(def.RepoSetupDelay) + `, 0)`,
	}
}

func checkSet(_ statedb.DB, w write.Write, p ConsistencySet) error {
	if w.Actor != write.HarnessActor {
		return fmt.Errorf("%w: only the harness (%q) sets consistency, not %q", write.ErrNotAllowed, write.HarnessActor, w.Actor)
	}
	return p.Validate()
}

func applySet(tx statedb.Tx, _ write.Write, p ConsistencySet) {
	s := p.Apply(statedb.Must(Load(tx.Context(), tx)))
	tx.Exec(`UPDATE consistency SET updated_at_delay = ?, mergeable_delay = ?, mergeable_push_delay = ?, push_visibility_delay = ?, search_delay = ?, issue_lists_exclude_pulls = ?, anonymous_cache = ?, webhook_delay = ?, events_delay = ?, repo_setup_delay = ?, workflow_run_delay = ? WHERE id = 1`,
		s.UpdatedAtDelay, s.MergeableDelay, s.MergeablePushDelay, s.PushVisibilityDelay, s.SearchDelay, s.IssueListsExcludePulls, s.AnonymousCache, s.WebhookDelay, s.EventsDelay, s.RepoSetupDelay, s.WorkflowRunDelay)
}

// rowQuerier is a transaction or a read.
type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Load reads the settings in force: in a write, the ones the write is under.
// Without this module in the state it fails.
func Load(ctx context.Context, q rowQuerier) (Settings, error) {
	var s Settings
	err := q.QueryRowContext(ctx, `SELECT updated_at_delay, mergeable_delay, mergeable_push_delay, push_visibility_delay, search_delay, issue_lists_exclude_pulls, anonymous_cache, webhook_delay, events_delay, repo_setup_delay, workflow_run_delay FROM consistency WHERE id = 1`).
		Scan(&s.UpdatedAtDelay, &s.MergeableDelay, &s.MergeablePushDelay, &s.PushVisibilityDelay, &s.SearchDelay, &s.IssueListsExcludePulls, &s.AnonymousCache, &s.WebhookDelay, &s.EventsDelay, &s.RepoSetupDelay, &s.WorkflowRunDelay)
	if err != nil {
		return s, fmt.Errorf("%w: consistency settings: %w", statedb.ErrDatabase, err)
	}
	return s, nil
}

// Reader reads the settings.
type Reader struct{ p *statedb.State }

// NewReader returns a reader over p.
func NewReader(p *statedb.State) *Reader { return &Reader{p: p} }

// Settings returns the settings in force at the clock's now.
func (r *Reader) Settings(ctx context.Context) (Settings, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return Settings{}, fmt.Errorf("read consistency: %w", err)
	}
	return Load(ctx, db)
}
