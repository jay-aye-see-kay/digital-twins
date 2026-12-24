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
	hear  func(ctx context.Context, a Announced) error
	pass  pass
}

// NewStream is a stream of the named webhook events.
func NewStream(proj *projection.Projection, world World, events []string, hear func(ctx context.Context, a Announced) error) (*Stream, error) {
	c, err := newCatalogue(families(), silent(), proj.EventTypes())
	if err != nil {
		return nil, err
	}
	s := &Stream{world: world, rules: map[eventlog.Type][]rule{}, hear: hear, pass: pass{proj: proj}}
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

// Before is the observer to subscribe before the projection.
func (s *Stream) Before() eventlog.Observer {
	return observer(func(ev eventlog.Event) error {
		return s.pass.before(&Tick{Event: ev, World: s.world, hear: s.hear}, s.rules[ev.Type()])
	})
}

// After is the observer to subscribe after the projection.
func (s *Stream) After() eventlog.Observer {
	return observer(func(ev eventlog.Event) error {
		return s.pass.after(ev, func(context.Context, *Tick) error { return nil })
	})
}

// pending is the part of a rule still to run once its event is applied.
type pending struct {
	rule rule
	run  After
}

// pass runs the rules of one event, on each side of the projection.
type pass struct {
	proj   *projection.Projection
	tick   *Tick
	afters []pending
}

// before runs the rules on the old world.
func (p *pass) before(t *Tick, rules []rule) error {
	if len(rules) == 0 {
		return nil
	}
	p.tick, p.afters = t, nil
	return p.pinned(t.Event, func(ctx context.Context) error {
		for _, r := range rules {
			t.family, t.event = r.family, r.event
			run, err := r.run(ctx, t)
			if err != nil {
				return err
			}
			if run != nil {
				p.afters = append(p.afters, pending{rule: r, run: run})
			}
		}
		return nil
	})
}

// after runs the rest of them on the new world, and then done.
func (p *pass) after(ev eventlog.Event, done func(ctx context.Context, t *Tick) error) error {
	if p.tick == nil {
		return nil
	}
	err := p.pinned(ev, func(ctx context.Context) error {
		for _, a := range p.afters {
			p.tick.family, p.tick.event = a.rule.family, a.rule.event
			if err := a.run(ctx); err != nil {
				return err
			}
		}
		return done(ctx, p.tick)
	})
	if err != nil {
		return err
	}
	p.tick, p.afters = nil, nil
	return nil
}

// pinned runs fn reading the world at the event's time.
func (p *pass) pinned(ev eventlog.Event, fn func(ctx context.Context) error) error {
	// An eventlog.Observer has no context to take, as the projection's has none.
	err := p.proj.Pinned(ev.At, func() error { return fn(context.Background()) })
	if err != nil {
		return fmt.Errorf("webhooks of event %d (%s): %w", ev.Seq, ev.Type(), err)
	}
	return nil
}
