package control_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// The toy is a twin of a service of doorbells, on the engine as a real one is:
// one domain, one projection module, an API, a fault rule, a consistency setting,
// a deadline, and something owed that is no table's. It has nothing of GitHub's.

type (
	doorAdded struct {
		Door string `json:"door"`
	}
	bellRung struct {
		Door string `json:"door"`
	}
	bellAnswered struct {
		Door string `json:"door"`
	}
	// bellMissed is the twin's own: nobody came within a minute.
	bellMissed struct {
		Door string `json:"door"`
	}
	// chimed is what the twin records as it sounds a chime.
	chimed struct {
		Ring int64 `json:"ring"`
	}
	jamScripted struct {
		Door string `json:"door"`
	}
	jamsCleared struct{}
	lagSet      struct {
		Seconds int `json:"seconds"`
	}
)

func (doorAdded) EventType() eventlog.Type    { return "door_added" }
func (bellRung) EventType() eventlog.Type     { return "bell_rung" }
func (bellAnswered) EventType() eventlog.Type { return "bell_answered" }
func (bellMissed) EventType() eventlog.Type   { return "bell_missed" }
func (chimed) EventType() eventlog.Type       { return "chimed" }
func (chimed) SelfRecorded()                  {}
func (jamScripted) EventType() eventlog.Type  { return "jam_scripted" }
func (jamScripted) Unstepped()                {}
func (jamsCleared) EventType() eventlog.Type  { return "jams_cleared" }
func (jamsCleared) Unstepped()                {}
func (lagSet) EventType() eventlog.Type       { return "lag_set" }
func (lagSet) Unstepped()                     {}

const patience = time.Minute

type doorbells struct {
	doors   map[string]bool
	ringing string
	since   time.Time
}

func newDoorbells() []eventlog.Domain { return []eventlog.Domain{&doorbells{doors: map[string]bool{}}} }

func (*doorbells) Payloads() []eventlog.Payload {
	return []eventlog.Payload{doorAdded{}, bellRung{}, bellAnswered{}, bellMissed{}, chimed{}, jamScripted{}, jamsCleared{}, lagSet{}}
}

func (d *doorbells) Check(ev eventlog.Event) error {
	switch p := ev.Payload.(type) {
	case doorAdded:
		if d.doors[p.Door] {
			return fmt.Errorf("%w: door %q", eventlog.ErrExists, p.Door)
		}
	case bellRung:
		if !d.doors[p.Door] {
			return fmt.Errorf("%w: door %q", eventlog.ErrReference, p.Door)
		}
	case jamScripted, jamsCleared, lagSet:
		if ev.Actor != eventlog.HarnessActor {
			return fmt.Errorf("%w: only the harness does that", eventlog.ErrNotAllowed)
		}
	}
	return nil
}

func (d *doorbells) Apply(ev eventlog.Event) {
	switch p := ev.Payload.(type) {
	case doorAdded:
		d.doors[p.Door] = true
	case bellRung:
		d.ringing, d.since = p.Door, ev.At
		fallAt(p.Door, pit)
	case bellAnswered, bellMissed:
		d.ringing = ""
	}
}

func (d *doorbells) Wake(skip eventlog.Skip) (time.Time, eventlog.Draft, bool) {
	at, draft := d.since.Add(patience), eventlog.Draft{Actor: eventlog.HarnessActor, Payload: bellMissed{Door: d.ringing}}
	return at, draft, d.ringing != "" && !skip(at, draft)
}

type doors struct{}

func (doors) Name() string { return "doors" }

func (doors) Types() []eventlog.Type {
	return []eventlog.Type{"door_added", "bell_rung", "bell_answered", "bell_missed", "chimed", "jam_scripted", "jams_cleared", "lag_set"}
}

func (doors) Schema() []string {
	return []string{
		`CREATE TABLE doors (name TEXT PRIMARY KEY, rings INTEGER NOT NULL DEFAULT 0, missed INTEGER NOT NULL DEFAULT 0) STRICT`,
		`CREATE TABLE jams (id INTEGER PRIMARY KEY, door TEXT NOT NULL) STRICT`,
		`CREATE TABLE lag (seconds INTEGER NOT NULL) STRICT`,
		`INSERT INTO lag VALUES (0)`,
	}
}

func (doors) Apply(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
	var err error
	switch p := ev.Payload.(type) {
	case doorAdded:
		_, err = tx.ExecContext(ctx, `INSERT INTO doors (name) VALUES (?)`, p.Door)
	case bellRung:
		_, err = tx.ExecContext(ctx, `UPDATE doors SET rings = rings + 1 WHERE name = ?`, p.Door)
		if err == nil {
			err = fallReading(ctx, tx, p.Door)
		}
	case bellMissed:
		_, err = tx.ExecContext(ctx, `UPDATE doors SET missed = missed + 1 WHERE name = ?`, p.Door)
	case jamScripted:
		_, err = tx.ExecContext(ctx, `INSERT INTO jams VALUES (?, ?)`, ev.Seq, p.Door)
	case jamsCleared:
		_, err = tx.ExecContext(ctx, `DELETE FROM jams`)
	case lagSet:
		_, err = tx.ExecContext(ctx, `UPDATE lag SET seconds = ?`, p.Seconds)
	}
	if err != nil {
		return fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	return nil
}

func (doors) Systems() []projection.System { return nil }

// toy is the twin, as internal/twin is GitHub's.
type toy struct {
	*engine.Shell

	held engine.Held
	proj *projection.Projection
	// owed are the rings no chime has sounded for.
	owed []int64
}

// Observe owes a chime for each ring, as an outbox owes webhooks.
func (t *toy) Observe(ev eventlog.Event) error {
	switch p := ev.Payload.(type) {
	case bellRung:
		t.owed = append(t.owed, ev.Seq)
	case chimed:
		if len(t.owed) == 0 || t.owed[0] != p.Ring {
			return fmt.Errorf("%w: ring %d is owed no chime", eventlog.ErrReference, p.Ring)
		}
		t.owed = t.owed[1:]
	}
	return nil
}

func newToy(t *testing.T, seed string) *toy {
	t.Helper()
	clk, err := clock.NewStep(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	tw := &toy{}
	tw.Shell, tw.held, err = engine.New(engine.Config{
		Clock: clk, Rand: rng.New(7), Seed: strings.NewReader(seed), Domains: newDoorbells, Modules: []projection.Module{doors{}},
		Around: func(p *projection.Projection) (before, after []eventlog.Observer, err error) {
			tw.proj = p
			return nil, []eventlog.Observer{tw}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := tw.Close(); err != nil {
			t.Error(err)
		}
	})
	return tw
}

// one reads one number of the projection.
func (t *toy) one(ctx context.Context, query string, args ...any) (n int, err error) {
	db, err := t.proj.Read(ctx)
	if err != nil {
		return 0, fmt.Errorf("read: %w", err)
	}
	if err := db.QueryRowContext(ctx, query, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("read: %w", err)
	}
	return n, nil
}

// ring is the toy's one write endpoint, POST /doors/{door}/ring. A jam faults it.
func (t *toy) ring(w http.ResponseWriter, r *http.Request) {
	door, status := r.PathValue("door"), http.StatusCreated
	err := t.Exclusive(func() error { //nolint:contextcheck // appending an event isn't the request's to cancel
		jammed, err := t.one(r.Context(), `SELECT count(*) FROM jams WHERE door = ?`, door)
		if err != nil {
			return err
		}
		if jammed > 0 {
			status = http.StatusServiceUnavailable
			return nil
		}
		_, err = t.held.Append(eventlog.Draft{Actor: "visitor", Payload: bellRung{Door: door}})
		if errors.Is(err, eventlog.ErrReference) {
			status = http.StatusNotFound
			return nil
		}
		return err //nolint:wrapcheck // for the test to see
	})
	if err != nil {
		control.Fail(w, err)
		return
	}
	w.WriteHeader(status)
}

func (t *toy) jams(ctx context.Context) (any, error) {
	n := 0
	err := t.Exclusive(func() (err error) {
		n, err = t.one(ctx, `SELECT count(*) FROM jams`)
		return err
	})
	return map[string]int{"rules": n}, err //nolint:wrapcheck // for the test to see
}

func (t *toy) lag(ctx context.Context) (any, error) {
	n := 0
	err := t.Exclusive(func() (err error) {
		n, err = t.one(ctx, `SELECT seconds FROM lag`)
		return err
	})
	return lagSet{Seconds: n}, err //nolint:wrapcheck // for the test to see
}

func (t *toy) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /doors/{door}/ring", t.ring)
	mux.Handle("/_twin/", control.New(t.Shell, control.Routes{
		"/_twin/faults": {
			http.MethodGet: control.Reads(t.jams), http.MethodDelete: control.Clears(t.Shell, jamsCleared{}),
			http.MethodPost: control.Causes(t.Shell, `a jam, such as {"door": "front"}`, func(body *json.Decoder) (*string, eventlog.Payload, error) {
				var req struct {
					At *string `json:"at"`
					jamScripted
				}
				err := body.Decode(&req)
				return req.At, req.jamScripted, err //nolint:wrapcheck // control.Causes does
			}),
		},
		"/_twin/consistency": {
			http.MethodGet: control.Reads(t.lag),
			http.MethodPost: control.Causes(t.Shell, `a lag, such as {"seconds": 2}`, func(body *json.Decoder) (*string, eventlog.Payload, error) {
				var p lagSet
				err := body.Decode(&p)
				return nil, p, err //nolint:wrapcheck // control.Causes does
			}),
		},
	}))
	return mux
}

type caller struct {
	t *testing.T
	h http.Handler
}

// want makes a request and checks its answer: the status, and what the body has.
func (c caller) want(status int, contains, method, path, body string) string {
	c.t.Helper()
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, httptest.NewRequestWithContext(c.t.Context(), method, path, strings.NewReader(body)))
	got, err := io.ReadAll(w.Body)
	if err != nil {
		c.t.Fatal(err)
	}
	if w.Code != status || !strings.Contains(string(got), contains) {
		c.t.Fatalf("%s %s: %d %s\nwant %d with %s", method, path, w.Code, got, status, contains)
	}
	return string(got)
}

// TestToyTwin: a twin of a service that isn't GitHub stands on the engine: it
// appends by the control plane and by its API, on one clock that releases what is
// scheduled and what is due, and its saved log makes it again.
func TestToyTwin(t *testing.T) {
	t.Parallel()
	tw := newToy(t, "")
	c := caller{t, tw.handler()}

	c.want(200, `"seq":0,"now":"2026-01-01T00:00:00Z"`, "GET", "/_twin/status", "")
	c.want(200, `{"seq":1,"at":"2026-01-01T00:00:00Z","actor":"owner","type":"door_added"`, "POST", "/_twin/events",
		`{"actor":"owner","type":"door_added","payload":{"door":"front"}}
{"actor":"owner","at":"2026-01-01T01:00:00Z","type":"door_added","payload":{"door":"back"}}
{"actor":"owner","at":"2026-01-01T01:00:01Z","type":"door_added","payload":{"door":"side"}}`)
	c.want(200, `"pending":2,"next_due":"2026-01-01T01:00:00Z"`, "GET", "/_twin/status", "")

	// The API writes through the same append function, and its refusal is the domain's.
	c.want(404, "", "POST", "/doors/back/ring", "")
	c.want(201, "", "POST", "/doors/front/ring", "")
	if len(tw.owed) != 1 || tw.owed[0] != 2 {
		t.Fatalf("owed %v, want the ring's sequence", tw.owed)
	}

	// The ring's deadline is before the schedule, and moving the clock makes it.
	c.want(200, `"seq":2,"now":"2026-01-01T00:00:02Z"`, "GET", "/_twin/status", "")
	c.want(200, `"next_due":"2026-01-01T00:01:01Z"`, "GET", "/_twin/status", "")
	c.want(200, `"now":"2026-01-01T00:01:02Z"`, "POST", "/_twin/clock", `{"advance":"60s"}`)
	c.want(200, `{"seq":3,"at":"2026-01-01T00:01:01Z","actor":"twin","type":"bell_missed","payload":{"door":"front"}}`, "GET", "/_twin/events", "")

	// A scheduled event that a later one made invalid is dropped when due, and the
	// next is released.
	c.want(200, `"seq":4`, "POST", "/_twin/events", `{"actor":"owner","type":"door_added","payload":{"door":"back"}}`)
	c.want(200, `already exists`, "POST", "/_twin/clock", `{"set":"2026-01-01T02:00:00Z"}`)
	c.want(200, `already exists`, "GET", "/_twin/dropped", "")
	c.want(200, `"seq":5,"now":"2026-01-01T02:00:00Z","clock":{"now":"2026-01-01T02:00:00Z","mode":"step","step_seconds":1},"pending":0,"next_due":null,"dropped":1,"random_seed":7,"broken":null`, "GET", "/_twin/status", "")

	saved := c.want(200, "door_added", "GET", "/_twin/events", "")
	again := newToy(t, saved)
	if _, _, err := again.SetClock(time.Date(2026, 1, 1, 2, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if got := (caller{t, again.handler()}).want(200, "", "GET", "/_twin/events", ""); got != saved {
		t.Errorf("the saved log loads to\n%s\nwant\n%s", got, saved)
	}
	if len(again.owed) != 1 {
		t.Errorf("the load owes %v", again.owed)
	}
}

// TestToyControl: a twin's own endpoints are events the harness causes, and what
// the engine refuses it refuses for any twin.
func TestToyControl(t *testing.T) {
	t.Parallel()
	tw := newToy(t, `{"seq":1,"at":"2026-01-01T00:00:00Z","actor":"owner","type":"door_added","payload":{"door":"front"}}`)
	c := caller{t, tw.handler()}

	c.want(200, `{"rules":0}`, "GET", "/_twin/faults", "")
	c.want(200, `{"appended":[{"seq":2,"at":"2026-01-01T00:00:00Z","actor":"twin","type":"jam_scripted","payload":{"door":"front"}}]}`, "POST", "/_twin/faults", `{"door":"front"}`)
	c.want(200, `{"rules":1}`, "GET", "/_twin/faults", "")
	c.want(503, "", "POST", "/doors/front/ring", "")
	c.want(200, `jams_cleared`, "DELETE", "/_twin/faults", "")
	c.want(200, `"seq":0,"at":"2026-01-01T00:10:00Z"`, "POST", "/_twin/faults", `{"door":"front","at":"2026-01-01T00:10:00Z"}`)
	c.want(201, "", "POST", "/doors/front/ring", "")
	c.want(400, `bad request: want a jam, such as {\"door\": \"front\"}: json: unknown field`, "POST", "/_twin/faults", `{"gate":"front"}`)
	c.want(200, `lag_set`, "POST", "/_twin/consistency", `{"seconds":2}`)
	c.want(200, `{"seconds":2}`, "GET", "/_twin/consistency", "")

	c.want(422, `line 1: not allowed: only the twin records this event`, "POST", "/_twin/events", `{"actor":"twin","type":"chimed","payload":{"ring":4}}`)
	c.want(422, `unknown event type`, "POST", "/_twin/events", `{"actor":"twin","type":"user_created","payload":{"login":"alice"}}`)
	c.want(409, ``, "POST", "/_twin/clock", `{"set":"2025-01-01T00:00:00Z"}`)
	c.want(501, `without a blob store`, "GET", control.BlobPath+"sha256:00", "")
	c.want(404, `no such control endpoint`, "GET", "/_twin/webhooks", "")
	c.want(405, `use DELETE or GET or POST`, "PUT", "/_twin/faults", "")

	// The twin itself records what it did, between two holds of the lock.
	changes := func() <-chan struct{} {
		tw.held.Lock()
		defer tw.held.Unlock()
		return tw.held.Changes()
	}()
	if err := tw.Exclusive(func() error {
		_, err := tw.held.Append(eventlog.Draft{Actor: eventlog.HarnessActor, Payload: chimed{Ring: tw.owed[0]}})
		return err //nolint:wrapcheck // for the test to see
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-changes:
	default:
		t.Error("an event woke nobody")
	}
	if len(tw.owed) != 0 {
		t.Errorf("still owed %v", tw.owed)
	}
}
