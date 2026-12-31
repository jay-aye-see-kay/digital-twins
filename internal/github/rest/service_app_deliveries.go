package rest

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/hooks"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// A webhook's deliveries (cards 189 and 251, docs/webhooks.md#the-deliveries-api):
// an App's, with its JWT, and as every webhook's are shown. A repository's and an
// organisation's own are in service_repo_webhook.go and service_org_webhook.go. Believed, from GitHub's description, which says no
// more than each operation's success: what it doesn't say is a 501 by name.

const (
	deliveriesPath = "/app/hook/deliveries"
	paramCursor    = "cursor"
	// seeDelivery is where a delivery these operations can't show is shown.
	seeDelivery = "; GET /__control/webhooks shows it"
)

// appDeliveries are the deliveries of the App whose JWT it is, whatever their
// state, oldest first.
func (s *service) appDeliveries(ctx context.Context, x *exchange) ([]webhook.Delivery, error) {
	a, err := s.jwtApp(ctx)
	if err != nil {
		return nil, err
	}
	h, err := s.appWebhook(ctx, x, a, "the webhook deliveries")
	if err != nil {
		return nil, err
	}
	return s.deliveriesOf(x, h.ID)
}

// deliveriesOf are the deliveries of the webhook with the ID, whosever it is.
func (s *service) deliveriesOf(x *exchange, hook int64) ([]webhook.Delivery, error) {
	if s.deliveries != nil {
		if ds, ok, err := s.deliveries.Of(hook); ok || err != nil {
			return ds, err
		}
	}
	return nil, x.notImplemented("webhook deliveries, as the twin was made without a payload renderer")
}

// AppsListWebhookDeliveries is GET /app/hook/deliveries.
func (s *service) AppsListWebhookDeliveries(ctx context.Context, params oas.AppsListWebhookDeliveriesParams) (oas.AppsListWebhookDeliveriesRes, error) {
	x := exchangeFrom(ctx)
	all, err := s.appDeliveries(ctx, x)
	if err != nil {
		return nil, err
	}
	items, err := s.deliveryPage(x, all, deliveriesPath, params.PerPage.Value, params.Cursor.Value, params.Status.Value)
	if err != nil {
		return nil, err
	}
	return new(oas.AppsListWebhookDeliveriesOKApplicationJSON(items)), nil
}

// deliveryPage is a page of a webhook's deliveries, listed at path: what was
// attempted in the past 3 days, newest first, from the cursor on.
func (s *service) deliveryPage(x *exchange, all []webhook.Delivery, path, perPage, cursor, status string) ([]oas.HookDeliveryItem, error) {
	all = slices.DeleteFunc(all, func(d webhook.Delivery) bool { return d.Attempt == nil })
	// By when they were attempted, so that delivered_at never rises: GitHub's
	// script stops at the first that is too old for it.
	slices.SortFunc(all, func(a, b webhook.Delivery) int { return cmp.Compare(b.Attempt.Seq, a.Attempt.Seq) })
	start := 0
	from, err := x.cursorDelivery(all, cursor)
	if err != nil {
		return nil, err
	}
	listed, err := x.deliveriesOfStatus(all, status)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	listed = slices.DeleteFunc(listed, func(d webhook.Delivery) bool { return !d.Recent(now) })
	if from != nil {
		// The cursor's own may be gone from the list since: then the next after it.
		if start = slices.IndexFunc(listed, func(d webhook.Delivery) bool { return d.Attempt.Seq <= from.Attempt.Seq }); start < 0 {
			start = len(listed)
		}
	}
	pg, err := x.paginate(perPage, "")
	if err != nil {
		return nil, err
	}
	size := int(pg.perPage)
	page := listed[start:min(start+size, len(listed))]
	objs := make([]*obj, len(page))
	for i, d := range page {
		if d.Reason != "" {
			return nil, x.notImplemented(fmt.Sprintf("a page with delivery %d, as %s%s", d.ID, d.Reason, seeDelivery))
		}
		objs[i] = deliveryObj(d)
	}
	items, err := decodeAll[oas.HookDeliveryItem](objs)
	if err != nil {
		return nil, err
	}
	x.pageLink = x.deliveriesLink(path, listed, start, size)
	return items, nil
}

// cursorDelivery is the delivery a cursor names, the first of its page: its ID,
// as deliveriesLink writes it. It is nil for no cursor.
func (x *exchange) cursorDelivery(all []webhook.Delivery, cursor string) (*webhook.Delivery, error) {
	if cursor == "" {
		return nil, nil //nolint:nilnil // no cursor is no delivery
	}
	if id, ok := wholeNumber(cursor); ok {
		if i := slices.IndexFunc(all, func(d webhook.Delivery) bool { return d.ID == id }); i >= 0 {
			return &all[i], nil
		}
	}
	return nil, x.unrecorded("a cursor it didn't give (open question W38)")()
}

// deliveriesOfStatus keeps the deliveries whose status_code is in the range the
// description gives the status. One with no code, as no document says what
// GitHub's is, can't be a success, and is left in the failures, where the page
// it is on is refused.
func (x *exchange) deliveriesOfStatus(ds []webhook.Delivery, status string) ([]webhook.Delivery, error) {
	var keep func(code int) bool
	switch status {
	case "":
		return ds, nil
	case "success":
		keep = func(code int) bool { return code >= 200 && code <= 399 }
	case "failure":
		keep = func(code int) bool { return code == 0 || code >= 400 && code <= 599 }
	default:
		return nil, x.unrecorded("a status of webhook deliveries other than success and failure (open question W38)")()
	}
	var out []webhook.Delivery
	for _, d := range ds {
		if keep(d.Attempt.StatusCode) {
			out = append(out, d)
		}
	}
	return out, nil
}

// deliveriesLink is the Link of the page of size from start: next and prev, each
// the request's query with the cursor of the first delivery of that page. The
// description says that much and no more (open question W38).
func (x *exchange) deliveriesLink(path string, listed []webhook.Delivery, start, size int) string {
	var rels []string
	add := func(rel string, first int) {
		q := x.queryWith([][2]string{{paramCursor, strconv.FormatInt(listed[first].ID, 10)}})
		rels = append(rels, fmt.Sprintf("<%s>; rel=%q", x.api+path+"?"+q, rel))
	}
	if start+size < len(listed) {
		add("next", start+size)
	}
	if start > 0 {
		add("prev", max(0, start-size))
	}
	return strings.Join(rels, ", ")
}

// deliveryObj is an attempted delivery as the list has it. Nothing here throttles
// one, so throttled_at is null, as in the description's example of one that
// wasn't.
func deliveryObj(d webhook.Delivery) *obj {
	orNull := func(id int64) any {
		if id == 0 {
			return nil
		}
		return id
	}
	var action any
	if d.Action != "" {
		action = d.Action
	}
	return newObj().
		set("id", d.ID).set("guid", d.GUID).set("delivered_at", timestamp(d.Attempt.At)).set("redelivery", d.RedeliveryOf != 0).
		set("duration", d.Attempt.Duration).set("status", string(d.Attempt.Status)).set("status_code", d.Attempt.StatusCode).
		set("event", d.Event).set("action", action).
		set("installation_id", orNull(d.Installation)).set("repository_id", orNull(d.Repo)).set("throttled_at", nil)
}

// AppsGetWebhookDelivery is GET /app/hook/deliveries/{delivery_id}.
func (s *service) AppsGetWebhookDelivery(ctx context.Context, params oas.AppsGetWebhookDeliveryParams) (oas.AppsGetWebhookDeliveryRes, error) {
	x := exchangeFrom(ctx)
	all, err := s.appDeliveries(ctx, x)
	if err != nil {
		return nil, err
	}
	return s.wholeDelivery(x, all, params.DeliveryID)
}

// wholeDelivery is one of a webhook's deliveries, with its request and the
// consumer's response.
func (s *service) wholeDelivery(x *exchange, all []webhook.Delivery, id int) (*oas.HookDelivery, error) {
	d, err := theDelivery(x, all, id)
	if err != nil {
		return nil, err
	}
	switch {
	case d.Reason != "":
		return nil, x.notImplemented(fmt.Sprintf("delivery %d, as %s%s", d.ID, d.Reason, seeDelivery))
	case d.Attempt == nil:
		return nil, x.unrecorded(fmt.Sprintf("a delivery that hasn't been sent (%d is %s: open question W39)%s", d.ID, d.State, seeDelivery))()
	case !d.Recent(s.clock.Now()):
		return nil, x.unrecorded(fmt.Sprintf("a delivery over 3 days old (%d: open question W39)%s", d.ID, seeDelivery))()
	}
	payload, err := requestPayload(d)
	if err != nil {
		return nil, err
	}
	sent := newObj()
	for _, h := range d.Headers {
		sent.set(h.Name, h.Value)
	}
	response, err := x.deliveryResponse(d)
	if err != nil {
		return nil, err
	}
	o := deliveryObj(d).set("url", d.Hook.URL).
		set("request", newObj().set("headers", sent).set("payload", payload)).
		set("response", response)
	var out oas.HookDelivery
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// requestPayload is the JSON a delivery's body holds.
func requestPayload(d webhook.Delivery) (json.RawMessage, error) {
	if d.Hook.ContentType != string(orgdomain.HookForm) {
		return d.Body, nil
	}
	form, err := url.ParseQuery(string(d.Body))
	if err != nil {
		return nil, fmt.Errorf("%w: the body of delivery %d: %w", ErrRepresentation, d.ID, err)
	}
	return json.RawMessage(form.Get("payload")), nil
}

// deliveryResponse is what the consumer answered: nulls, which the schema allows, if
// it didn't, and an empty string for an empty body (open question W40).
func (x *exchange) deliveryResponse(d webhook.Delivery) (*obj, error) {
	r := d.Attempt.Response
	if r == nil {
		return newObj().set("headers", nil).set("payload", nil), nil
	}
	if r.Cut || !utf8.Valid(r.Bytes()) {
		return nil, x.unrecorded(fmt.Sprintf("a delivery whose response is over 1 MiB, broken off or not text (%d: open question W40)%s", d.ID, seeDelivery))()
	}
	// One value a name in an object: several are joined, as HTTP lets them be.
	values := map[string]string{}
	var names []string
	for _, h := range r.Headers {
		if was, ok := values[h.Name]; ok {
			values[h.Name] = was + ", " + h.Value
			continue
		}
		names, values[h.Name] = append(names, h.Name), h.Value
	}
	headers := newObj()
	for _, name := range names {
		headers.set(name, values[name])
	}
	return newObj().set("headers", headers).set("payload", string(r.Bytes())), nil
}

// AppsRedeliverWebhookDelivery is POST /app/hook/deliveries/{delivery_id}/attempts:
// a new delivery of the same event, which the twin's usual driver sends.
func (s *service) AppsRedeliverWebhookDelivery(ctx context.Context, params oas.AppsRedeliverWebhookDeliveryParams) (oas.AppsRedeliverWebhookDeliveryRes, error) {
	x := exchangeFrom(ctx)
	if err := s.writeGate(x, auth.ViewerFrom(ctx)); err != nil {
		return nil, err
	}
	if _, err := s.appDeliveries(ctx, x); err != nil {
		return nil, err
	}
	bot := auth.Viewer(auth.CredentialFrom(ctx).App + orgdomain.BotSuffix)
	if err := s.command(x, bot, hooks.RedeliveryRequested{Delivery: int64(params.DeliveryID)}, x.redeliveryRefusals()); err != nil {
		return nil, err
	}
	return &oas.Accepted{}, nil
}

// theDelivery is the one with the ID, or a 404.
func theDelivery(x *exchange, all []webhook.Delivery, id int) (webhook.Delivery, error) {
	i := slices.IndexFunc(all, func(d webhook.Delivery) bool { return d.ID == int64(id) })
	if i < 0 || all[i].State == webhook.Dropped { // GitHub has no sign of that one
		return webhook.Delivery{}, x.notFound()
	}
	return all[i], nil
}

// redeliveryRefusals answer a redelivery that can't be: a delivery there isn't,
// or another webhook's, and what no document says GitHub does.
func (x *exchange) redeliveryRefusals() refusals {
	return refusals{reference: x.notFound, notAllowed: x.notFound, cases: []refusalCase{x.named(webhook.ErrUndocumented)}}
}

// named answers a refusal that wraps err with a 501 of its own words.
func (x *exchange) named(err error) refusalCase {
	return refusalCase{err: err, detail: func(err error) error { return x.notImplemented(err.Error()) }}
}
