package outbox

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Routes are the outbox's endpoints of the control plane, for control.New
// (docs/webhooks.md#driving-it):
//
//	GET  /_twin/webhooks          the calls, all or a page of them (listQuery), and
//	                              whether all is settled
//	POST /_twin/webhooks/deliver  send what is due, and say whether all is settled
//	POST /_twin/webhooks/wait     answer once all is settled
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
	// NextAfter is the "after" of the next page, left out if this is the last.
	NextAfter int64 `json:"next_after,omitempty"`
}

var errListQuery = errors.New("unknown, given twice or out of range")

// listQuery is the query of GET /_twin/webhooks, each part of it optional: after=ID,
// limit=n, state=owed,blocked and bodies=false. With none the answer is all there is.
func listQuery(given url.Values) (q Query, whole bool, err error) {
	whole = true
	for _, name := range slices.Sorted(maps.Keys(given)) {
		value, good := given[name][0], len(given[name]) == 1
		switch name {
		case "after":
			q.After, err = strconv.ParseInt(value, 10, 64)
			good = good && err == nil && q.After >= 0
		case "limit":
			q.Limit, err = strconv.Atoi(value)
			good = good && err == nil && q.Limit >= 1
		case "state":
			for s := range strings.SplitSeq(value, ",") {
				q.States = append(q.States, State(s))
				good = good && slices.Contains(states(), State(s))
			}
		case "bodies":
			whole = value == "true"
			good = good && (whole || value == "false")
		default:
			good = false
		}
		if !good {
			return Query{}, false, fmt.Errorf("%w: the query's %s: want after=ID, limit=n, state=owed,blocked or bodies=false: %w", control.ErrBadRequest, name, errListQuery)
		}
	}
	return q, whole, nil
}

func (c *routes) list(w http.ResponseWriter, r *http.Request) {
	q, whole, err := listQuery(r.URL.Query())
	if err != nil {
		fail(w, err)
		return
	}
	page, err := c.o.List(q)
	if err == nil && whole {
		err = completeAll(page.Calls)
	}
	if err != nil {
		fail(w, err)
		return
	}
	out := listJSON{Settled: page.Settled, NextDue: dueBody(page.NextDue), Deliveries: c.shown(page.Calls, whole)}
	if page.More {
		out.NextAfter = page.Calls[len(page.Calls)-1].ID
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

// errWaitBody is a wait for nothing, or a timeout missing or out of range.
var errWaitBody = errors.New("give both, and a timeout in range")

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
	Settled bool  `json:"settled"`
	Timeout int64 `json:"timeout"`
}

// waitJSON is its answer: how things stand. Message is there when the timeout passed.
type waitJSON struct {
	Message string `json:"message,omitempty"`
	standingJSON
}

// wait runs outside exclusive, as deliver does: others must be able to do what
// it waits for.
func (c *routes) wait(w http.ResponseWriter, r *http.Request) {
	timeout, err := waitTimeout(r.Body)
	if err != nil {
		fail(w, fmt.Errorf("%w: want {\"settled\": true, \"timeout\": seconds}, the timeout from 1 to %d: %w", control.ErrBadRequest, maxWait, err))
		return
	}
	got, err := c.o.Wait(r.Context(), timeout)
	if err != nil && !errors.Is(err, ErrWaitTimeout) {
		fail(w, err)
		return
	}
	out := waitJSON{standingJSON: c.standing(got)}
	if err != nil {
		out.Message = err.Error()
		control.WriteJSON(w, StatusFor(err), out)
		return
	}
	control.WriteJSON(w, http.StatusOK, out)
}

func waitTimeout(body io.Reader) (time.Duration, error) {
	// To the end, as deliverOptions does, or a client that has gone is waited for.
	raw, err := io.ReadAll(body)
	if err != nil {
		return 0, fmt.Errorf("read: %w", err)
	}
	var req waitRequest
	if err := decodeOnly(raw, &req); err != nil {
		return 0, err
	}
	if !req.Settled || req.Timeout < 1 || req.Timeout > maxWait {
		return 0, errWaitBody
	}
	return time.Duration(req.Timeout) * time.Second, nil
}

func fail(w http.ResponseWriter, err error) { control.FailWith(w, StatusFor(err), err) }

// StatusFor is control.StatusFor, with the statuses of the outbox's own errors.
func StatusFor(err error) int {
	switch {
	case errors.Is(err, ErrWaitTimeout):
		return http.StatusRequestTimeout
	case errors.Is(err, ErrDeliveryStopped), errors.Is(err, ErrWaitStopped):
		return http.StatusServiceUnavailable // the caller has gone, or the twin is stopping
	case errors.Is(err, ErrDelivering), errors.Is(err, ErrWallClockDelivers), errors.Is(err, ErrNeverSettles):
		return http.StatusConflict
	}
	return control.StatusFor(err)
}
