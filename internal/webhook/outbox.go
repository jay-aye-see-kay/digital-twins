package webhook

import (
	"context"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/consistproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/faultproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Outbox holds every delivery the log has caused. It watches the log through
// two observers, one on each side of the projection (Before, After), so that a
// rule reads the world before its event and after it. Like the projection, it
// belongs to the twin's single writer.
type Outbox struct {
	proj      *projection.Projection
	world     World
	renderer  Renderer
	catalogue *catalogue
	// rules and settings are the harness's faults and delay (fault.go), and hits
	// what each rule has done to the deliveries.
	rules    *faultproj.Reader
	settings *consistproj.Reader
	hits     faultproj.Counts

	// hooked is false until the log has a webhook, whosever. Until
	// then an event costs a few type assertions.
	hooked bool
	// loading is true until Loaded: what an event causes meanwhile is past.
	loading    bool
	tick       *Tick
	afters     []pending
	deliveries []Delivery
}

// pending is the part of a rule still to run once its event is applied.
type pending struct {
	rule rule
	run  After
}

// New is an empty outbox over the projection. It fails if the catalogue doesn't
// cover the projection's event types. Every delivery is past until Loaded.
func New(proj *projection.Projection, world World, r Renderer) (*Outbox, error) {
	c, err := newCatalogue(families(), silent(), proj.EventTypes())
	if err != nil {
		return nil, err
	}
	return &Outbox{
		proj: proj, world: world, renderer: r, catalogue: c,
		rules: faultproj.NewReader(proj), settings: consistproj.NewReader(proj), hits: faultproj.Counts{},
		loading: true,
	}, nil
}

// Loaded says the load of the log is over: what later events cause is owed.
func (o *Outbox) Loaded() { o.loading = false }

// Deliveries are all of them, oldest first. Their bodies are the outbox's own:
// don't change them.
func (o *Outbox) Deliveries() []Delivery { return slices.Clone(o.deliveries) }

// observer is one side of the projection.
type observer func(ev eventlog.Event) error

// Observe implements eventlog.Observer.
func (f observer) Observe(ev eventlog.Event) error { return f(ev) }

// Before is the observer to subscribe before the projection.
func (o *Outbox) Before() eventlog.Observer { return observer(o.before) }

// After is the observer to subscribe after the projection.
func (o *Outbox) After() eventlog.Observer { return observer(o.after) }

func (o *Outbox) before(ev eventlog.Event) error {
	if p, ok := ev.Payload.(hookdomain.DeliveryAttempted); ok {
		return o.attempted(ev, p)
	}
	if a, ok := AskingOf(ev.Actor, ev.Payload); ok {
		return o.redeliver(ev, a)
	}
	if !o.hooked {
		if !makesWebhook(ev.Payload) {
			return nil
		}
		o.hooked = true
	}
	rules := o.catalogue.rules[ev.Type()]
	if len(rules) == 0 {
		return nil
	}
	o.tick, o.afters = &Tick{Event: ev, World: o.world, renderer: o.renderer}, nil
	return o.pinned(ev, func(ctx context.Context) error {
		for _, r := range rules {
			o.tick.family, o.tick.event = r.family, r.event
			run, err := r.run(ctx, o.tick)
			if err != nil {
				return err
			}
			if run != nil {
				o.afters = append(o.afters, pending{rule: r, run: run})
			}
		}
		return nil
	})
}

// makesWebhook reports whether an event gives an App, a repository or an
// organisation a webhook.
func makesWebhook(p eventlog.Payload) bool {
	switch p := p.(type) {
	case orgdomain.AppRegistered:
		return p.Webhook != nil
	case orgdomain.RepoWebhookCreated, orgdomain.OrgWebhookCreated:
		return true
	}
	return false
}

func (o *Outbox) after(ev eventlog.Event) error {
	if o.tick == nil {
		return nil
	}
	err := o.pinned(ev, func(ctx context.Context) error {
		for _, p := range o.afters {
			o.tick.family, o.tick.event = p.rule.family, p.rule.event
			if err := p.run(ctx); err != nil {
				return err
			}
		}
		made, err := o.number(ctx, o.tick)
		o.deliveries = append(o.deliveries, made...)
		return err
	})
	if err != nil {
		return err
	}
	o.tick, o.afters = nil, nil
	return nil
}

// pinned runs fn reading the world at the event's time.
func (o *Outbox) pinned(ev eventlog.Event, fn func(ctx context.Context) error) error {
	// An eventlog.Observer has no context to take, as the projection's has none.
	err := o.proj.Pinned(ev.At, func() error { return fn(context.Background()) })
	if err != nil {
		return fmt.Errorf("webhooks of event %d (%s): %w", ev.Seq, ev.Type(), err)
	}
	return nil
}

// number puts a tick's deliveries in order, by family, notice and webhook, and
// gives them their IDs, GUIDs and requests, and what the harness has go wrong. A
// notice's place counts even when it goes to nobody, so a GUID doesn't depend on
// which webhooks there are.
func (o *Outbox) number(ctx context.Context, t *Tick) ([]Delivery, error) {
	if !slices.ContainsFunc(t.notices, func(n notice) bool { return len(n.deliveries) > 0 }) {
		return nil, nil
	}
	in, err := o.disorder(ctx)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(t.notices, func(a, b notice) int { return a.family - b.family })
	var out []Delivery
	for place, n := range t.notices {
		guid := ids.WebhookGUID(t.Event.Seq, place+1)
		for _, d := range n.deliveries {
			out = o.put(out, o.delivery(ids.Child(t.Event.Seq, len(out)+1), guid, d), in)
			if len(out) >= ids.ChildrenPerSequence {
				return nil, fmt.Errorf("%w: event %d (%s) owes %d deliveries or more", ErrRule, t.Event.Seq, t.Event.Type(), ids.ChildrenPerSequence)
			}
		}
	}
	return out, nil
}

func hookConfig(h orgproj.Webhook) HookConfig {
	return HookConfig{ID: h.ID, URL: h.URL, ContentType: string(h.ContentType), InsecureSSL: h.InsecureSSL}
}

func (o *Outbox) delivery(id int64, guid string, d draft) Delivery {
	p := d.payload
	out := Delivery{
		ID: id, GUID: guid, Seq: p.Seq, App: p.To.AppID, AppSlug: p.To.AppSlug, HookRepo: p.To.RepoID, HookOrg: p.To.OrgID, Repo: p.Repo, Event: p.Event, Action: p.Action,
		Hook: hookConfig(p.To.Hook),
		Due:  p.At, State: Owed, Reason: d.withheld,
	}
	if p.Installation != nil {
		out.Installation = p.Installation.ID
	}
	if n := len(d.body); n > maxPayload {
		out.Reason = fmt.Sprintf("the payload is %d bytes, and GitHub doesn't deliver one over 25 MB", n)
	}
	switch {
	case out.Reason != "":
		out.State = Withheld
	default:
		out.Headers, out.Body = request(p.To, p.Event, guid, d.body)
	}
	if o.loading {
		out.State = Past
	}
	return out
}
