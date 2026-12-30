// Package control is the half of the control plane, /__control/, that every twin has:
// the harness's way to read and change the twin. It is not the service's API, so
// it is not authenticated, uses none of its error shapes, and shouldn't be
// reachable by anything but the test. It has only what no reasonable call of the
// service's API can do (docs/one-state.md#setting-a-world-up).
//
//	GET  /__control/          what there is
//	GET  /__control/status    the build, the last write's number, the clock, what is due next, the
//	                      webhooks that wait, and how many writes of its own the twin refused
//	GET  /__control/clock     the clock
//	POST /__control/clock     {"advance": "<duration>"}, {"set": "<time>"} or {"run": true}
//
// A twin adds its own (Routes), in the same shape: Settings are read and changed with GET and
// PUT, and Rules are listed, added to and cleared with GET, POST and DELETE. A PUT leaves out
// what it doesn't change, and whatever changes something answers what a GET then would.
//
// Every write goes the way that an API's does: engine.Shell.Do.
package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Routes are endpoints of the control plane: a handler for each method of each
// path, given whole ("/__control/faults"), with a part of it in braces for any
// ("/__control/users/{login}"), as http.ServeMux has its patterns.
type Routes map[string]map[string]http.HandlerFunc

// SnapshotPath is served by command.Worlds, as a world can't take its own place.
const SnapshotPath = "/__control/snapshot"

type control struct {
	twin    *engine.Shell
	waiting func() (int, error)
	routes  *http.ServeMux
}

// New serves /__control/ for a twin on the engine, with the twin's own endpoints
// beside the engine's, which they can't replace. waiting is how many webhooks aren't settled
// (outbox.Outbox.Waiting), asked holding the twin, nil for a twin that has none.
func New(s *engine.Shell, waiting func() (int, error), own Routes) http.Handler {
	c := &control{twin: s, waiting: waiting, routes: http.NewServeMux()}
	routes := Routes{}
	maps.Copy(routes, own)
	maps.Copy(routes, Routes{
		"/__control/status": {http.MethodGet: Reads(s, c.status)},
		"/__control/clock":  {http.MethodGet: c.getClock, http.MethodPost: c.moveClock},
	})
	there := map[string][]string{SnapshotPath: {http.MethodGet, http.MethodPut}}
	for path, methods := range routes {
		c.routes.Handle(path, byMethod(methods))
		there[path] = slices.Sorted(maps.Keys(methods))
	}
	c.routes.Handle("/__control", byMethod(map[string]http.HandlerFunc{http.MethodGet: func(w http.ResponseWriter, _ *http.Request) {
		WriteJSON(w, http.StatusOK, map[string]any{"endpoints": there})
	}}))
	c.routes.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, http.StatusNotFound, messageJSON{Message: "no such control endpoint: " + r.URL.Path + "; GET /__control/ lists those there are"})
	})
	return c
}

// ServeHTTP takes a path with a slash at its end as one without.
func (c *control) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasSuffix(r.URL.Path, "/") {
		r = r.Clone(r.Context())
		r.URL.Path, r.URL.RawPath = strings.TrimSuffix(r.URL.Path, "/"), strings.TrimSuffix(r.URL.RawPath, "/")
	}
	c.routes.ServeHTTP(w, r)
}

// byMethod is a path's handler, which refuses a method that it hasn't in the control plane's
// own shape.
func byMethod(methods map[string]http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h, ok := methods[r.Method]; ok {
			h(w, r)
			return
		}
		allowed := slices.Sorted(maps.Keys(methods))
		w.Header().Set("Allow", strings.Join(allowed, ", "))
		WriteJSON(w, http.StatusMethodNotAllowed, messageJSON{Message: fmt.Sprintf("%s is not allowed here; use %s", r.Method, strings.Join(allowed, " or "))})
	})
}

// Read is what a GET answers, as JSON. It is asked holding the twin.
type Read func(ctx context.Context) (any, error)

// Reads is an endpoint that answers what read gives.
func Reads(s *engine.Shell, read Read) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		arrange(w, r, s, func(ctx context.Context, _ projection.DB, _ engine.Doer) (any, error) { return read(ctx) })
	}
}

// Beside is a twin's handler: api, and the control plane at /__control/. A path is taken as
// it was asked for: http.ServeMux would first clean it, and send whoever asks for
// organizations//builds to the organisation called builds.
func Beside(api, control http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/__control/") {
			control.ServeHTTP(w, r)
			return
		}
		api.ServeHTTP(w, r)
	})
}

// Settings are the endpoints of settings: read gives those in force, and a PUT of a T changes
// them by the write that is made of it. want says what the body should be, for the refusal of
// one that isn't.
func Settings[T any](s *engine.Shell, read Read, want string, write func(body T) (eventlog.Payload, error)) map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{http.MethodGet: Reads(s, read), http.MethodPut: Causes(s, read, want, write)}
}

// Rules are the endpoints of a list of rules: read gives those in force, a POST of a T adds
// one, and a DELETE does the write that clears them. want is Settings's.
func Rules[T any](s *engine.Shell, read Read, want string, write func(body T) (eventlog.Payload, error), clears eventlog.Payload) map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		http.MethodGet: Reads(s, read), http.MethodPost: Causes(s, read, want, write),
		http.MethodDelete: func(w http.ResponseWriter, r *http.Request) { cause(w, r, s, read, clears) },
	}
}

// Causes is an endpoint that does one write as the harness, made of a T that the body has,
// and then answers what read gives. want is Settings's.
func Causes[T any](s *engine.Shell, read Read, want string, write func(body T) (eventlog.Payload, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := Body[T](r)
		var p eventlog.Payload
		if err == nil {
			p, err = write(body)
		}
		if err != nil {
			Fail(w, Wants(want, err))
			return
		}
		cause(w, r, s, read, p)
	}
}

// Body is a request's body as a T, the zero one if there is none. It refuses members that a T
// lacks, and anything after it.
func Body[T any](r *http.Request) (body T, err error) {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return body, fmt.Errorf("%w: %w", ErrBadRequest, err)
	}
	if len(bytes.TrimSpace(raw)) > 0 {
		err = Onto(raw, &body)
	}
	return body, err
}

// Onto has v be as JSON says. What that leaves out stays as v has it.
func Onto(raw []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	err := dec.Decode(v)
	if wrong, ok := errors.AsType[*json.UnmarshalTypeError](err); ok {
		return Of(wrong.Field, fmt.Errorf("%w: a JSON %s won't do", ErrBadRequest, wrong.Value))
	}
	if _, ok := errors.AsType[*json.SyntaxError](err); ok || errors.Is(err, io.ErrUnexpectedEOF) {
		return fmt.Errorf("%w: it isn't JSON: %w", ErrBadRequest, err)
	}
	if err != nil {
		return fmt.Errorf("%w: %s", ErrBadRequest, strings.TrimPrefix(err.Error(), "json: "))
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: there is something after the JSON", ErrBadRequest)
	}
	return nil
}

// Wants is an error of a body with what it should be.
func Wants(want string, err error) error { return fmt.Errorf("%w; want %s", err, want) }

// Write is a write, and the member of the body that asks for it, which a refusal of it names.
type Write struct {
	Member string
	eventlog.Draft
}

// By is a write that somebody does for a member of the body, "" for no one of them.
func By(actor, member string, p eventlog.Payload) Write {
	return Write{Member: member, Draft: eventlog.By(actor, p)}
}

// Of is an error with the member of the body that it is about, "" for none.
func Of(member string, err error) error {
	if err == nil || member == "" {
		return err
	}
	return fmt.Errorf("%s: %w", member, err)
}

// OfReference is Of for a write that names nothing but who does it, which the member says.
func OfReference(member string, err error) error {
	if errors.Is(err, eventlog.ErrReference) {
		return Of(member, err)
	}
	return err
}

// Doer does writes, all or none, for who Arranges has hold the twin.
type Doer func(writes ...Write) ([]eventlog.Event, error)

// Arranges is an endpoint that has a part of the twin's world be as the T in the body says, or
// does what it says there: fn asks how things are, does the writes that it takes, all or none
// (engine.Shell.Arrange), and gives the answer, nil for none. No body is an empty one. The
// path's parts are r's (http.Request.PathValue), and want is Settings's.
func Arranges[T any](s *engine.Shell, want string, fn func(r *http.Request, db projection.DB, do Doer, body T) (answer any, err error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := Body[T](r)
		if err != nil {
			Fail(w, Wants(want, err))
			return
		}
		arrange(w, r, s, func(_ context.Context, db projection.DB, do engine.Doer) (any, error) {
			return fn(r, db, func(writes ...Write) ([]eventlog.Event, error) {
				drafts := make([]eventlog.Draft, len(writes))
				for i, w := range writes {
					drafts[i] = w.Draft
				}
				done, failed, err := do(drafts...)
				if err != nil && failed >= 0 {
					err = Of(writes[failed].Member, err)
				}
				return done, err
			}, body)
		})
	}
}

// arrange answers what fn gives, nil for none, of which all is one transaction.
func arrange(w http.ResponseWriter, r *http.Request, s *engine.Shell, fn func(ctx context.Context, db projection.DB, do engine.Doer) (any, error)) {
	var answer any
	ctx := r.Context()
	if err := s.Arrange(ctx, func(db projection.DB, do engine.Doer) (err error) {
		answer, err = fn(ctx, db, do)
		return err
	}); err != nil {
		Fail(w, err)
		return
	}
	if answer == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	WriteJSON(w, http.StatusOK, answer)
}

func cause(w http.ResponseWriter, r *http.Request, s *engine.Shell, read Read, p eventlog.Payload) {
	arrange(w, r, s, func(ctx context.Context, _ projection.DB, do engine.Doer) (any, error) {
		if _, _, err := do(eventlog.Draft{Actor: eventlog.HarnessActor, Payload: p}); err != nil {
			return nil, err
		}
		return read(ctx)
	})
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
	message := err.Error()
	if status != http.StatusInternalServerError {
		message = strings.ReplaceAll(ours.ReplaceAllString(message, ""), eventlog.ErrReference.Error()+": ", "not found: ")
	}
	WriteJSON(w, status, messageJSON{Message: message})
}

// ours is what a refusal says to us and to nobody else: the number and the type of a write that
// never was, and the class that the status says.
var ours = regexp.MustCompile(`event \d+ \(\w+\): |(` + eventlog.ErrInvalid.Error() + `|` + ErrBadRequest.Error() + `): |: ` + eventlog.ErrInvalid.Error() + `$`)

// StatusFor is the status an error of the engine's deserves, and 500 for any
// other.
func StatusFor(err error) int {
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		return http.StatusRequestEntityTooLarge
	case errors.Is(err, projection.ErrFault):
		return http.StatusInternalServerError
	case errors.Is(err, clock.ErrPrecision), errors.Is(err, clock.ErrRange),
		errors.Is(err, ErrBadRequest):
		return http.StatusBadRequest
	case errors.Is(err, ErrNotThere):
		return http.StatusNotFound
	case errors.Is(err, clock.ErrBackwards):
		return http.StatusConflict
	case errors.Is(err, projection.ErrImage), errors.Is(err, eventlog.ErrInvalid), errors.Is(err, eventlog.ErrReference), errors.Is(err, eventlog.ErrExists),
		errors.Is(err, eventlog.ErrNotAllowed), errors.Is(err, eventlog.ErrTimestamp):
		return http.StatusUnprocessableEntity
	}
	return http.StatusInternalServerError
}

// ErrBadRequest is a request the control plane can't understand.
var ErrBadRequest = errors.New("bad request")

// ErrNotThere is a path that names what isn't there. What a body names is eventlog.ErrReference.
var ErrNotThere = errors.New("not found")

type clockJSON struct {
	Now         string `json:"now"`
	Running     bool   `json:"running"`
	StepSeconds int64  `json:"step_seconds"`
}

func clockBody(s engine.ClockState) clockJSON {
	return clockJSON{Now: projection.FormatTime(s.Now), Running: s.Runs, StepSeconds: int64(s.Step / time.Second)}
}

type statusJSON struct {
	Version string    `json:"version"`
	Seq     int64     `json:"seq"`
	Clock   clockJSON `json:"clock"`
	NextDue *string   `json:"next_due"`
	// WebhooksWaiting is left out by a twin that has none.
	WebhooksWaiting  *int `json:"webhooks_waiting,omitempty"`
	RefusedFollowUps int  `json:"refused_follow_ups"`
}

func (c *control) status(context.Context) (any, error) {
	s, err := c.twin.StatusHeld()
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	out := statusJSON{Version: engine.Version, Seq: s.Seq, Clock: clockBody(s.Clock), RefusedFollowUps: s.RefusedOwn}
	if s.NextDue != nil {
		out.NextDue = new(projection.FormatTime(*s.NextDue))
	}
	if c.waiting != nil {
		n, err := c.waiting()
		if err != nil {
			return nil, err
		}
		out.WebhooksWaiting = &n
	}
	return out, nil
}

func (c *control) getClock(w http.ResponseWriter, _ *http.Request) {
	WriteJSON(w, http.StatusOK, clockBody(c.twin.ReadClock()))
}

type moveClockRequest struct {
	Advance *string `json:"advance"`
	Set     *string `json:"set"`
	Run     *bool   `json:"run"`
}

const wantMove = `exactly one of {"advance": "90s"}, {"set": "2026-01-01T09:00:00Z"} and {"run": true}`

func (c *control) moveClock(w http.ResponseWriter, r *http.Request) {
	state, err := c.move(r)
	if err != nil {
		Fail(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, clockBody(state))
}

func (c *control) move(r *http.Request) (state engine.ClockState, err error) {
	req, err := Body[moveClockRequest](r)
	if err != nil {
		return state, Wants(wantMove, err)
	}
	switch req {
	case moveClockRequest{Advance: req.Advance}, moveClockRequest{Set: req.Set}, moveClockRequest{Run: req.Run}: // and no other
	default:
		return state, fmt.Errorf("%w: want %s", ErrBadRequest, wantMove)
	}
	switch {
	case req.Advance != nil:
		by, err := time.ParseDuration(*req.Advance)
		if err != nil {
			return state, fmt.Errorf("%w: advance %q: %w", ErrBadRequest, *req.Advance, err)
		}
		return c.twin.AdvanceClock(by) //nolint:wrapcheck // it says what it is
	case req.Set != nil:
		at, err := time.Parse(time.RFC3339, *req.Set)
		if err != nil {
			return state, fmt.Errorf("%w: set %q: %w", ErrBadRequest, *req.Set, err)
		}
		return c.twin.SetClock(at) //nolint:wrapcheck // as above
	case req.Run != nil && *req.Run:
		return c.twin.RunClock() //nolint:wrapcheck // as above
	}
	return state, fmt.Errorf("%w: want %s", ErrBadRequest, wantMove) // nothing stops a clock
}
