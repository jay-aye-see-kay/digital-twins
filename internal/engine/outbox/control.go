package outbox

import (
	"errors"
	"fmt"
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
//	GET  /__control/webhooks          the calls, all or a page of them (listQuery), and
//	                              whether all is settled
//	DELETE /__control/webhooks        let those go that are blocked, and answer as a GET
//	POST /__control/webhooks/deliver  send what is due, and say whether all is settled
//	POST /__control/webhooks/wait     answer once all is settled
//
// show is a call as the twin's JSON has it: whole, or without its request and the
// response, which the answers to the last two leave out.
func (o *Outbox) Routes(show func(c Call, whole bool) any) control.Routes {
	c := &routes{o: o, show: show}
	return control.Routes{
		"/__control/webhooks":         {http.MethodGet: c.list, http.MethodDelete: c.letGo},
		"/__control/webhooks/deliver": {http.MethodPost: c.deliver},
		"/__control/webhooks/wait":    {http.MethodPost: c.wait},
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

// listJSON is GET /__control/webhooks: every call, oldest first. Settled is whether
// nothing is still to be sent, and NextDue when the first that is falls due.
type listJSON struct {
	Settled    bool    `json:"settled"`
	NextDue    *string `json:"next_due"`
	Deliveries []any   `json:"deliveries"`
	// NextAfter is the "after" of the next page, left out if this is the last.
	NextAfter int64 `json:"next_after,omitempty"`
}

var errListQuery = errors.New("unknown, given twice or out of range")

// listQuery is the query of GET /__control/webhooks, each part of it optional: after=ID,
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
			return Query{}, false, fmt.Errorf("%w: the query's %s: %w; want after=ID, limit=n, state=owed,blocked or bodies=false", control.ErrBadRequest, name, errListQuery)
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
	q.Bodiless = !whole
	page, err := c.o.List(q)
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

// letGo has the blocked calls be withheld, as nothing else has them settle.
func (c *routes) letGo(w http.ResponseWriter, r *http.Request) {
	if _, _, err := listQuery(r.URL.Query()); err != nil {
		fail(w, err)
		return
	}
	if err := c.o.LetGo(); err != nil {
		fail(w, err)
		return
	}
	c.list(w, r)
}

func dueBody(due *time.Time) *string {
	if due == nil {
		return nil
	}
	return new(projection.FormatTime(*due))
}

// deliverRequest is the body of POST /__control/webhooks/deliver, which may be
// empty.
type deliverRequest struct {
	Max *int `json:"max"`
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
	body, err := control.Body[deliverRequest](r)
	limit := 0 // the usual one
	if err == nil && body.Max != nil {
		if limit = *body.Max; limit < 1 {
			err = fmt.Errorf("%w: max can't be %d", control.ErrBadRequest, limit)
		}
	}
	if err != nil {
		fail(w, control.Wants(`{"max": n}, which is optional and 1 or more`, err))
		return
	}
	done, err := c.o.Deliver(r.Context(), limit)
	if err != nil {
		fail(w, err)
		return
	}
	control.WriteJSON(w, http.StatusOK, deliverJSON{Delivered: c.shown(done.Sent, false), standingJSON: c.standing(done.Standing)})
}

// The timeout of POST /__control/webhooks/wait in seconds, if none is given, and at most.
const (
	defaultWait = 60
	maxWait     = 3600
)

// waitRequest is the body of POST /__control/webhooks/wait, which may be empty.
type waitRequest struct {
	Timeout *int64 `json:"timeout"`
}

// waitJSON is its answer: how things stand. Message is there when the timeout passed.
type waitJSON struct {
	Message string `json:"message,omitempty"`
	standingJSON
}

// wait runs outside exclusive, as deliver does: others must be able to do what
// it waits for.
func (c *routes) wait(w http.ResponseWriter, r *http.Request) {
	body, err := control.Body[waitRequest](r)
	seconds := int64(defaultWait)
	if body.Timeout != nil {
		seconds = *body.Timeout
	}
	if err == nil && (seconds < 1 || seconds > maxWait) {
		err = fmt.Errorf("%w: timeout can't be %d", control.ErrBadRequest, seconds)
	}
	if err != nil {
		fail(w, control.Wants(fmt.Sprintf(`{"timeout": seconds}, which is optional and from 1 to %d`, maxWait), err))
		return
	}
	got, err := c.o.Wait(r.Context(), time.Duration(seconds)*time.Second)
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

func fail(w http.ResponseWriter, err error) { control.FailWith(w, StatusFor(err), err) }

// StatusFor is control.StatusFor, with the statuses of the outbox's own errors.
func StatusFor(err error) int {
	switch {
	case errors.Is(err, ErrWaitTimeout):
		return http.StatusRequestTimeout
	case errors.Is(err, ErrDeliveryStopped), errors.Is(err, ErrWaitStopped):
		return http.StatusServiceUnavailable // the caller has gone, or the twin is stopping
	case errors.Is(err, ErrDelivering), errors.Is(err, ErrDeliversItself), errors.Is(err, ErrNeverSettles):
		return http.StatusConflict
	}
	return control.StatusFor(err)
}
