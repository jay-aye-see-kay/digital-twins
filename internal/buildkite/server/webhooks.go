package server

import (
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/webhook"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/outbox"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// errNoWebhooks means the twin was made without what makes a webhook's body
// (twin.Config.Webhooks), so it derives none.
var errNoWebhooks = errors.New("webhooks are off: the twin was made without a renderer of their bodies")

// webhooks are the outbox's endpoints (outbox.Outbox.Routes), with webhooks as this twin
// shows them.
func webhooks(box *webhook.Outbox) control.Routes {
	if box != nil {
		return box.Routes(func(c outbox.Call, whole bool) any { return deliveryOf(c, whole) })
	}
	off := func(w http.ResponseWriter, _ *http.Request) {
		control.FailWith(w, http.StatusNotImplemented, errNoWebhooks)
	}
	return control.Routes{
		"/_twin/webhooks": {http.MethodGet: off}, "/_twin/webhooks/deliver": {http.MethodPost: off}, "/_twin/webhooks/wait": {http.MethodPost: off},
	}
}

// delivery is a webhook as the control plane shows it.
type delivery struct {
	ID int64 `json:"id"`
	// Seq is the sequence of the event that caused it.
	Seq          int64  `json:"seq"`
	Organization string `json:"organization"`
	// Service is the notification service's number, by which an event names it, and
	// ServiceID its UUID, by which the API does.
	Service   int          `json:"service"`
	ServiceID string       `json:"service_id"`
	Event     string       `json:"event"`
	State     outbox.State `json:"state"`
	Reason    string       `json:"reason,omitempty"`
	Due       string       `json:"due"`
	URL       string       `json:"url"`
	TLSVerify bool         `json:"tls_verify"`
	// Headers and Body are the request, Body exactly as it is sent, and signed. A token
	// is masked. A signature is there once it has been sent.
	Headers map[string]string `json:"headers,omitempty"`
	Body    string            `json:"body,omitempty"`
	Attempt *attempt          `json:"attempt,omitempty"`
}

// attempt is what came of sending it. Its answer is with the request alone.
type attempt struct {
	Seq      int64            `json:"seq"`
	SentAt   string           `json:"sent_at"`
	Ended    hookdomain.Ended `json:"ended"`
	Status   int              `json:"status,omitempty"`
	Duration int64            `json:"duration"`
	Response *response        `json:"response,omitempty"`
}

type response struct {
	Headers    []hookdomain.Header `json:"headers,omitzero"`
	Body       string              `json:"body,omitempty"`
	BodyBase64 []byte              `json:"body_base64,omitzero"`
	Cut        bool                `json:"cut,omitempty"`
}

// masked is what a token is shown as.
const masked = "********"

func deliveryOf(c outbox.Call, whole bool) delivery {
	about, _ := c.About.(webhook.About) // every one the rules owe has it
	out := delivery{
		ID: c.ID, Seq: c.Seq, Organization: about.Organization, Service: about.Number, ServiceID: about.Service, Event: about.Event,
		State: c.State, Reason: c.Reason, Due: projection.FormatTime(c.Due), URL: c.URL, TLSVerify: !c.InsecureSSL,
	}
	headers := c.Headers
	if p, sent, ok := attemptAt(c); ok {
		out.Attempt = &attempt{Seq: c.Recorded.Seq, SentAt: projection.FormatTime(sent), Ended: p.Ended, Status: p.Status, Duration: p.Duration}
		if whole && p.Ended == hookdomain.Answered {
			out.Attempt.Response = &response{p.Headers, p.Body, p.BodyBase64, p.Cut}
		}
		if c.Stamp != nil {
			headers = slices.Concat(headers, c.Stamp(sent, c.Body))
		}
	}
	if !whole {
		return out
	}
	out.Body = string(c.Body)
	for _, h := range headers {
		if out.Headers == nil {
			out.Headers = map[string]string{}
		}
		if out.Headers[h.Name] = h.Value; h.Name == webhook.HeaderToken {
			out.Headers[h.Name] = masked
		}
	}
	return out
}

// attemptAt is what came of a call, and when it was sent.
func attemptAt(c outbox.Call) (p hookdomain.DeliveryAttempted, sent time.Time, ok bool) {
	if c.Recorded == nil {
		return p, sent, false
	}
	p, ok = c.Recorded.Payload.(hookdomain.DeliveryAttempted)
	return p, c.Recorded.At.Add(-time.Duration(p.Duration) * time.Second), ok
}
