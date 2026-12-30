package webhook

import (
	"context"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Announced is one notice of the catalogue before anyone is told: what the
// events feed is made from (internal/feed), as a webhook's deliveries are.
type Announced struct {
	Notice
	// Event is the webhook event's name, and Cause the log's event.
	Event string
	Cause eventlog.Event
	// Repo is the ID of the repository it is about, 0 for none.
	Repo int64
}

// Stream hands the notices of some webhook events to a listener as their causes
// happen, whoever has a webhook. A notice comes in the catalogue's order, and
// while the world is as it is about: before the cause is applied for what the
// cause removes, and after it for everything else.
type Stream struct {
	world World
	rules map[eventlog.Type][]rule
}

// NewStream is a stream of the named webhook events.
func NewStream(proj *projection.Projection, world World, events []string) (*Stream, error) {
	c, err := catalogueOf(proj.EventTypes())
	if err != nil {
		return nil, err
	}
	s := &Stream{world: world, rules: map[eventlog.Type][]rule{}}
	unknown := slices.Clone(events)
	for typ, rules := range c.rules {
		for _, r := range rules {
			if slices.Contains(events, r.event) {
				s.rules[typ] = append(s.rules[typ], r)
				unknown = slices.DeleteFunc(unknown, func(e string) bool { return e == r.event })
			}
		}
	}
	if len(unknown) > 0 {
		return nil, fmt.Errorf("%w: nothing causes %v", ErrCatalogue, unknown)
	}
	return s, nil
}

// Announce tells the listener of what an event announces. It is for engine.Config.Around: call
// it with the world as the event finds it, and what it returns, nil for nothing, with the
// world as the event leaves it.
func (s *Stream) Announce(ev eventlog.Event, hear func(ctx context.Context, a Announced) error) (after func() error, err error) {
	return (&Tick{Event: ev, World: s.world, hear: hear}).run(s.rules[ev.Type()])
}

// run runs the rules of the event on the world as it finds it, and what it returns, nil for
// nothing, runs the rest of them on the world as it leaves it.
func (t *Tick) run(rules []rule) (after func() error, err error) {
	ctx := context.Background()      // nobody's to cancel, as the write isn't
	fault := func(err error) error { // a rule reads, and refuses nothing
		return fmt.Errorf("%w: webhooks of event %d (%s): %s", projection.ErrFault, t.Event.Seq, t.Event.Type(), err.Error())
	}
	var afters []func() error
	for _, r := range rules {
		t.family, t.event = r.family, r.event
		run, err := r.run(ctx, t)
		if err != nil {
			return nil, fault(err)
		}
		if run != nil {
			afters = append(afters, func() error {
				t.family, t.event = r.family, r.event
				return run(ctx)
			})
		}
	}
	if len(rules) == 0 {
		return nil, nil //nolint:nilnil // most writes announce nothing
	}
	return func() error {
		for _, run := range afters {
			if err := run(); err != nil {
				return fault(err)
			}
		}
		return nil
	}, nil
}
