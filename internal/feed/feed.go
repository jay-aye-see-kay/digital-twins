// Package feed derives the events feed (GET /repos/{owner}/{repo}/events and its
// siblings; docs/events-feed.md) from the event log: the same notices that
// webhooks are made from (webhook.Stream), of the kinds in kinds.go.
//
// An item is an effect, so it isn't an event. The Feed works each one out with the
// event that causes it, and has it as a row, frozen. Who sees which, and for how long, is decided as it is read
// (internal/github/rest/service_events.go).
//
// Rendering is internal/github/rest's, behind Renderer, so that an item's
// objects are the ones REST serves.
package feed

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/consistproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// ErrItems means one event makes more items than it has IDs for.
var ErrItems = errors.New("too many items in the events feed for one event")

// GitHub's limits on every feed, from its docs (docs/events-feed.md#reading-it):
// how far back one goes, and how many events it has.
const (
	Window = 30 * 24 * time.Hour
	Limit  = 300
)

// Entry is what an item is rendered from.
type Entry struct {
	webhook.Announced
	// ID is the item's own, and Type its GitHub event type.
	ID   int64
	Type string
}

// Rendered is what a Renderer makes of an entry: what the feeds find it by, and
// the whole item as JSON.
type Rendered struct {
	// Actor is the login and ActorID the account's ID of who did it.
	Actor   string
	ActorID int64
	// Org is the ID of the organisation the repository is in, 0 for a user's.
	Org int64
	// Public is whether the repository was public as it happened.
	Public bool
	// Bodies are the item in each REST API version, by the version's name.
	Bodies map[string]json.RawMessage
}

// Renderer makes items (rest.NewFeedItems). It must be a pure function of what it
// is given: no clock, no random source, no request.
type Renderer interface {
	// RenderItem is the item, or ok false for one the twin can't make as GitHub
	// would, which is left out (docs/events-feed.md#open-questions). An error is a
	// bug, and breaks the twin.
	RenderItem(ctx context.Context, w webhook.World, e Entry) (r Rendered, ok bool, err error)
}

// Item is one event of the feed, frozen when it was caused. One that was read has no Bodies
// (Feed.Bodies).
type Item struct {
	Rendered
	ID   int64
	Type string
	At   time.Time
	// Visible is when the feeds first have it: At, or later by the consistency
	// setting events_delay.
	Visible time.Time
	// Repo is the ID of the repository it is about.
	Repo int64
}

// Module is where the items are, of any twin, whether it has a Feed that makes some or not.
func Module() projection.Module {
	return projection.Module{Name: "feed", Schema: []string{
		`CREATE TABLE feed_items (
			id INTEGER PRIMARY KEY,
			type TEXT NOT NULL,
			at TEXT NOT NULL,
			visible TEXT NOT NULL,
			repo INTEGER NOT NULL,
			org INTEGER NOT NULL,
			actor TEXT NOT NULL,
			actor_id INTEGER NOT NULL,
			public INTEGER NOT NULL
		) STRICT`,
		// An item's JSON in each version of the REST API.
		`CREATE TABLE feed_bodies (
			item INTEGER NOT NULL REFERENCES feed_items (id) ON DELETE CASCADE,
			version TEXT NOT NULL,
			body TEXT NOT NULL,
			PRIMARY KEY (item, version)
		) STRICT, WITHOUT ROWID`,
		`CREATE INDEX feed_items_at ON feed_items (at)`,
		`CREATE INDEX feed_items_repo ON feed_items (repo, id)`,
		`CREATE INDEX feed_items_org ON feed_items (org, id)`,
		`CREATE INDEX feed_items_actor ON feed_items (actor_id, id)`,
		`CREATE INDEX feed_items_alike ON feed_items (repo, org, actor_id, actor, public, id, visible)`,
	}}
}

// Feed makes the items that writes cause, and reads those that some feed can still show.
type Feed struct {
	state    *projection.Projection
	stream   *webhook.Stream
	world    webhook.World
	renderer Renderer
	settings *consistproj.Reader
	// floor is the feeds' window as the feed was made: an event before it can
	// never be read, as the clock only moves forward, so no item is made of it.
	floor time.Time
}

// New is the feed of a state that has its Module, of a twin whose clock begins at now: what a
// seed then has from before the window is left out unrendered,
// which is most of what loading an old one would otherwise render.
func New(proj *projection.Projection, world webhook.World, r Renderer, now time.Time) (*Feed, error) {
	f := &Feed{state: proj, world: world, renderer: r, settings: consistproj.NewReader(proj), floor: now.Add(-Window)}
	var err error
	if f.stream, err = webhook.NewStream(proj, world, sources()); err != nil {
		return nil, fmt.Errorf("events feed: %w", err)
	}
	return f, nil
}

// Around is engine.Config.Around: it makes the items that a write causes.
func (f *Feed) Around(tx projection.Tx, ev eventlog.Event) (after func() error, err error) {
	if ev.At.Before(f.floor) {
		return nil, nil //nolint:nilnil // nobody will see it
	}
	var made []Item
	rest, err := f.stream.Announce(ev, func(ctx context.Context, a webhook.Announced) error {
		i, ok, err := f.item(ctx, a, len(made)+1)
		if ok {
			made = append(made, i)
		}
		return err
	})
	if rest == nil {
		return nil, err //nolint:wrapcheck // the stream says what it is
	}
	return func() error {
		if err := rest(); err != nil {
			return err
		}
		return add(tx, made)
	}, nil
}

// item is what a notice makes, its cause's nth, if it makes one.
func (f *Feed) item(ctx context.Context, a webhook.Announced, n int) (i Item, ok bool, err error) {
	typ, ok := typeOf(a)
	if !ok {
		return i, false, nil
	}
	if n >= ids.ChildrenPerSequence {
		return i, false, fmt.Errorf("%w: event %d (%s)", ErrItems, a.Cause.Seq, a.Cause.Type())
	}
	e := Entry{ID: ids.Child(a.Cause.Seq, n), Type: typ, Announced: a}
	r, ok, err := f.renderer.RenderItem(ctx, f.world, e)
	if err != nil {
		return i, false, fmt.Errorf("events feed: %s: %w", typ, err)
	}
	if !ok {
		return i, false, nil
	}
	s, err := f.settings.Settings(ctx)
	if err != nil {
		return i, false, fmt.Errorf("events feed: %w", err)
	}
	at := a.Cause.At
	return Item{ID: e.ID, Type: typ, At: at, Visible: at.Add(time.Duration(s.EventsDelay) * time.Second), Repo: a.Repo, Rendered: r}, true, nil
}

// add has the state have the items that were just caused, and no more those that no feed can
// show, as the clock only moves forward: those from before the window, and those with Limit newer
// ones to be seen of the same repository, actor and visibility, which are in the same feeds for the
// same viewers, whatever becomes of either.
func add(tx projection.Tx, made []Item) error {
	for _, i := range made {
		tx.Exec(`INSERT INTO feed_items (id, type, at, visible, repo, org, actor, actor_id, public) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			i.ID, i.Type, projection.FormatTime(i.At), projection.FormatTime(i.Visible), i.Repo, i.Org, i.Actor, i.ActorID, i.Public)
		for version, body := range i.Bodies { // whose rows have no order
			tx.Exec(`INSERT INTO feed_bodies (item, version, body) VALUES (?, ?, ?)`, i.ID, version, string(body))
		}
		tx.ExecAll(`DELETE FROM feed_items WHERE at < ?`, projection.FormatTime(i.At.Add(-Window)))
		const alike = `repo = ?1 AND org = ?2 AND actor_id = ?3 AND actor = ?4 AND public = ?5 AND visible <= ?6`
		tx.ExecAll(`DELETE FROM feed_items WHERE `+alike+` AND id <= (SELECT id FROM feed_items WHERE `+alike+` ORDER BY id DESC LIMIT 1 OFFSET ?7)`,
			i.Repo, i.Org, i.ActorID, i.Actor, i.Public, projection.FormatTime(i.At), Limit)
	}
	return nil
}

// Of is which feed: a repository's, an organisation's or an actor's by its ID, or
// everybody's, and of that all or what was public as it happened.
type Of struct {
	Repo, Org, Actor int64
	Public           bool
}

// Seen are the newest Limit items that a feed read now may have, whoever reads it, newest
// first, of those with an ID below before, or for 0 of all.
func (f *Feed) Seen(ctx context.Context, of Of, before int64) ([]Item, error) {
	where, args := `visible <= `+projection.ReadNow+` AND at >= strftime('%Y-%m-%dT%H:%M:%SZ', `+projection.ReadNow+`, ?)`, []any{fmt.Sprintf("-%d seconds", Window/time.Second)}
	for column, id := range map[string]int64{`repo`: of.Repo, `org`: of.Org, `actor_id`: of.Actor} { // one at most
		if id != 0 {
			where, args = where+` AND `+column+` = ?`, append(args, id)
		}
	}
	if of.Public {
		where += ` AND public`
	}
	if before != 0 {
		where, args = where+` AND id < ?`, append(args, before)
	}
	db, err := f.state.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("events feed: %w", err)
	}
	items, err := projection.QueryAll(ctx, db, func(r *sql.Rows) (i Item, err error) {
		return i, r.Scan(&i.ID, &i.Type, projection.ScanTime(&i.At), projection.ScanTime(&i.Visible), &i.Repo, &i.Org, &i.Actor, &i.ActorID, &i.Public)
	}, `SELECT id, type, at, visible, repo, org, actor, actor_id, public FROM feed_items WHERE `+where+` ORDER BY id DESC LIMIT ?`, append(args, Limit)...)
	if err != nil {
		return nil, fmt.Errorf("events feed: %w", err)
	}
	return items, nil
}

// Bodies are items in one version of the REST API, in their order.
func (f *Feed) Bodies(ctx context.Context, items []Item, version string) ([]json.RawMessage, error) {
	list := make([]int64, len(items))
	for n, i := range items {
		list[n] = i.ID
	}
	ids, err := json.Marshal(list)
	if err != nil {
		return nil, fmt.Errorf("events feed: %w", err)
	}
	db, err := f.state.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("events feed: %w", err)
	}
	bodies, err := projection.QueryAll(ctx, db, func(r *sql.Rows) (body json.RawMessage, err error) {
		return body, r.Scan((*[]byte)(&body))
	}, `SELECT b.body FROM json_each(?) j CROSS JOIN feed_bodies b ON b.item = j.value AND b.version = ? ORDER BY j.key`, string(ids), version)
	if err != nil {
		return nil, fmt.Errorf("events feed: %w", err)
	}
	return bodies, nil
}
