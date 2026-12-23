package server

import (
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// webhooksJSON is GET /_twin/webhooks: every delivery, oldest first
// (docs/webhooks.md#driving-it). Settled is whether nothing is still to be
// sent, and NextDue when the first that is falls due.
type webhooksJSON struct {
	Settled    bool           `json:"settled"`
	NextDue    *string        `json:"next_due"`
	Deliveries []deliveryJSON `json:"deliveries"`
}

type deliveryJSON struct {
	ID   int64  `json:"id"`
	GUID string `json:"guid"`
	// Seq is the sequence of the event that caused it.
	Seq     int64  `json:"seq"`
	App     string `json:"app"`
	AppID   int64  `json:"app_id"`
	Event   string `json:"event"`
	Action  string `json:"action,omitempty"`
	State   string `json:"state"`
	Reason  string `json:"reason,omitempty"`
	Due     string `json:"due"`
	Install *int64 `json:"installation_id"`
	Repo    *int64 `json:"repository_id"`
	// Hook is the webhook's configuration as it was, without its secret.
	Hook hookJSON `json:"hook"`
	// Headers and Body are the request, Body exactly as it is signed and sent.
	Headers map[string]string `json:"headers,omitempty"`
	Body    string            `json:"body,omitempty"`
}

type hookJSON struct {
	ID          int64  `json:"id"`
	URL         string `json:"url"`
	ContentType string `json:"content_type"`
	InsecureSSL bool   `json:"insecure_ssl"`
}

func (c *control) webhooks(w http.ResponseWriter, _ *http.Request) {
	deliveries, err := c.twin.Webhooks()
	if err != nil {
		fail(w, err)
		return
	}
	out := webhooksJSON{Settled: true, Deliveries: make([]deliveryJSON, len(deliveries))}
	for i, d := range deliveries {
		out.Deliveries[i] = deliveryBody(d)
		if d.State == webhook.Owed {
			out.Settled = false
			if due := projection.FormatTime(d.Due); out.NextDue == nil || due < *out.NextDue {
				out.NextDue = &due
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func deliveryBody(d webhook.Delivery) deliveryJSON {
	out := deliveryJSON{
		ID: d.ID, GUID: d.GUID, Seq: d.Seq, App: d.AppSlug, AppID: d.App, Event: d.Event, Action: d.Action,
		State: string(d.State), Reason: d.Reason, Due: projection.FormatTime(d.Due), Body: string(d.Body),
		Hook: hookJSON{ID: d.Hook.ID, URL: d.Hook.URL, ContentType: d.Hook.ContentType, InsecureSSL: d.Hook.InsecureSSL},
	}
	if d.Installation != 0 {
		out.Install = &d.Installation
	}
	if d.Repo != 0 {
		out.Repo = &d.Repo
	}
	if len(d.Headers) > 0 {
		out.Headers = make(map[string]string, len(d.Headers))
		for _, h := range d.Headers {
			out.Headers[h.Name] = h.Value
		}
	}
	return out
}
