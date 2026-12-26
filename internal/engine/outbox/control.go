package outbox

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Routes are the outbox's endpoints of the control plane, for control.New
// (docs/webhooks.md#driving-it):
//
//	GET  /_twin/webhooks          every call, and whether all is settled
//	POST /_twin/webhooks/deliver  send what is due, and say whether all is settled
//	POST /_twin/webhooks/wait     answer once all is settled, or an event has come
//
// show is a call as the twin's JSON has it: whole, or without its request and the
// response, which the answers to the last two leave out.
func (o *Outbox) Routes(show func(c Call, whole bool) any) control.Routes {
	c := &routes{o: o, show: show}
	return control.Routes{
		"/_twin/webhooks":         {http.MethodGet: c.list},
		"/_twin/webhooks/deliver": {http.MethodPost: c.deliver},
		"/_twin/webhooks/wait":    {http.MethodPost: c.wait},
	}
}

type routes struct {
	o    *Outbox
	show func(c Call, whole bool) any
}

func (c *routes) shown(calls []Call, whole bool) []any {
	out := make([]any, len(calls))
	for i, call := range calls {
		out[i] = c.show(call, whole)
	}
	return out
}

// listJSON is GET /_twin/webhooks: every call, oldest first. Settled is whether
// nothing is still to be sent, and NextDue when the first that is falls due.
type listJSON struct {
	Settled    bool    `json:"settled"`
	NextDue    *string `json:"next_due"`
	Deliveries []any   `json:"deliveries"`
}

func (c *routes) list(w http.ResponseWriter, _ *http.Request) {
	calls, err := c.o.Read()
	if err != nil {
		fail(w, err)
		return
	}
	settled, due := Settled(calls)
	control.WriteJSON(w, http.StatusOK, listJSON{Settled: settled, NextDue: dueBody(due), Deliveries: c.shown(calls, true)})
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
	Delivered []any `json:"delivered"`
	standingJSON
}

// standingJSON is how the calls stand.
type standingJSON struct {
	Settled bool    `json:"settled"`
	NextDue *string `json:"next_due"`
	// Withheld and Blocked are every one that is, not only those met here.
	Withheld []any `json:"withheld"`
	Blocked  []any `json:"blocked"`
	Seq      int64 `json:"seq"`
}

func (c *routes) standing(s Standing) standingJSON {
	return standingJSON{Settled: s.Settled, NextDue: dueBody(s.NextDue), Withheld: c.shown(s.Withheld, false), Blocked: c.shown(s.Blocked, false), Seq: s.Seq}
}

// deliver runs outside exclusive, as all of the control plane does: it must not
// hold the twin while a consumer handles a delivery (Outbox.Deliver).
func (c *routes) deliver(w http.ResponseWriter, r *http.Request) {
	opts, err := deliverOptions(r.Body)
	if err != nil {
		fail(w, fmt.Errorf("%w: want {\"max\": n, \"from_sequence\": n}, each optional and 1 or more: %w", control.ErrBadRequest, err))
		return
	}
	done, err := c.o.Deliver(r.Context(), opts)
	if err != nil {
		fail(w, err)
		return
	}
	control.WriteJSON(w, http.StatusOK, deliverJSON{Delivered: c.shown(done.Sent, false), standingJSON: c.standing(done.Standing)})
}

func deliverOptions(body io.Reader) (DeliverOptions, error) {
	var opts DeliverOptions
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
func (c *routes) wait(w http.ResponseWriter, r *http.Request) {
	opts, err := waitOptions(r.Body)
	if err != nil {
		fail(w, fmt.Errorf("%w: want {\"settled\": true, \"timeout\": seconds} or {\"until\": {\"type\": \"an event's\", \"after\": a sequence}, \"timeout\": seconds}, the timeout from 1 to %d: %w", control.ErrBadRequest, maxWait, err))
		return
	}
	got, err := c.o.Wait(r.Context(), opts)
	if err != nil && !errors.Is(err, ErrWaitTimeout) {
		fail(w, err)
		return
	}
	out := waitJSON{Event: got.Event, standingJSON: c.standing(got.Standing)}
	if err != nil {
		out.Message = err.Error()
		control.WriteJSON(w, StatusFor(err), out)
		return
	}
	control.WriteJSON(w, http.StatusOK, out)
}

func waitOptions(body io.Reader) (WaitOptions, error) {
	// To the end, as deliverOptions does, or a client that has gone is waited for.
	raw, err := io.ReadAll(body)
	if err != nil {
		return WaitOptions{}, fmt.Errorf("read: %w", err)
	}
	var req waitRequest
	if err := decodeOnly(raw, &req); err != nil {
		return WaitOptions{}, err
	}
	if req.Settled == (req.Until != nil) || req.Timeout < 1 || req.Timeout > maxWait {
		return WaitOptions{}, errWaitBody
	}
	opts := WaitOptions{Timeout: time.Duration(req.Timeout) * time.Second}
	if req.Until != nil {
		// after has no default: "from now" would miss what has just come.
		if req.Until.Type == "" || req.Until.After == nil || *req.Until.After < 0 {
			return WaitOptions{}, errWaitBody
		}
		opts.Until, opts.After = req.Until.Type, *req.Until.After
	}
	return opts, nil
}

func fail(w http.ResponseWriter, err error) { control.FailWith(w, StatusFor(err), err) }

// StatusFor is control.StatusFor, with the statuses of the outbox's own errors.
func StatusFor(err error) int {
	switch {
	case errors.Is(err, engine.ErrBroken): // whatever it stopped
	case errors.Is(err, ErrWaitTimeout):
		return http.StatusRequestTimeout
	case errors.Is(err, ErrDeliveryStopped), errors.Is(err, ErrWaitStopped):
		return http.StatusServiceUnavailable // the caller has gone, or the twin is stopping
	case errors.Is(err, ErrDelivering), errors.Is(err, ErrWallClockDelivers), errors.Is(err, ErrNeverSettles):
		return http.StatusConflict
	}
	return control.StatusFor(err)
}
