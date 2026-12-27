package webhook

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/outbox"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/consistproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/faultproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// timeout is how long GitHub gives a consumer to answer.
const timeout = hookdomain.TimeoutSeconds * time.Second

// Outbox is the twin's outbox with GitHub's rules: every delivery the log has
// caused. It watches the log through two observers, one on each side of the
// projection (Before, and the outbox itself after), so that a rule reads the world
// before its event and after it. Like the projection, it belongs to the twin's
// single writer.
type Outbox struct {
	*outbox.Outbox

	pass      pass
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
}

var _ outbox.Rules = (*Outbox)(nil)

// New is an empty outbox over the projection, to be sent as cfg says, but for how
// long a consumer has, which is GitHub's. It fails if the catalogue doesn't
// cover the projection's event types. Every delivery is past until Loaded.
func New(proj *projection.Projection, world World, r Renderer, cfg outbox.Config) (*Outbox, error) {
	c, err := catalogueOf(proj.EventTypes())
	if err != nil {
		return nil, err
	}
	o := &Outbox{
		pass: pass{proj: proj}, world: world, renderer: r, catalogue: c,
		rules: faultproj.NewReader(proj), settings: consistproj.NewReader(proj), hits: faultproj.Counts{},
	}
	cfg.Timeout = timeout
	if o.Outbox, err = outbox.New(o, cfg); err != nil {
		return nil, err //nolint:wrapcheck // it names the config
	}
	return o, nil
}

// Deliveries are all of them, oldest first. Their bodies are the outbox's own:
// don't change them.
func (o *Outbox) Deliveries() []Delivery { return deliveriesOf(o.Calls()) }

// ReadDeliveries is Deliveries for who doesn't hold the twin.
func (o *Outbox) ReadDeliveries() ([]Delivery, error) {
	calls, err := o.Read()
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what broke
	}
	return deliveriesOf(calls), nil
}

func deliveriesOf(calls []outbox.Call) []Delivery {
	out := make([]Delivery, len(calls))
	for i, c := range calls {
		out[i] = DeliveryOf(c)
	}
	return out
}

// observer is one side of the projection.
type observer func(ev eventlog.Event) error

// Observe implements eventlog.Observer.
func (f observer) Observe(ev eventlog.Event) error { return f(ev) }

// Before is the observer to subscribe before the projection.
func (o *Outbox) Before() eventlog.Observer { return observer(o.before) }

func (o *Outbox) before(ev eventlog.Event) error {
	if !o.hooked {
		if !makesWebhook(ev.Payload) {
			return nil
		}
		o.hooked = true
	}
	return o.pass.before(&Tick{Event: ev, World: o.world, renderer: o.renderer}, o.catalogue.rules[ev.Type()])
}

// Quiet reports whether an outbox that has seen these events and no other is as
// New made it: none of them gives anyone a webhook, before which an event
// causes nothing, and none is about a delivery, which there then isn't. It is
// how a twin knows that events it doesn't show its outbox (twin.Image) are
// events the outbox would have made nothing of.
func Quiet(events []eventlog.Event) bool {
	for _, ev := range events {
		if _, ok := ev.Payload.(hookdomain.DeliveryAttempted); ok || makesWebhook(ev.Payload) {
			return false
		}
		if _, ok := AskingOf(ev.Actor, ev.Payload); ok {
			return false
		}
	}
	return true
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

// Owes implements outbox.Rules: a redelivery someone asked for, or what the
// catalogue says. An attempt owes nothing, whatever came of it: GitHub never tries
// again by itself.
func (o *Outbox) Owes(ev eventlog.Event) (owed []outbox.Call, err error) {
	if a, ok := AskingOf(ev.Actor, ev.Payload); ok {
		return o.redeliver(ev, a)
	}
	err = o.pass.after(ev, func(ctx context.Context, t *Tick) error {
		owed, err = o.owed(ctx, t)
		return err
	})
	return owed, err
}

// Attempt implements outbox.Rules.
func (*Outbox) Attempt(call int64, o outbox.Outcome) outbox.Attempt {
	p := hookdomain.DeliveryAttempted{Delivery: call, Duration: int64(o.Took / time.Second)}
	switch o.End {
	case outbox.TimedOut:
		return hookdomain.TimedOut(call) // which has a duration of its own
	case outbox.Refused:
		p.Status, p.StatusCode = hookdomain.StatusRefused, hookdomain.CodeNoConnection
	case outbox.Unresolved:
		p.Status, p.StatusCode = hookdomain.StatusUnresolved, hookdomain.CodeNoConnection
	case outbox.Untrusted:
		p.Status, p.StatusCode = hookdomain.StatusCertificate, hookdomain.CodeNoConnection
	case outbox.Answered:
		var headers []hookdomain.Header
		for _, h := range o.Headers {
			headers = append(headers, hookdomain.Header(h))
		}
		p.Status, p.StatusCode = hookdomain.Answered(o.Code), o.Code
		p.Response = hookdomain.NewResponse(headers, o.Body, o.Cut)
	case outbox.Broken: // nothing, as no document describes one (W20)
	}
	return p
}

// owed are a tick's deliveries in order, by family, notice and webhook, with their
// GUIDs and requests, and what the harness has go wrong. A notice's place counts
// even when it goes to nobody, so a GUID doesn't depend on which webhooks there
// are.
func (o *Outbox) owed(ctx context.Context, t *Tick) ([]outbox.Call, error) {
	if !slices.ContainsFunc(t.notices, func(n notice) bool { return len(n.deliveries) > 0 }) {
		return nil, nil
	}
	in, err := o.disorder(ctx)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(t.notices, func(a, b notice) int { return a.family - b.family })
	var out []outbox.Call
	for place, n := range t.notices {
		guid := ids.WebhookGUID(t.Event.Seq, place+1)
		for _, d := range n.deliveries {
			out = append(out, o.disturb(call(guid, d), in))
		}
	}
	return out, nil
}

func hookConfig(h orgproj.Webhook) HookConfig {
	return HookConfig{ID: h.ID, URL: h.URL, ContentType: string(h.ContentType), InsecureSSL: h.InsecureSSL}
}

const tooLarge = "GitHub doesn't deliver a payload over 25 MB"

// call is a delivery as the outbox takes it: due as it is caused.
func call(guid string, d draft) outbox.Call {
	p := d.payload
	about := Details{
		GUID: guid, App: p.To.AppID, AppSlug: p.To.AppSlug, HookRepo: p.To.RepoID, HookOrg: p.To.OrgID, Repo: p.Repo, Event: p.Event, Action: p.Action,
		Hook: hookConfig(p.To.Hook),
	}
	if p.Installation != nil {
		about.Installation = p.Installation.ID
	}
	out := outbox.Call{URL: p.To.Hook.URL, InsecureSSL: p.To.Hook.InsecureSSL, Due: p.At, Reason: d.withheld, About: about}
	if n := len(d.body); n > maxPayload {
		out.Reason = fmt.Sprintf("%s: this one is %d bytes", tooLarge, n)
	}
	if out.Reason == "" {
		out.Headers, out.Body = request(p.To, p.Event, guid, d.body)
	}
	return out
}
