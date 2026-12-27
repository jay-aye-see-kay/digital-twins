// Package control is the half of the /_twin control plane that every twin has:
// the harness's way to read and change the twin. It is not the service's API, so
// it is not authenticated, uses none of its error shapes, and shouldn't be
// reachable by anything but the test.
//
//	GET  /_twin/status    sequence, clock, pending and dropped counts, broken
//	GET  /_twin/events    every event as JSONL: a seed that rebuilds the twin
//	POST /_twin/events    append JSONL events through the one append function
//	GET  /_twin/clock     the clock
//	POST /_twin/clock     {"set": "<time>"} or {"advance": "<duration>"}
//	GET  /_twin/dropped   scheduled events refused when their time came, and the
//	                      twin's own that it refused
//	GET  /_twin/blobs     the blobs the log names (blobs.go)
//	GET  /_twin/blobs/{digest}  a blob's bytes, and PUT to store them
//
// A twin adds its own (Routes). Fault rules and consistency settings are among
// them in every twin, at /_twin/faults and /_twin/consistency: what a rule can do
// and what can lag are the service's, and that each is an event the harness causes
// is not. Reads and Causes make such an endpoint. Runner rules, at /_twin/runners in
// a twin that has jobs, differ in one value alone, and Runners makes theirs.
//
// Every write is the same as a seed line or an API write: it goes through
// engine.Shell.Append or its clock methods.
package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Routes are endpoints of the control plane: a handler for each method of each
// path, given whole ("/_twin/faults").
type Routes map[string]map[string]http.HandlerFunc

type control struct {
	twin   *engine.Shell
	routes Routes
}

// New serves /_twin/ for a twin on the engine, with the twin's own endpoints
// beside the engine's, which they can't replace.
func New(s *engine.Shell, own Routes) http.Handler {
	c := &control{twin: s, routes: maps.Clone(own)}
	if c.routes == nil {
		c.routes = Routes{}
	}
	maps.Copy(c.routes, Routes{
		"/_twin/status":  {http.MethodGet: c.status},
		"/_twin/events":  {http.MethodGet: c.events, http.MethodPost: c.appendEvents},
		"/_twin/clock":   {http.MethodGet: c.getClock, http.MethodPost: c.moveClock},
		"/_twin/dropped": {http.MethodGet: c.dropped},
		"/_twin/blobs":   {http.MethodGet: c.blobs},
	})
	return c
}

func (c *control) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	methods, ok := c.routes[strings.TrimSuffix(r.URL.Path, "/")]
	if !ok && strings.HasPrefix(r.URL.Path, BlobPath) {
		methods, ok = map[string]http.HandlerFunc{http.MethodGet: c.getBlob, http.MethodPut: c.putBlob}, true
	}
	if !ok {
		WriteJSON(w, http.StatusNotFound, messageJSON{Message: "no such control endpoint: " + r.URL.Path})
		return
	}
	h, ok := methods[r.Method]
	if !ok {
		allowed := slices.Sorted(maps.Keys(methods))
		w.Header().Set("Allow", strings.Join(allowed, ", "))
		WriteJSON(w, http.StatusMethodNotAllowed, messageJSON{Message: fmt.Sprintf("%s is not allowed here; use %s", r.Method, strings.Join(allowed, " or "))})
		return
	}
	h(w, r)
}

// Reads is an endpoint that answers what read gives, as JSON.
func Reads(read func(ctx context.Context) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, err := read(r.Context())
		if err != nil {
			Fail(w, err)
			return
		}
		WriteJSON(w, http.StatusOK, v)
	}
}

// Beside is a twin's handler: api, and the control plane at /_twin/. A path is taken as
// it was asked for: http.ServeMux would first clean it, and send whoever asks for
// organizations//builds to the organisation called builds.
func Beside(api, control http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/_twin/") {
			control.ServeHTTP(w, r)
			return
		}
		api.ServeHTTP(w, r)
	})
}

// Causes is an endpoint that appends one event as the harness, and answers as POST
// /_twin/events with the event's line would. decode reads the event from the body,
// and when it is to happen if the body says ("at", as the line has it): nil is
// now. The decoder refuses members its target lacks. want says what the body
// should have been, for the refusal of one decode fails on.
func Causes(s *engine.Shell, want string, decode func(body *json.Decoder) (at *string, p eventlog.Payload, err error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		at, p, err := decode(dec)
		if err != nil {
			Fail(w, fmt.Errorf("%w: want %s: %w", ErrBadRequest, want, err))
			return
		}
		cause(w, s, at, p)
	}
}

// Clears is Causes for an event that takes nothing from the request.
func Clears(s *engine.Shell, p eventlog.Payload) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { cause(w, s, nil, p) }
}

// cause appends one harness event through Shell.Append, as a JSONL line.
func cause(w http.ResponseWriter, s *engine.Shell, at *string, p eventlog.Payload) {
	line := struct {
		At      *string          `json:"at,omitempty"`
		Actor   string           `json:"actor"`
		Type    eventlog.Type    `json:"type"`
		Payload eventlog.Payload `json:"payload"`
	}{at, eventlog.HarnessActor, p.EventType(), p}
	raw, err := json.Marshal(line)
	if err != nil {
		Fail(w, fmt.Errorf("encode event: %w", err))
		return
	}
	appended, _, err := s.Append(bytes.NewReader(raw))
	answerAppend(w, appended, 0, err)
}

// messageJSON is the shape of the control plane's own refusals.
type messageJSON struct {
	Message string `json:"message"`
}

// WriteJSON answers with v.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

// Fail writes an error from the engine with the status its class deserves.
func Fail(w http.ResponseWriter, err error) {
	FailWith(w, StatusFor(err), err)
}

// FailWith writes an error with a status, for one of a twin's own.
func FailWith(w http.ResponseWriter, status int, err error) {
	WriteJSON(w, status, messageJSON{Message: err.Error()})
}

// StatusFor is the status an error of the engine's deserves, and 500 for any
// other.
func StatusFor(err error) int {
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		return http.StatusRequestEntityTooLarge
	case errors.Is(err, engine.ErrBroken):
		return http.StatusInternalServerError
	case errors.Is(err, engine.ErrNoBlobs):
		return http.StatusNotImplemented
	case errors.Is(err, eventlog.ErrDecode), errors.Is(err, clock.ErrPrecision), errors.Is(err, clock.ErrRange),
		errors.Is(err, ErrBadRequest), errors.Is(err, blob.ErrCut):
		return http.StatusBadRequest
	case errors.Is(err, clock.ErrBackwards), errors.Is(err, clock.ErrWallClock), errors.Is(err, eventlog.ErrClockFixed):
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

// ErrBadRequest is a request the control plane can't understand.
var ErrBadRequest = errors.New("bad request")

type clockJSON struct {
	Now         string `json:"now"`
	Mode        string `json:"mode"`
	StepSeconds int64  `json:"step_seconds"`
}

func clockBody(s engine.ClockState) clockJSON {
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
	RefusedOwn int       `json:"refused_own"`
}

func (c *control) status(w http.ResponseWriter, _ *http.Request) {
	s := c.twin.Status()
	out := statusJSON{
		Seq: s.Seq, Now: projection.FormatTime(s.Clock.Now), Clock: clockBody(s.Clock),
		Pending: s.Pending, Dropped: s.Dropped, RandomSeed: s.RandomSeed, RefusedOwn: s.RefusedOwn,
	}
	if s.NextDue != nil {
		out.NextDue = new(projection.FormatTime(*s.NextDue))
	}
	if s.Broken != nil {
		out.Broken = new(s.Broken.Error())
	}
	WriteJSON(w, http.StatusOK, out)
}

func (c *control) events(w http.ResponseWriter, _ *http.Request) {
	var buf bytes.Buffer
	if err := c.twin.Save(&buf); err != nil {
		Fail(w, err)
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
	if err != nil && line > 0 {
		err = fmt.Errorf("line %d: %w", line, err)
	}
	answerAppend(w, appended, line, err)
}

func answerAppend(w http.ResponseWriter, appended []eventlog.Event, line int, err error) {
	if appended == nil {
		appended = []eventlog.Event{}
	}
	if err != nil {
		WriteJSON(w, StatusFor(err), appendJSON{Message: err.Error(), Line: line, Appended: appended})
		return
	}
	WriteJSON(w, http.StatusOK, appendJSON{Appended: appended})
}

func (c *control) getClock(w http.ResponseWriter, _ *http.Request) {
	WriteJSON(w, http.StatusOK, clockBody(c.twin.ReadClock()))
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
		Fail(w, fmt.Errorf("%w: want {\"set\": \"<time>\"} or {\"advance\": \"<duration>\"}: %w", ErrBadRequest, err))
		return
	}
	if (req.Set == nil) == (req.Advance == nil) {
		Fail(w, fmt.Errorf("%w: give exactly one of \"set\" (an RFC 3339 time) and \"advance\" (a duration such as \"90s\" or \"1h\")", ErrBadRequest))
		return
	}
	var (
		state   engine.ClockState
		dropped []eventlog.Dropped
		err     error
	)
	if req.Set != nil {
		var at time.Time
		if at, err = time.Parse(time.RFC3339, *req.Set); err != nil {
			Fail(w, fmt.Errorf("%w: set %q: %w", ErrBadRequest, *req.Set, err))
			return
		}
		state, dropped, err = c.twin.SetClock(at)
	} else {
		var d time.Duration
		if d, err = time.ParseDuration(*req.Advance); err != nil {
			Fail(w, fmt.Errorf("%w: advance %q: %w", ErrBadRequest, *req.Advance, err))
			return
		}
		state, dropped, err = c.twin.AdvanceClock(d)
	}
	if err != nil {
		Fail(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, moveClockResponse{clockJSON: clockBody(state), Dropped: droppedBody(dropped)})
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
	refused := c.twin.RefusedOwn()
	own := make([]refusedJSON, len(refused))
	for i, r := range refused {
		own[i] = refusedJSON{After: r.After, Event: r.Event}
	}
	WriteJSON(w, http.StatusOK, struct {
		Dropped    []droppedJSON `json:"dropped"`
		RefusedOwn []refusedJSON `json:"refused_own"`
	}{droppedBody(c.twin.Dropped()), own})
}

// refusedJSON is an event that the twin made itself and refused, which says why, and the
// sequence number of the last event before it.
type refusedJSON struct {
	After int64          `json:"after"`
	Event eventlog.Event `json:"event"`
}
