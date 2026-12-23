package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
)

// control is the /_twin control plane: the harness's way to read and change
// the twin. It is not GitHub's API, so it is not authenticated, uses no GitHub
// error shapes, and shouldn't be reachable by anything but the test.
//
//	GET  /_twin/status    sequence, clock, pending and dropped counts, broken
//	GET  /_twin/events    every event as JSONL: a seed that rebuilds the twin
//	POST /_twin/events    append JSONL events through the one append function
//	GET  /_twin/clock     the clock
//	POST /_twin/clock     {"set": "<time>"} or {"advance": "<duration>"}
//	GET  /_twin/dropped   scheduled events refused when their time came
//	GET  /_twin/faults    the fault rules in force, and what each has done
//	POST /_twin/faults    script a fault rule (a fault_scripted event)
//	DELETE /_twin/faults  clear the rules (a faults_cleared event)
//	GET  /_twin/consistency  the consistency settings in force
//	POST /_twin/consistency  change them (a consistency_set event)
//	GET  /_twin/limits    GitHub's limits the harness sets (card 076)
//	POST /_twin/limits    change them (an invitation_limits_set event)
//	GET  /_twin/webhooks  the deliveries Apps' webhooks are owed (control_webhooks.go)
//	POST /_twin/webhooks/deliver  send what is due, and say whether all is settled
//	POST /_twin/webhooks/wait  answer once all is settled, or an event has come
//	GET  /_twin/blobs     the blobs the log names (control_blobs.go)
//	GET  /_twin/blobs/{digest}  a blob's bytes, and PUT to store them
//
// Every write is the same as a seed line or, later, an API write: it goes
// through twin.Append or the log's clock methods.
type control struct {
	twin *twin.Twin
}

func (c *control) routes() map[string]map[string]http.HandlerFunc {
	return map[string]map[string]http.HandlerFunc{
		"/_twin/status":      {http.MethodGet: c.status},
		"/_twin/events":      {http.MethodGet: c.events, http.MethodPost: c.appendEvents},
		"/_twin/clock":       {http.MethodGet: c.getClock, http.MethodPost: c.moveClock},
		"/_twin/dropped":     {http.MethodGet: c.dropped},
		"/_twin/faults":      {http.MethodGet: c.faults, http.MethodPost: c.scriptFault, http.MethodDelete: c.clearFaults},
		"/_twin/consistency": {http.MethodGet: c.consistency, http.MethodPost: c.setConsistency},
		"/_twin/limits":      {http.MethodGet: c.limits, http.MethodPost: c.setLimits},
		"/_twin/webhooks":    {http.MethodGet: c.webhooks},
		"/_twin/blobs":       {http.MethodGet: c.blobs},

		"/_twin/webhooks/deliver": {http.MethodPost: c.deliver},
		"/_twin/webhooks/wait":    {http.MethodPost: c.wait},
	}
}

func (c *control) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	methods, ok := c.routes()[strings.TrimSuffix(r.URL.Path, "/")]
	if !ok && strings.HasPrefix(r.URL.Path, blobPath) {
		methods, ok = map[string]http.HandlerFunc{http.MethodGet: c.getBlob, http.MethodPut: c.putBlob}, true
	}
	if !ok {
		writeJSON(w, http.StatusNotFound, errorBody{Message: "no such control endpoint: " + r.URL.Path})
		return
	}
	h, ok := methods[r.Method]
	if !ok {
		allowed := make([]string, 0, len(methods))
		for m := range methods {
			allowed = append(allowed, m)
		}
		slices.Sort(allowed)
		w.Header().Set("Allow", strings.Join(allowed, ", "))
		writeJSON(w, http.StatusMethodNotAllowed, errorBody{Message: fmt.Sprintf("%s is not allowed here; use %s", r.Method, strings.Join(allowed, " or "))})
		return
	}
	h(w, r)
}

// fail writes an error from the twin with the status its class deserves.
func fail(w http.ResponseWriter, err error) {
	writeJSON(w, statusFor(err), errorBody{Message: err.Error()})
}

func statusFor(err error) int {
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		return http.StatusRequestEntityTooLarge
	case errors.Is(err, twin.ErrBroken):
		return http.StatusInternalServerError
	case errors.Is(err, twin.ErrNoWebhooks), errors.Is(err, twin.ErrNoBlobs):
		return http.StatusNotImplemented
	case errors.Is(err, twin.ErrWaitTimeout):
		return http.StatusRequestTimeout
	case errors.Is(err, twin.ErrDeliveryStopped), errors.Is(err, twin.ErrWaitStopped):
		return http.StatusServiceUnavailable // the caller has gone, or the twin is stopping
	case errors.Is(err, eventlog.ErrDecode), errors.Is(err, clock.ErrPrecision), errors.Is(err, errBadRequest),
		errors.Is(err, blob.ErrCut):
		return http.StatusBadRequest
	case errors.Is(err, clock.ErrBackwards), errors.Is(err, clock.ErrWallClock), errors.Is(err, eventlog.ErrClockFixed),
		errors.Is(err, twin.ErrDelivering), errors.Is(err, twin.ErrWallClockDelivers), errors.Is(err, twin.ErrNeverSettles):
		return http.StatusConflict
	case errors.Is(err, eventlog.ErrInvalid), errors.Is(err, eventlog.ErrReference), errors.Is(err, eventlog.ErrExists),
		errors.Is(err, eventlog.ErrNotAllowed), errors.Is(err, eventlog.ErrUnknownType), errors.Is(err, eventlog.ErrTimestamp),
		errors.Is(err, eventlog.ErrScheduled), errors.Is(err, eventlog.ErrNoClock), errors.Is(err, eventlog.ErrSequence),
		errors.Is(err, blob.ErrMismatch):
		return http.StatusUnprocessableEntity
	case errors.Is(err, blob.ErrDigest):
		return http.StatusBadRequest // likewise one in a path: a bad one in an event is ErrInvalid
	case errors.Is(err, blob.ErrMissing):
		return http.StatusNotFound // asked for by itself: a domain wraps what an event lacks as ErrReference
	}
	return http.StatusInternalServerError
}

// errBadRequest is a request the control plane can't understand.
var errBadRequest = errors.New("bad request")

type clockJSON struct {
	Now         string `json:"now"`
	Mode        string `json:"mode"`
	StepSeconds int64  `json:"step_seconds"`
}

func clockBody(s twin.ClockState) clockJSON {
	return clockJSON{Now: projection.FormatTime(s.Now), Mode: s.Mode.String(), StepSeconds: int64(s.Step / time.Second)}
}

type statusJSON struct {
	Seq        int64     `json:"seq"`
	Now        string    `json:"now"`
	Clock      clockJSON `json:"clock"`
	Pending    int       `json:"pending"`
	NextDue    *string   `json:"next_due"`
	Dropped    int       `json:"dropped"`
	RandomSeed uint64    `json:"random_seed"`
	Broken     *string   `json:"broken"`
}

func (c *control) status(w http.ResponseWriter, _ *http.Request) {
	s := c.twin.Status()
	out := statusJSON{
		Seq: s.Seq, Now: projection.FormatTime(s.Clock.Now), Clock: clockBody(s.Clock),
		Pending: s.Pending, Dropped: s.Dropped, RandomSeed: s.RandomSeed,
	}
	if s.NextDue != nil {
		out.NextDue = new(projection.FormatTime(*s.NextDue))
	}
	if s.Broken != nil {
		out.Broken = new(s.Broken.Error())
	}
	writeJSON(w, http.StatusOK, out)
}

func (c *control) events(w http.ResponseWriter, _ *http.Request) {
	var buf bytes.Buffer
	if err := c.twin.Save(&buf); err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	_, _ = w.Write(buf.Bytes())
}

type appendJSON struct {
	Message  string           `json:"message,omitempty"`
	Line     int              `json:"line,omitempty"`
	Appended []eventlog.Event `json:"appended"`
}

func (c *control) appendEvents(w http.ResponseWriter, r *http.Request) {
	appended, line, err := c.twin.Append(r.Body)
	if appended == nil {
		appended = []eventlog.Event{}
	}
	if err != nil {
		if line > 0 {
			err = fmt.Errorf("line %d: %w", line, err)
		}
		writeJSON(w, statusFor(err), appendJSON{Message: err.Error(), Line: line, Appended: appended})
		return
	}
	writeJSON(w, http.StatusOK, appendJSON{Appended: appended})
}

func (c *control) getClock(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, clockBody(c.twin.ReadClock()))
}

type moveClockRequest struct {
	Set     *string `json:"set"`
	Advance *string `json:"advance"`
}

type moveClockResponse struct {
	clockJSON
	Dropped []droppedJSON `json:"dropped"`
}

func (c *control) moveClock(w http.ResponseWriter, r *http.Request) {
	var req moveClockRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		fail(w, fmt.Errorf("%w: want {\"set\": \"<time>\"} or {\"advance\": \"<duration>\"}: %w", errBadRequest, err))
		return
	}
	if (req.Set == nil) == (req.Advance == nil) {
		fail(w, fmt.Errorf("%w: give exactly one of \"set\" (an RFC 3339 time) and \"advance\" (a duration such as \"90s\" or \"1h\")", errBadRequest))
		return
	}
	var (
		state   twin.ClockState
		dropped []eventlog.Dropped
		err     error
	)
	if req.Set != nil {
		var at time.Time
		if at, err = time.Parse(time.RFC3339, *req.Set); err != nil {
			fail(w, fmt.Errorf("%w: set %q: %w", errBadRequest, *req.Set, err))
			return
		}
		state, dropped, err = c.twin.SetClock(at)
	} else {
		var d time.Duration
		if d, err = time.ParseDuration(*req.Advance); err != nil {
			fail(w, fmt.Errorf("%w: advance %q: %w", errBadRequest, *req.Advance, err))
			return
		}
		state, dropped, err = c.twin.AdvanceClock(d)
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, moveClockResponse{clockJSON: clockBody(state), Dropped: droppedBody(dropped)})
}

type droppedJSON struct {
	Event eventlog.Event `json:"event"`
	Error string         `json:"error"`
}

func droppedBody(dropped []eventlog.Dropped) []droppedJSON {
	out := make([]droppedJSON, 0, len(dropped))
	for _, d := range dropped {
		out = append(out, droppedJSON{Event: d.Event, Error: d.Err.Error()})
	}
	return out
}

func (c *control) dropped(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, struct {
		Dropped []droppedJSON `json:"dropped"`
	}{droppedBody(c.twin.Dropped())})
}
