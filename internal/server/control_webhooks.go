package server

import (
	"errors"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/outbox"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// webhooks are the outbox's endpoints (outbox.Outbox.Routes), with deliveries as
// GitHub's twin shows them. A twin made without a payload renderer has them too,
// and each says so.
func (c *ownControl) webhooks() control.Routes {
	if box := c.twin.Outbox(); box != nil {
		return box.Routes(func(c outbox.Call, whole bool) any { return deliveryBody(webhook.DeliveryOf(c), whole) })
	}
	off := func(w http.ResponseWriter, _ *http.Request) {
		control.FailWith(w, statusFor(twin.ErrNoWebhooks), twin.ErrNoWebhooks)
	}
	return control.Routes{
		"/__control/webhooks": {http.MethodGet: off, http.MethodDelete: off}, "/__control/webhooks/deliver": {http.MethodPost: off}, "/__control/webhooks/wait": {http.MethodPost: off},
	}
}

// deliveryJSON is a delivery as the control plane shows it
// (docs/webhooks.md#driving-it).
type deliveryJSON struct {
	ID   int64  `json:"id"`
	GUID string `json:"guid"`
	// Seq is the sequence of the event that caused it.
	Seq int64 `json:"seq"`
	// RedeliveryOf is the delivery it sends again, for a redelivery.
	RedeliveryOf int64 `json:"redelivery_of,omitempty"`
	// DuplicateOf is the delivery it repeats, for one a fault rule made, and
	// Fault what a rule does to it.
	DuplicateOf int64      `json:"duplicate_of,omitempty"`
	Fault       *faultJSON `json:"fault,omitempty"`
	// App and AppID are left out for a repository's or an organisation's own
	// webhook, whose hook has which.
	App    string `json:"app,omitempty"`
	AppID  int64  `json:"app_id,omitempty"`
	Event  string `json:"event"`
	Action string `json:"action,omitempty"`
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
	// Class is the reason of a withheld one in a word: the open question it waits for, or
	// a class (webhook.Delivery.Class).
	Class   string `json:"class,omitempty"`
	Due     string `json:"due"`
	Install *int64 `json:"installation_id"`
	Repo    *int64 `json:"repository_id"`
	// Hook is the webhook's configuration as it was, without its secret.
	Hook hookJSON `json:"hook"`
	// Headers and Body are the request, Body exactly as it is signed and sent.
	Headers map[string]string `json:"headers,omitempty"`
	Body    string            `json:"body,omitempty"`
	// Attempt is what came of sending it, for an attempted one.
	Attempt *attemptJSON `json:"attempt,omitempty"`
}

// faultJSON is a rule of GET /__control/faults, by its ID, and its effect.
type faultJSON struct {
	Rule   int64         `json:"rule"`
	Effect outbox.Effect `json:"effect"`
}

type attemptJSON struct {
	// Seq and At are of the event that recorded it, as the attempt ended.
	Seq int64  `json:"seq"`
	At  string `json:"at"`
	// Status and StatusCode are null when no document says what GitHub's are;
	// the delivery's reason then names the open question.
	Status     *string              `json:"status"`
	StatusCode *int                 `json:"status_code"`
	Duration   int64                `json:"duration"`
	Response   *hookdomain.Response `json:"response"`
}

func attemptBody(a *webhook.Attempt) *attemptJSON {
	if a == nil {
		return nil
	}
	out := &attemptJSON{Seq: a.Seq, At: projection.FormatTime(a.At), Duration: a.Duration, Response: a.Response}
	if a.Status != "" {
		out.Status = new(string(a.Status))
	}
	if a.StatusCode != 0 {
		out.StatusCode = &a.StatusCode
	}
	return out
}

type hookJSON struct {
	ID          int64  `json:"id"`
	URL         string `json:"url"`
	ContentType string `json:"content_type"`
	InsecureSSL bool   `json:"insecure_ssl"`
	// Repo is the ID of the repository whose own webhook it is, left out for an
	// App's.
	Repo int64 `json:"repository_id,omitempty"`
	// Org is likewise the ID of the organisation whose own it is.
	Org int64 `json:"organization_id,omitempty"`
}

// deliveryBody is a delivery whole, or without its request and the consumer's
// response.
func deliveryBody(d webhook.Delivery, whole bool) deliveryJSON {
	out := deliveryJSON{
		ID: d.ID, GUID: d.GUID, Seq: d.Seq, RedeliveryOf: d.RedeliveryOf, DuplicateOf: d.DuplicateOf, App: d.AppSlug, AppID: d.App, Event: d.Event, Action: d.Action,
		State: string(d.State), Reason: d.Reason, Class: d.Class(), Due: projection.FormatTime(d.Due), Attempt: attemptBody(d.Attempt),
		Hook: hookJSON{ID: d.Hook.ID, URL: d.Hook.URL, ContentType: d.Hook.ContentType, InsecureSSL: d.Hook.InsecureSSL, Repo: d.HookRepo, Org: d.HookOrg},
	}
	if d.Fault != nil {
		out.Fault = &faultJSON{Rule: d.Fault.ID, Effect: d.Fault.Effect}
	}
	if d.Installation != 0 {
		out.Install = &d.Installation
	}
	if d.Repo != 0 {
		out.Repo = &d.Repo
	}
	if !whole {
		if out.Attempt != nil {
			out.Attempt.Response = nil
		}
		return out
	}
	out.Body = string(d.Body)
	if len(d.Headers) > 0 {
		out.Headers = make(map[string]string, len(d.Headers))
		for _, h := range d.Headers {
			out.Headers[h.Name] = h.Value
		}
	}
	return out
}

// statusFor is the status of an error of the twin's webhooks.
func statusFor(err error) int {
	if errors.Is(err, twin.ErrNoWebhooks) {
		return http.StatusNotImplemented
	}
	return outbox.StatusFor(err)
}
