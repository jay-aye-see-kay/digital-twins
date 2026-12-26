package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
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
	Seq int64 `json:"seq"`
	// RedeliveryOf is the delivery it sends again, for a redelivery.
	RedeliveryOf int64 `json:"redelivery_of,omitempty"`
	// DuplicateOf is the delivery it repeats, for one a fault rule made, and
	// Fault what a rule does to it.
	DuplicateOf int64      `json:"duplicate_of,omitempty"`
	Fault       *faultJSON `json:"fault,omitempty"`
	// App and AppID are left out for a repository's or an organisation's own
	// webhook, whose hook has which.
	App     string `json:"app,omitempty"`
	AppID   int64  `json:"app_id,omitempty"`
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
	// Attempt is what came of sending it, for an attempted one.
	Attempt *attemptJSON `json:"attempt,omitempty"`
}

// faultJSON is a rule of GET /_twin/faults, by its ID, and its effect.
type faultJSON struct {
	Rule   int64              `json:"rule"`
	Effect faultdomain.Effect `json:"effect"`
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

func (c *ownControl) webhooks(w http.ResponseWriter, _ *http.Request) {
	deliveries, err := c.twin.Webhooks()
	if err != nil {
		fail(w, err)
		return
	}
	settled, due := webhook.Settled(deliveries)
	out := webhooksJSON{Settled: settled, NextDue: dueBody(due), Deliveries: make([]deliveryJSON, len(deliveries))}
	for i, d := range deliveries {
		out.Deliveries[i] = deliveryBody(d)
	}
	control.WriteJSON(w, http.StatusOK, out)
}

func dueBody(due *time.Time) *string {
	if due == nil {
		return nil
	}
	return new(projection.FormatTime(*due))
}

// errDeliverBody is a number out of range, or something after the object.
var errDeliverBody = errors.New("out of range, or trailing data")

// errWaitBody is a wait for neither or both, or a number missing or out of range.
var errWaitBody = errors.New("give one condition, whole, and a timeout in range")

// deliverRequest is the body of POST /_twin/webhooks/deliver, which may be
// empty.
type deliverRequest struct {
	Max          *int   `json:"max"`
	FromSequence *int64 `json:"from_sequence"`
}

// deliverJSON is its answer: what it sent, and how things stand after.
type deliverJSON struct {
	Delivered []deliveryJSON `json:"delivered"`
	standingJSON
}

// standingJSON is how the deliveries stand.
type standingJSON struct {
	Settled bool    `json:"settled"`
	NextDue *string `json:"next_due"`
	// Withheld and Blocked are every one that is, not only those met here.
	Withheld []deliveryJSON `json:"withheld"`
	Blocked  []deliveryJSON `json:"blocked"`
	Seq      int64          `json:"seq"`
}

func standingBody(s twin.Standing) standingJSON {
	return standingJSON{Settled: s.Settled, NextDue: dueBody(s.NextDue), Withheld: briefBodies(s.Withheld), Blocked: briefBodies(s.Blocked), Seq: s.Seq}
}

// deliver runs outside exclusive, as all of the control plane does: it must not
// hold the twin while a consumer handles a delivery (twin.Deliver).
func (c *ownControl) deliver(w http.ResponseWriter, r *http.Request) {
	opts, err := deliverOptions(r.Body)
	if err != nil {
		fail(w, fmt.Errorf("%w: want {\"max\": n, \"from_sequence\": n}, each optional and 1 or more: %w", control.ErrBadRequest, err))
		return
	}
	done, err := c.twin.Deliver(r.Context(), opts)
	if err != nil {
		fail(w, err)
		return
	}
	control.WriteJSON(w, http.StatusOK, deliverJSON{Delivered: briefBodies(done.Sent), standingJSON: standingBody(done.Standing)})
}

func deliverOptions(body io.Reader) (twin.DeliverOptions, error) {
	var opts twin.DeliverOptions
	// To the end: net/http notices that a client has gone, which ends a hung
	// delivery, only once the body has been read.
	raw, err := io.ReadAll(body)
	if err != nil {
		return opts, fmt.Errorf("read: %w", err)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return opts, nil
	}
	var req deliverRequest
	if err := decodeOnly(raw, &req); err != nil {
		return opts, err
	}
	if req.Max != nil && *req.Max < 1 || req.FromSequence != nil && *req.FromSequence < 1 {
		return opts, errDeliverBody
	}
	if req.Max != nil {
		opts.Max = *req.Max
	}
	if req.FromSequence != nil {
		opts.FromSequence = *req.FromSequence
	}
	return opts, nil
}

// decodeOnly decodes raw, one JSON object with no unknown member.
func decodeOnly(raw []byte, out any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("decode: %w", err)
	}
	if dec.More() {
		return errDeliverBody
	}
	return nil
}

// maxWait is the longest timeout of POST /_twin/webhooks/wait, in seconds.
const maxWait = 3600

// waitRequest is the body of POST /_twin/webhooks/wait.
type waitRequest struct {
	Settled bool `json:"settled"`
	Until   *struct {
		Type  eventlog.Type `json:"type"`
		After *int64        `json:"after"`
	} `json:"until"`
	Timeout int64 `json:"timeout"`
}

// waitJSON is its answer: the event waited for, null if none was or it didn't
// come, and how things stand. Message is there when the timeout passed.
type waitJSON struct {
	Message string          `json:"message,omitempty"`
	Event   *eventlog.Event `json:"event"`
	standingJSON
}

// wait runs outside exclusive, as deliver does: others must be able to do what
// it waits for.
func (c *ownControl) wait(w http.ResponseWriter, r *http.Request) {
	opts, err := waitOptions(r.Body)
	if err != nil {
		fail(w, fmt.Errorf("%w: want {\"settled\": true, \"timeout\": seconds} or {\"until\": {\"type\": \"an event's\", \"after\": a sequence}, \"timeout\": seconds}, the timeout from 1 to %d: %w", control.ErrBadRequest, maxWait, err))
		return
	}
	got, err := c.twin.Wait(r.Context(), opts)
	if err != nil && !errors.Is(err, twin.ErrWaitTimeout) {
		fail(w, err)
		return
	}
	out := waitJSON{Event: got.Event, standingJSON: standingBody(got.Standing)}
	if err != nil {
		out.Message = err.Error()
		control.WriteJSON(w, statusFor(err), out)
		return
	}
	control.WriteJSON(w, http.StatusOK, out)
}

func waitOptions(body io.Reader) (twin.WaitOptions, error) {
	// To the end, as deliverOptions does, or a client that has gone is waited for.
	raw, err := io.ReadAll(body)
	if err != nil {
		return twin.WaitOptions{}, fmt.Errorf("read: %w", err)
	}
	var req waitRequest
	if err := decodeOnly(raw, &req); err != nil {
		return twin.WaitOptions{}, err
	}
	if req.Settled == (req.Until != nil) || req.Timeout < 1 || req.Timeout > maxWait {
		return twin.WaitOptions{}, errWaitBody
	}
	opts := twin.WaitOptions{Timeout: time.Duration(req.Timeout) * time.Second}
	if req.Until != nil {
		// after has no default: "from now" would miss what has just come.
		if req.Until.Type == "" || req.Until.After == nil || *req.Until.After < 0 {
			return twin.WaitOptions{}, errWaitBody
		}
		opts.Until, opts.After = req.Until.Type, *req.Until.After
	}
	return opts, nil
}

// briefBodies are the deliveries without their requests and the consumer's
// responses, which GET /_twin/webhooks has.
func briefBodies(ds []webhook.Delivery) []deliveryJSON {
	out := make([]deliveryJSON, len(ds))
	for i, d := range ds {
		b := deliveryBody(d)
		b.Headers, b.Body = nil, ""
		if b.Attempt != nil {
			b.Attempt.Response = nil
		}
		out[i] = b
	}
	return out
}

func deliveryBody(d webhook.Delivery) deliveryJSON {
	out := deliveryJSON{
		ID: d.ID, GUID: d.GUID, Seq: d.Seq, RedeliveryOf: d.RedeliveryOf, DuplicateOf: d.DuplicateOf, App: d.AppSlug, AppID: d.App, Event: d.Event, Action: d.Action,
		State: string(d.State), Reason: d.Reason, Due: projection.FormatTime(d.Due), Body: string(d.Body), Attempt: attemptBody(d.Attempt),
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
	if len(d.Headers) > 0 {
		out.Headers = make(map[string]string, len(d.Headers))
		for _, h := range d.Headers {
			out.Headers[h.Name] = h.Value
		}
	}
	return out
}

// fail writes an error from the twin with the status its class deserves.
func fail(w http.ResponseWriter, err error) { control.FailWith(w, statusFor(err), err) }

// statusFor is control.StatusFor, with the statuses of the webhooks' own errors.
func statusFor(err error) int {
	switch {
	case errors.Is(err, twin.ErrBroken): // whatever it stopped
	case errors.Is(err, twin.ErrNoWebhooks):
		return http.StatusNotImplemented
	case errors.Is(err, twin.ErrWaitTimeout):
		return http.StatusRequestTimeout
	case errors.Is(err, twin.ErrDeliveryStopped), errors.Is(err, twin.ErrWaitStopped):
		return http.StatusServiceUnavailable // the caller has gone, or the twin is stopping
	case errors.Is(err, twin.ErrDelivering), errors.Is(err, twin.ErrWallClockDelivers), errors.Is(err, twin.ErrNeverSettles):
		return http.StatusConflict
	}
	return control.StatusFor(err)
}
