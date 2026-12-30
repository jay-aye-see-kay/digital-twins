// Package consistproj is the projection module of the consistency settings
// (card 023): one row, the settings in force, from consistdomain's events.
// Other modules' systems read it in the tick of the event a setting delays
// (prproj's updated_at and mergeable systems), and so does the webhook outbox, so
// a delay is fixed when the event happens.
package consistproj

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/consistdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// ErrPayload means an event's payload isn't the type registered for its
// type, which the log prevents.
var ErrPayload = errors.New("unexpected payload type")

// New returns the consistency settings' module.
func New() projection.Module {
	return projection.Module{
		Name: "consistency", Payloads: []eventlog.Payload{consistdomain.ConsistencySet{}}, Schema: schema(),
		Check: func(_ projection.DB, ev eventlog.Event) error { return consistdomain.Check(ev) }, Apply: apply,
	}
}

// schema is one row, consistdomain.Default until set.
func schema() []string {
	def := consistdomain.Default()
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

func apply(tx projection.Tx, ev eventlog.Event) error {
	ctx := tx.Context()
	p, ok := ev.Payload.(consistdomain.ConsistencySet)
	if !ok {
		return fmt.Errorf("%w: %T for %s", ErrPayload, ev.Payload, ev.Type())
	}
	s, err := Load(ctx, tx)
	if err != nil {
		return err
	}
	s = p.Apply(s)
	if _, err := tx.ExecContext(ctx, `UPDATE consistency SET updated_at_delay = ?, mergeable_delay = ?, mergeable_push_delay = ?, push_visibility_delay = ?, search_delay = ?, issue_lists_exclude_pulls = ?, anonymous_cache = ?, webhook_delay = ?, events_delay = ?, repo_setup_delay = ?, workflow_run_delay = ? WHERE id = 1`,
		s.UpdatedAtDelay, s.MergeableDelay, s.MergeablePushDelay, s.PushVisibilityDelay, s.SearchDelay, s.IssueListsExcludePulls, s.AnonymousCache, s.WebhookDelay, s.EventsDelay, s.RepoSetupDelay, s.WorkflowRunDelay); err != nil {
		return fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	return nil
}

// rowQuerier is a transaction or a read.
type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Load reads the settings in force: in a tick, the ones the event is under.
// Without this module in the projection it fails.
func Load(ctx context.Context, q rowQuerier) (consistdomain.Settings, error) {
	var s consistdomain.Settings
	err := q.QueryRowContext(ctx, `SELECT updated_at_delay, mergeable_delay, mergeable_push_delay, push_visibility_delay, search_delay, issue_lists_exclude_pulls, anonymous_cache, webhook_delay, events_delay, repo_setup_delay, workflow_run_delay FROM consistency WHERE id = 1`).
		Scan(&s.UpdatedAtDelay, &s.MergeableDelay, &s.MergeablePushDelay, &s.PushVisibilityDelay, &s.SearchDelay, &s.IssueListsExcludePulls, &s.AnonymousCache, &s.WebhookDelay, &s.EventsDelay, &s.RepoSetupDelay, &s.WorkflowRunDelay)
	if err != nil {
		return s, fmt.Errorf("%w: consistency settings: %w", projection.ErrDatabase, err)
	}
	return s, nil
}

// Reader reads the settings.
type Reader struct{ p *projection.Projection }

// NewReader returns a reader over p.
func NewReader(p *projection.Projection) *Reader { return &Reader{p: p} }

// Settings returns the settings in force at the clock's now.
func (r *Reader) Settings(ctx context.Context) (consistdomain.Settings, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return consistdomain.Settings{}, fmt.Errorf("read consistency: %w", err)
	}
	return Load(ctx, db)
}
