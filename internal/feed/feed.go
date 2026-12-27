// Package feed derives the events feed (GET /repos/{owner}/{repo}/events and its
// siblings; docs/events-feed.md) from the event log: the same notices that
// webhooks are made from (webhook.Stream), of the kinds in kinds.go.
//
// An item is an effect, so it isn't an event. The Feed works each one out in the
// tick of the event that causes it and keeps it frozen: a pure function of the
// log. Who sees which, and for how long, is decided as it is read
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
	// seq is the event whose items are being made, and made how many it has.
	seq  int64
	made int
}

// New is an empty feed over the projection, made at now, the clock's: what a
// log loaded then has from before the window (Seen) is left out unrendered,
// which is most of what loading an old log would otherwise render.
func New(proj *projection.Projection, world webhook.World, r Renderer, now time.Time) (*Feed, error) {
	f := &Feed{world: world, renderer: r, settings: consistproj.NewReader(proj), full: Limit, floor: now.Add(-Window)}
	var err error
	if f.stream, err = webhook.NewStream(proj, world, sources(), f.hear); err != nil {
		return nil, fmt.Errorf("events feed: %w", err)
	}
	return f, nil
}

// Outside reports whether a feed made at now and shown these events has no item:
// they are all from before its window. It is how a twin knows that events it
// doesn't show its feed (twin.Image) are events the feed would have made nothing
// of.
func Outside(events []eventlog.Event, now time.Time) bool {
	floor := now.Add(-Window)
	for _, ev := range events {
		if !ev.At.Before(floor) {
			return false
		}
	}
	return true
}

// Before is the observer to subscribe before the projection.
func (f *Feed) Before() eventlog.Observer { return f.stream.Before() }

// After is the observer to subscribe after the projection.
func (f *Feed) After() eventlog.Observer { return f.stream.After() }

// hear adds the item a notice makes, if it makes one.
func (f *Feed) hear(ctx context.Context, a webhook.Announced) error {
	typ, ok := typeOf(a)
	if !ok || a.Cause.At.Before(f.floor) {
		return nil
	}
	if f.seq != a.Cause.Seq {
		f.seq, f.made = a.Cause.Seq, 0
	}
	if f.made+1 >= ids.ChildrenPerSequence {
		return fmt.Errorf("%w: event %d (%s)", ErrItems, a.Cause.Seq, a.Cause.Type())
	}
	e := Entry{ID: ids.Child(a.Cause.Seq, f.made+1), Type: typ, Announced: a}
	r, ok, err := f.renderer.RenderItem(ctx, f.world, e)
	if err != nil {
		return fmt.Errorf("events feed: %s: %w", typ, err)
	}
	if !ok {
		return nil
	}
	s, err := f.settings.Settings(ctx)
	if err != nil {
		return fmt.Errorf("events feed: %w", err)
	}
	f.made++
	at := a.Cause.At
	f.add(Item{
		ID: e.ID, Type: typ, At: at, Visible: at.Add(time.Duration(s.EventsDelay) * time.Second), Repo: a.Repo, Rendered: r,
	})
	return nil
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
