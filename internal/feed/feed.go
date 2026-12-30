// Package feed derives the events feed (GET /repos/{owner}/{repo}/events and its
// siblings; docs/events-feed.md) from the event log: the same notices that
// webhooks are made from (webhook.Stream), of the kinds in kinds.go.
//
// An item is an effect, so it isn't an event. The Feed works each one out with the
// event that causes it, and keeps it frozen. Who sees which, and for how long, is decided as it is read
// (internal/github/rest/service_events.go).
//
// Rendering is internal/github/rest's, behind Renderer, so that an item's
// objects are the ones REST serves.
package feed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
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

// Item is one event of the feed, frozen when it was caused.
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

// Feed holds the items the log has caused that some feed can still show. Like the
// projection, it belongs to the twin's single writer.
type Feed struct {
	stream   *webhook.Stream
	world    webhook.World
	renderer Renderer
	settings *consistproj.Reader
	// items are in the order of their IDs. At full of them, what no feed can show is
	// let go of (trim).
	items []Item
	full  int
	// floor is the feeds' window as the feed was made: an event before it can
	// never be read, as the clock only moves forward, so no item is made of it.
	floor time.Time
}

// New is an empty feed over the projection, made at now, the clock's: what a
// log loaded then has from before the window (Seen) is left out unrendered,
// which is most of what loading an old log would otherwise render.
func New(proj *projection.Projection, world webhook.World, r Renderer, now time.Time) (*Feed, error) {
	f := &Feed{world: world, renderer: r, settings: consistproj.NewReader(proj), full: Limit, floor: now.Add(-Window)}
	var err error
	if f.stream, err = webhook.NewStream(proj, world, sources()); err != nil {
		return nil, fmt.Errorf("events feed: %w", err)
	}
	return f, nil
}

// Around is engine.Config.Around: it makes the items that a write causes, and has them once
// that is done for good.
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
			return err //nolint:wrapcheck // as above
		}
		tx.OnCommit(func() {
			for _, i := range made {
				f.add(i)
			}
		})
		return nil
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

// add is an item that was just caused.
func (f *Feed) add(i Item) {
	if f.items = append(f.items, i); len(f.items) >= f.full {
		f.items = trim(f.items, i.At)
		f.full = len(f.items) + Limit
	}
}

// alike is what the feeds tell items apart by, but for their time: whose they are, and
// what decides who may see them (rest's service.shows). Two that are alike are in the same
// feeds, for the same viewers, whatever has become of the repository and the actor.
type alike struct {
	repo, org, actorID int64
	actor              string // the flag is found by the login
	public             bool
}

// trim leaves out the items that no feed can show at now or later: those from before the
// window, and those with Limit newer ones alike that are there to be seen. The clock only
// moves forward, so what is left out can't come back. An item that is still to come
// (Visible) is kept, and counts for nothing until then.
func trim(items []Item, now time.Time) []Item {
	newer := map[alike]int{}
	var kept []Item
	for _, i := range slices.Backward(items) {
		if i.At.Before(now.Add(-Window)) {
			break // and so are the ones before it
		}
		a := alike{repo: i.Repo, org: i.Org, actorID: i.ActorID, actor: i.Actor, public: i.Public}
		if newer[a] >= Limit {
			continue
		}
		if !i.Visible.After(now) {
			newer[a]++
		}
		kept = append(kept, i)
	}
	slices.Reverse(kept)
	return kept
}

// Seen are the items a feed read at now may have, whoever reads it, newest
// first, but for some that no feed would get to (trim). Their bodies are the feed's own: don't change them.
func (f *Feed) Seen(now time.Time) []Item {
	out := slices.DeleteFunc(slices.Clone(f.items), func(i Item) bool {
		return i.Visible.After(now) || i.At.Before(now.Add(-Window))
	})
	slices.Reverse(out) // they are in the order of their IDs
	return out
}
