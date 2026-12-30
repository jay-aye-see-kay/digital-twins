package webhook

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/outbox"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/consistency"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/faults"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/hooks"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// timeout is how long GitHub gives a consumer to answer.
const timeout = hooks.TimeoutSeconds * time.Second

// Outbox is the twin's outbox with GitHub's rules: every delivery that writes have
// caused. The engine tells it of each (outbox.Outbox.Around), and a rule reads the world
// before its event and after it.
type Outbox struct {
	*outbox.Outbox

	world     World
	renderer  Renderer
	catalogue *catalogue
	// rules and settings are the harness's faults and delay (fault.go).
	rules    *faults.Reader
	settings *consistency.Reader
	state    *statedb.State
}

var _ outbox.Rules = (*Outbox)(nil)

// New is the outbox of a state, to be sent as cfg says, but for how
// long a consumer has, which is GitHub's. It fails if the catalogue doesn't
// cover the state's event types.
func New(state *statedb.State, world World, r Renderer, cfg outbox.Config) (*Outbox, error) {
	c, err := catalogueOf(state.WriteTypes())
	if err != nil {
		return nil, err
	}
	o := &Outbox{
		world: world, renderer: r, catalogue: c, state: state,
		rules: faults.NewReader(state), settings: consistency.NewReader(state),
	}
	cfg.Timeout = timeout
	if o.Outbox, err = outbox.New(state, o, cfg); err != nil {
		return nil, err //nolint:wrapcheck // it names the config
	}
	return o, nil
}

// DeliveriesTo are those to the webhook with the ID, an App's, a repository's or an
// organisation's own, oldest first, for who holds the twin.
func (o *Outbox) DeliveriesTo(hook int64) ([]Delivery, error) {
	calls, err := o.CallsTo(hook)
	return deliveriesOf(calls), err
}

// ReadDeliveries are all of them, oldest first, for who doesn't hold the twin.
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

// makesWebhook reports whether an event gives an App, a repository or an
// organisation a webhook.
func makesWebhook(p write.Payload) bool {
	switch p := p.(type) {
	case orgdomain.AppRegistered:
		return p.Webhook != nil
	case orgdomain.RepoWebhookCreated, orgdomain.OrgWebhookCreated:
		return true
	}
	return false
}

// Owes implements outbox.Rules: a redelivery someone asked for, if there can be one, or
// what the catalogue says. An attempt owes nothing, whatever came of it: GitHub never tries
// again by itself.
func (o *Outbox) Owes(w write.Write) (after func() ([]outbox.Call, error), err error) {
	ctx := context.Background() // nobody's to cancel, as the write isn't
	if a, ok := AskingOf(w.Actor, w.Payload); ok {
		if err := o.redeliverableAt(ctx, a, w.At); err != nil {
			return nil, err
		}
		return func() ([]outbox.Call, error) { return o.redeliver(ctx, w, a) }, nil
	}
	if hooked, err := o.hooked(w.Payload); err != nil || !hooked {
		return nil, err // nobody is told of anything
	}
	c := &Cause{Write: w, World: o.world, renderer: o.renderer}
	rest, err := c.run(o.catalogue.rules[w.Type()])
	if rest == nil {
		return nil, err
	}
	return func() ([]outbox.Call, error) {
		if err := rest(); err != nil {
			return nil, err
		}
		return o.owed(ctx, c)
	}, nil
}

// hooked is whether there is a webhook, whosever, once the write is done. While there is none,
// that is all that a write costs here.
func (o *Outbox) hooked(p write.Payload) (hooked bool, err error) {
	if makesWebhook(p) {
		return true, nil
	}
	err = o.state.Ask(context.Background(), func(db statedb.DB) error {
		hooked = db.Has(`SELECT 1 FROM app_webhooks UNION ALL SELECT 1 FROM own_webhooks`)
		return nil
	})
	return hooked, err //nolint:wrapcheck // it says what it is
}

// Stamp implements outbox.Rules: nothing that GitHub sends says when.
func (*Outbox) Stamp(outbox.Call, time.Time) []outbox.Header { return nil }

// Attempt implements outbox.Rules.
func (*Outbox) Attempt(call int64, o outbox.Outcome) outbox.Attempt {
	p := hooks.DeliveryAttempted{Delivery: call, Duration: int64(o.Took / time.Second)}
	switch o.End {
	case outbox.TimedOut:
		return hooks.TimedOut(call) // which has a duration of its own
	case outbox.Refused:
		p.Status, p.StatusCode = hooks.StatusRefused, hooks.CodeNoConnection
	case outbox.Unresolved:
		p.Status, p.StatusCode = hooks.StatusUnresolved, hooks.CodeNoConnection
	case outbox.Untrusted:
		p.Status, p.StatusCode = hooks.StatusCertificate, hooks.CodeNoConnection
	case outbox.Answered:
		var headers []hooks.Header
		for _, h := range o.Headers {
			headers = append(headers, hooks.Header(h))
		}
		p.Status, p.StatusCode = hooks.Answered(o.Code), o.Code
		p.Response = hooks.NewResponse(headers, o.Body, o.Cut)
	case outbox.Broken: // nothing, as no document describes one (W20)
	}
	return p
}

// owed are a write's deliveries in order, by family, notice and webhook, with their
// GUIDs and requests, and what the harness has go wrong. A notice's place counts
// even when it goes to nobody, so a GUID doesn't depend on which webhooks there
// are.
func (o *Outbox) owed(ctx context.Context, cause *Cause) ([]outbox.Call, error) {
	if !slices.ContainsFunc(cause.notices, func(n notice) bool { return len(n.deliveries) > 0 }) {
		return nil, nil
	}
	slices.SortStableFunc(cause.notices, func(a, b notice) int { return a.family - b.family })
	var out []outbox.Call
	for place, n := range cause.notices {
		guid := ids.WebhookGUID(cause.Write.Seq, place+1)
		for _, d := range n.deliveries {
			c, err := call(guid, d)
			if err != nil {
				return nil, err
			}
			out = append(out, c)
		}
	}
	return o.disturbed(ctx, out)
}

func hookConfig(h orgdb.Webhook) HookConfig {
	return HookConfig{ID: h.ID, URL: h.URL, ContentType: string(h.ContentType), InsecureSSL: h.InsecureSSL}
}

const tooLarge = "GitHub doesn't deliver a payload over 25 MB"

// call is a delivery as the outbox takes it: due as it is caused.
func call(guid string, d draft) (outbox.Call, error) {
	p := d.payload
	about := Details{
		GUID: guid, App: p.To.AppID, AppSlug: p.To.AppSlug, HookRepo: p.To.RepoID, HookOrg: p.To.OrgID, Repo: p.Repo, Event: p.Event, Action: p.Action,
		Hook: hookConfig(p.To.Hook),
	}
	if p.Installation != nil {
		about.Installation = p.Installation.ID
	}
	raw, err := json.Marshal(about)
	if err != nil {
		return outbox.Call{}, fmt.Errorf("%w: %w", ErrRule, err)
	}
	out := outbox.Call{URL: p.To.Hook.URL, InsecureSSL: p.To.Hook.InsecureSSL, Due: p.At, Reason: d.withheld, To: about.Hook.ID, About: raw}
	if n := len(d.body); n > maxPayload {
		out.Reason = fmt.Sprintf("%s: this one is %d bytes", tooLarge, n)
	}
	if out.Reason == "" {
		out.Headers, out.Body = request(p.To, p.Event, guid, d.body)
	}
	return out, nil
}
