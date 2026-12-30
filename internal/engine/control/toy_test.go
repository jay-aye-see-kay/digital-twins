package control_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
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

// The toy is a twin of a service of doorbells, on the engine as a real one is: a module, an
// API, a fault rule and a consistency setting. It has nothing of GitHub's, but what is hard
// in GitHub's, small: a bell that relays rings another, and that perhaps a third (as a push
// starts a workflow, whose check has auto-merge merge); one that nobody answers is missed a
// minute later (a merge queue's timeout), and a door that is missed twice is muted; a door's
// plan is read from objects kept in memory as a push is checked (git's); and who hears of a
// door that goes is told how it was, and what is left (toy_outbox_test.go).

type (
	doorAdded struct {
		Door string `json:"door"`
		// Relay is a door whose bell rings when this one's does.
		Relay string `json:"relay,omitempty"`
	}
	doorRemoved struct {
		Door string `json:"door"`
	}
	bellRung struct {
		Door string `json:"door"`
		// For is the ring that this one relays, for one of the twin's own.
		For int64 `json:"for,omitempty"`
	}
	bellAnswered struct {
		Door string `json:"door"`
	}
	// bellMissed is the twin's own: nobody came within a minute.
	bellMissed struct {
		Ring int64 `json:"ring"`
	}
	// doorMuted is the twin's own too: nobody came twice.
	doorMuted struct {
		Door string `json:"door"`
	}
	// planPushed brings plans, each by its ID with the one it is made from, and has the
	// door follow one that comes from the one it has.
	planPushed struct {
		Door  string            `json:"door"`
		Plans map[string]string `json:"plans"`
		To    string            `json:"to"`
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
func (doorRemoved) EventType() eventlog.Type  { return "door_removed" }
func (bellRung) EventType() eventlog.Type     { return "bell_rung" }
func (bellAnswered) EventType() eventlog.Type { return "bell_answered" }
func (bellMissed) EventType() eventlog.Type   { return "bell_missed" }
func (doorMuted) EventType() eventlog.Type    { return "door_muted" }
func (doorMuted) SelfRecorded()               {}
func (planPushed) EventType() eventlog.Type   { return "plan_pushed" }
func (jamScripted) EventType() eventlog.Type  { return "jam_scripted" }
func (jamScripted) Unstepped()                {}
func (jamsCleared) EventType() eventlog.Type  { return "jams_cleared" }
func (jamsCleared) Unstepped()                {}
func (lagSet) EventType() eventlog.Type       { return "lag_set" }
func (lagSet) Unstepped()                     {}

const patience = time.Minute

// doorbells is the module.
func doorbells() projection.Module {
	return projection.Module{
		Name: "doorbells",
		Payloads: []eventlog.Payload{
			doorAdded{}, doorRemoved{}, bellRung{}, bellAnswered{}, bellMissed{}, doorMuted{}, planPushed{}, jamScripted{}, jamsCleared{}, lagSet{},
		},
		Schema: []string{
			`CREATE TABLE doors (id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE, relay TEXT NOT NULL, plan TEXT NOT NULL DEFAULT '',
				rings INTEGER NOT NULL DEFAULT 0, missed INTEGER NOT NULL DEFAULT 0, muted INTEGER NOT NULL DEFAULT 0) STRICT`,
			`CREATE TABLE ringing (id INTEGER PRIMARY KEY, door TEXT NOT NULL, since TEXT NOT NULL, relays TEXT) STRICT`,
			`CREATE INDEX ringing_since ON ringing (since, id)`,
			`CREATE INDEX ringing_door ON ringing (door)`,
			`CREATE INDEX ringing_relays ON ringing (id) WHERE relays IS NOT NULL`, // to be made still
			`CREATE TABLE heard (seq INTEGER PRIMARY KEY, at TEXT NOT NULL, what TEXT NOT NULL) STRICT`,
			`CREATE TABLE plans (pos INTEGER PRIMARY KEY, id TEXT NOT NULL UNIQUE, made_from TEXT NOT NULL) STRICT`,
			`CREATE TABLE jams (id INTEGER PRIMARY KEY, door TEXT NOT NULL) STRICT`,
			`CREATE TABLE lag (seconds INTEGER NOT NULL) STRICT`,
			`INSERT INTO lag VALUES (0)`,
		},
		Check:     check,
		Apply:     apply,
		Systems:   []projection.System{{Name: "what was heard", Run: hear}},
		FollowUps: []projection.FollowUp{relays, mutings},
		Deadlines: []projection.Deadline{misses},
	}
}

func check(db projection.DB, ev eventlog.Event) error {
	switch p := ev.Payload.(type) {
	case doorAdded:
		if isDoor(db, p.Door) {
			return fmt.Errorf("%w: door %q", eventlog.ErrExists, p.Door)
		}
	case doorRemoved:
		return requireDoor(db, p.Door)
	case bellRung:
		fallAt(p.Door, pit)
		if db.Has(`SELECT 1 FROM doors WHERE name = ? AND muted`, p.Door) {
			return fmt.Errorf("%w: door %q is muted", eventlog.ErrNotAllowed, p.Door)
		}
		return requireDoor(db, p.Door)
	case bellMissed:
		var since time.Time
		if !db.Get(`SELECT since FROM ringing WHERE id = ?`, []any{p.Ring}, projection.ScanTime(&since)) {
			return fmt.Errorf("%w: ring %d", eventlog.ErrReference, p.Ring)
		}
		if ev.At.Before(since.Add(patience)) {
			return fmt.Errorf("%w: ring %d can be answered still", eventlog.ErrInvalid, p.Ring)
		}
	case planPushed:
		return checkPlan(db, p)
	case jamScripted, jamsCleared, lagSet:
		if ev.Actor != eventlog.HarnessActor {
			return fmt.Errorf("%w: only the harness does that", eventlog.ErrNotAllowed)
		}
	}
	return nil
}

func isDoor(db projection.DB, name string) bool {
	return db.Has(`SELECT 1 FROM doors WHERE name = ?`, name)
}

func requireDoor(db projection.DB, name string) error {
	if !isDoor(db, name) {
		return fmt.Errorf("%w: door %q", eventlog.ErrReference, name)
	}
	return nil
}

func apply(tx projection.Tx, ev eventlog.Event) error {
	switch p := ev.Payload.(type) {
	case doorAdded:
		tx.Exec(`INSERT INTO doors (id, name, relay) VALUES (?, ?, ?)`, ev.Seq, p.Door, p.Relay)
	case doorRemoved:
		tx.ExecAll(`DELETE FROM ringing WHERE door = ?`, p.Door)
		tx.Exec(`DELETE FROM doors WHERE name = ?`, p.Door)
	case bellRung:
		tx.Exec(`UPDATE doors SET rings = rings + 1 WHERE name = ?`, p.Door)
		tx.Exec(`INSERT INTO ringing SELECT ?, name, ?, nullif(relay, '') FROM doors WHERE name = ?`, ev.Seq, projection.FormatTime(ev.At), p.Door)
		if p.For != 0 {
			tx.Exec(`UPDATE ringing SET relays = NULL WHERE id = ?`, p.For)
		}
		return fallReading(tx, p.Door)
	case bellAnswered:
		tx.ExecAll(`DELETE FROM ringing WHERE door = ?`, p.Door)
	case bellMissed:
		tx.Exec(`UPDATE doors SET missed = missed + 1 WHERE name = (SELECT door FROM ringing WHERE id = ?)`, p.Ring)
		tx.Exec(`DELETE FROM ringing WHERE id = ?`, p.Ring)
	case doorMuted:
		tx.Exec(`UPDATE doors SET muted = 1 WHERE name = ?`, p.Door)
	case planPushed:
		for _, id := range slices.Sorted(maps.Keys(p.Plans)) {
			tx.Exec(`INSERT INTO plans (id, made_from) VALUES (?, ?)`, id, p.Plans[id])
		}
		tx.Exec(`UPDATE doors SET plan = ? WHERE name = ?`, p.To, p.Door)
	case jamScripted:
		tx.Exec(`INSERT INTO jams VALUES (?, ?)`, ev.Seq, p.Door)
	case jamsCleared:
		tx.ExecAll(`DELETE FROM jams`)
	case lagSet:
		tx.Exec(`UPDATE lag SET seconds = ?`, p.Seconds)
	}
	return nil
}

// hear keeps what was heard at the doors, and when, as a service that shows a timeline does.
func hear(tx projection.Tx, ev eventlog.Event) error {
	what := string(ev.Type())
	switch p := ev.Payload.(type) {
	case bellRung:
		what += " " + p.Door
	case bellMissed:
		what += fmt.Sprintf(" %d", p.Ring)
	case doorMuted:
		what += " " + p.Door
	default:
		return nil
	}
	tx.Exec(`INSERT INTO heard VALUES (?, ?, ?)`, ev.Seq, projection.FormatTime(ev.At), what)
	return nil
}

func twins(p eventlog.Payload) eventlog.Draft {
	return eventlog.Draft{Actor: eventlog.HarnessActor, Payload: p}
}

// relays are the rings that others are to be relayed to. The question is the state's: a row
// says that one is still to be made, and the write that makes it takes that away.
func relays(db projection.DB, offer func(eventlog.Draft) bool) {
	var p bellRung
	for i := 0; db.Get(`SELECT id, relays FROM ringing WHERE relays IS NOT NULL ORDER BY id LIMIT 1 OFFSET ?`, []any{i}, &p.For, &p.Door) && offer(twins(p)); {
		i++
	}
}

// mutings are of the doors that were missed twice.
func mutings(db projection.DB, offer func(eventlog.Draft) bool) {
	var p doorMuted
	for i := 0; db.Get(`SELECT name FROM doors WHERE missed >= 2 AND NOT muted ORDER BY id LIMIT 1 OFFSET ?`, []any{i}, &p.Door) && offer(twins(p)); {
		i++
	}
}

// misses are the rings that nobody answers.
func misses(db projection.DB, offer func(time.Time, eventlog.Draft) bool) {
	var p bellMissed
	var since time.Time
	for i := 0; db.Get(`SELECT id, since FROM ringing ORDER BY since, id LIMIT 1 OFFSET ?`, []any{i}, &p.Ring, projection.ScanTime(&since)) && offer(since.Add(patience), twins(p)); {
		i++
	}
}

// drawer has every plan there is in memory, as a repository's git objects are kept: a plan
// is never changed, so only what is new is read.
type drawer struct {
	pos   int64
	plans map[string]string
}

func planDrawer(db projection.DB) (all map[string]string, err error) {
	err = projection.KeptBy(db, "plans", func() *drawer { return &drawer{plans: map[string]string{}} }, func(d *drawer) error {
		more, err := projection.QueryAll(db.Context(), db, func(r *sql.Rows) ([2]string, error) {
			var x [2]string
			return x, r.Scan(&d.pos, &x[0], &x[1])
		}, `SELECT pos, id, made_from FROM plans WHERE pos > ? ORDER BY pos`, d.pos)
		for _, x := range more {
			d.plans[x[0]] = x[1]
		}
		all = maps.Clone(d.plans)
		return err //nolint:wrapcheck // it says what it is
	})
	return all, err //nolint:wrapcheck // as above
}

func checkPlan(db projection.DB, p planPushed) error {
	var now string
	if !db.Get(`SELECT plan FROM doors WHERE name = ?`, []any{p.Door}, &now) {
		return fmt.Errorf("%w: door %q", eventlog.ErrReference, p.Door)
	}
	all, err := planDrawer(db)
	if err != nil {
		return err
	}
	maps.Copy(all, p.Plans) // what is pushed is asked of before it is there
	for at := p.To; ; {
		from, there := all[at]
		switch {
		case at == now:
			return nil
		case !there:
			return fmt.Errorf("%w: plan %q doesn't come from %q", eventlog.ErrNotAllowed, p.To, now)
		}
		at = from
	}
}

// toy is the twin, as internal/twin is GitHub's.
type toy struct {
	*engine.Shell

	held  engine.Held
	state *projection.Projection
}

func start() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

func newToy(t *testing.T, seed string) *toy {
	t.Helper()
	return toyOf(t, engine.Config{Clock: stepFrom(t, start()), Seed: strings.NewReader(seed)})
}

// toyOf is a toy of a config, which needs no state and no random source.
func toyOf(t *testing.T, cfg engine.Config, more ...projection.Module) *toy {
	t.Helper()
	tw := &toy{state: cfg.State}
	var err error
	if tw.state == nil {
		if tw.state, err = projection.New(append([]projection.Module{doorbells()}, more...)...); err != nil {
			t.Fatal(err)
		}
	}
	cfg.State, cfg.Rand = tw.state, rng.New(7)
	if tw.Shell, tw.held, err = engine.New(cfg); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := tw.Close(); err != nil {
			t.Error(err)
		}
	})
	return tw
}

func stepFrom(t *testing.T, at time.Time) *clock.Clock {
	t.Helper()
	clk, err := clock.NewStep(at, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return clk
}

func manualAt(t *testing.T, at time.Time) *clock.Clock {
	t.Helper()
	clk, err := clock.NewManual(at)
	if err != nil {
		t.Fatal(err)
	}
	return clk
}

// one reads one number of the state.
func (t *toy) one(ctx context.Context, query string, args ...any) (n int, err error) {
	db, err := t.state.Read(ctx)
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
	err := t.Exclusive(func() error { //nolint:contextcheck // a write isn't the request's to cancel
		jammed, err := t.one(r.Context(), `SELECT count(*) FROM jams WHERE door = ?`, door)
		if err != nil {
			return err
		}
		if jammed > 0 {
			status = http.StatusServiceUnavailable
			return nil
		}
		_, _, err = t.held.Do(eventlog.Draft{Actor: "visitor", Payload: bellRung{Door: door}})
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
			http.MethodPost: control.Causes(t.Shell, `a jam, such as {"door": "front"}`, func(body *json.Decoder) (*time.Time, eventlog.Payload, error) {
				var req struct {
					At *time.Time `json:"at"`
					jamScripted
				}
				err := body.Decode(&req)
				return req.At, req.jamScripted, err //nolint:wrapcheck // control.Causes does
			}),
		},
		"/_twin/consistency": {
			http.MethodGet: control.Reads(t.lag),
			http.MethodPost: control.Causes(t.Shell, `a lag, such as {"seconds": 2}`, func(body *json.Decoder) (*time.Time, eventlog.Payload, error) {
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

// did has somebody do writes, which have to be taken.
func (t *toy) did(tb testing.TB, actor string, ps ...eventlog.Payload) {
	tb.Helper()
	for _, p := range ps {
		if _, _, err := t.Do(eventlog.Draft{Actor: actor, Payload: p}); err != nil {
			tb.Fatalf("%+v: %v", p, err)
		}
	}
}

// advance moves the clock.
func (t *toy) advance(tb testing.TB, by time.Duration) {
	tb.Helper()
	if _, err := t.AdvanceClock(by); err != nil {
		tb.Fatal(err)
	}
}

// heard is what was heard so far, as "2 at 0:01 bell_rung front".
func (t *toy) heard(tb testing.TB) []string {
	tb.Helper()
	var out []string
	if err := t.Exclusive(func() error {
		db, err := t.state.Read(tb.Context())
		if err != nil {
			return err //nolint:wrapcheck // for the test to see
		}
		out, err = projection.QueryAll(tb.Context(), db, func(r *sql.Rows) (string, error) {
			var seq int64
			var at time.Time
			var what string
			err := r.Scan(&seq, projection.ScanTime(&at), &what)
			since := int(at.Sub(start()).Seconds())
			return fmt.Sprintf("%d at %d:%02d %s", seq, since/60, since%60, what), err
		}, `SELECT seq, at, what FROM heard ORDER BY seq`)
		return err //nolint:wrapcheck // as above
	}); err != nil {
		tb.Fatal(err)
	}
	return out
}

func (t *toy) wantHeard(tb testing.TB, want ...string) {
	tb.Helper()
	if got := t.heard(tb); !slices.Equal(got, want) {
		tb.Errorf("heard\n\t%s\nwant\n\t%s", strings.Join(got, "\n\t"), strings.Join(want, "\n\t"))
	}
}

// TestToyTwin: a twin of a service that isn't GitHub stands on the engine: it is written to
// by the control plane and by its API, one way in, on one clock.
func TestToyTwin(t *testing.T) {
	t.Parallel()
	tw := newToy(t, "")
	c := caller{t, tw.handler()}

	c.want(200, `"seq":0,"now":"2026-01-01T00:00:00Z"`, "GET", "/_twin/status", "")
	c.want(200, `{"appended":[{"seq":1,"at":"2026-01-01T00:00:00Z","actor":"owner","type":"door_added","payload":{"door":"front"}},{"seq":2,"at":"2026-01-01T00:00:01Z"`,
		"POST", "/_twin/events", `{"actor":"owner","type":"door_added","payload":{"door":"front"}}

{"actor":"owner","type":"door_added","payload":{"door":"back"}}`)

	// The API writes the same way, and its refusal is the module's.
	c.want(404, "", "POST", "/doors/side/ring", "")
	c.want(201, "", "POST", "/doors/front/ring", "")

	// The ring's deadline is a question to the state, and moving the clock makes it.
	c.want(200, `"seq":3,"now":"2026-01-01T00:00:03Z","clock":{"now":"2026-01-01T00:00:03Z","mode":"step","step_seconds":1},"next_due":"2026-01-01T00:01:02Z","random_seed":7,"refused_own":0}`, "GET", "/_twin/status", "")
	c.want(200, `{"now":"2026-01-01T00:05:03Z","mode":"step","step_seconds":1}`, "POST", "/_twin/clock", `{"advance":"5m"}`)
	c.want(200, `"seq":4,"now":"2026-01-01T00:05:03Z"`, "GET", "/_twin/status", "")
	c.want(200, `"next_due":null`, "GET", "/_twin/status", "")
	tw.wantHeard(t, "3 at 0:02 bell_rung front", "4 at 1:02 bell_missed 3")
}

// TestToyFollowUps: what a write brings on is made with it, one after the other, as each
// calls for more; what time brings on is made at its own second, and brings on more there.
func TestToyFollowUps(t *testing.T) {
	t.Parallel()
	tw := toyOf(t, engine.Config{Clock: manualAt(t, start())})
	tw.did(t, "owner", doorAdded{Door: "front", Relay: "back"}, doorAdded{Door: "back", Relay: "side"}, doorAdded{Door: "side"})
	done, _, err := tw.Do(eventlog.Draft{Actor: "visitor", Payload: bellRung{Door: "front"}}, eventlog.Draft{Actor: "visitor", Payload: bellRung{Door: "side"}})
	if err != nil || len(done) != 2 || done[0].Seq != 4 || done[1].Seq != 7 { // each number is taken once
		t.Fatalf("%+v, %v", done, err)
	}
	tw.advance(t, time.Hour)
	tw.wantHeard(t,
		"4 at 0:00 bell_rung front", "5 at 0:00 bell_rung back", "6 at 0:00 bell_rung side", "7 at 0:00 bell_rung side",
		"8 at 1:00 bell_missed 4", "9 at 1:00 bell_missed 5", "10 at 1:00 bell_missed 6", "11 at 1:00 bell_missed 7", "12 at 1:00 door_muted side",
	)
}

// TestToyTime: a write may bring its own time, to which the clock moves first, with all that
// is due before then. What is due at that very second comes after it.
func TestToyTime(t *testing.T) {
	t.Parallel()
	tw := toyOf(t, engine.Config{Clock: manualAt(t, start())})
	c := caller{t, tw.handler()}
	c.want(200, ``, "POST", "/_twin/events", `{"actor":"owner","type":"door_added","payload":{"door":"front"}}
{"actor":"visitor","type":"bell_rung","payload":{"door":"front"}}
{"at":"2026-01-01T00:00:30Z","actor":"visitor","type":"bell_rung","payload":{"door":"front"}}
{"at":"2026-01-01T00:01:30Z","actor":"owner","type":"bell_answered","payload":{"door":"front"}}`)
	tw.wantHeard(t, "2 at 0:00 bell_rung front", "3 at 0:30 bell_rung front", "4 at 1:00 bell_missed 2")
	if at := tw.ReadClock().Now; !at.Equal(start().Add(90 * time.Second)) {
		t.Errorf("the clock is at %s", at)
	}
	before := dump(t, tw)
	c.want(422, `line 2: invalid timestamp: 2026-01-01T00:01:29Z is before the clock's now, 2026-01-01T00:01:30Z`, "POST", "/_twin/events",
		`{"actor":"owner","type":"door_added","payload":{"door":"back"}}
{"at":"2026-01-01T00:01:29Z","actor":"owner","type":"door_added","payload":{"door":"side"}}`)
	c.want(409, ``, "POST", "/_twin/clock", `{"set":"2026-01-01T00:01:29Z"}`)
	c.want(400, `0 to 9999`, "POST", "/_twin/clock", `{"set":"9999-12-31T23:59:59-12:00"}`)
	if after := dump(t, tw); after != before {
		t.Errorf("what was refused left\n%s\nwant\n%s", after, before)
	}
}

// TestToyOnAWallClock: what falls due is made as anybody asks for anything. A request's
// writes are in one second, whichever of the clock's readings that turns at, and none is
// dated ahead.
func TestToyOnAWallClock(t *testing.T) {
	t.Parallel()
	for turn := 0; ; turn++ {
		readings, turned, asked := 0, false, false
		tw := toyOf(t, engine.Config{
			Clock: clock.NewWallFrom(func() time.Time {
				if asked {
					readings++
				}
				if turned = readings > turn; turned {
					return start().Add(patience)
				}
				return start()
			}),
			Seed: strings.NewReader(`{"at":"2025-12-01T00:00:00Z","actor":"owner","type":"door_added","payload":{"door":"front"}}`),
		})
		tw.did(t, "visitor", bellRung{Door: "front"})
		asked = true
		done, _, err := tw.Do(eventlog.Draft{Actor: "visitor", Payload: bellRung{Door: "front"}}, eventlog.Draft{Actor: "visitor", Payload: bellRung{Door: "front"}})
		if err != nil || !done[0].At.Equal(done[1].At) || done[1].Seq != done[0].Seq+1 {
			t.Errorf("the second turns at reading %d: %+v, %v", turn+1, done, err)
		}
		if _, _, err := tw.Do(eventlog.Draft{At: start().Add(time.Hour), Actor: "visitor", Payload: bellRung{Door: "front"}}); !errors.Is(err, clock.ErrWallClock) {
			t.Errorf("a write in an hour: %v", err)
		}
		if !turned {
			return
		}
	}
}

// TestToySeed: a seed is told on a clock of its own, whatever the twin's, which goes on from
// there: what time brought on while it was told, and until then, is made.
func TestToySeed(t *testing.T) {
	t.Parallel()
	const seed = `{"seq":1,"at":"2026-01-01T00:00:00Z","actor":"owner","type":"door_added","payload":{"door":"front"}}
{"seq":2,"at":"2026-01-01T00:00:00Z","actor":"visitor","type":"bell_rung","payload":{"door":"front"}}
{"seq":4,"at":"2026-01-01T00:02:00Z","actor":"visitor","type":"bell_rung","payload":{"door":"front"}}
`
	for name, clk := range map[string]*clock.Clock{
		"later":   manualAt(t, start().Add(time.Hour)),
		"earlier": manualAt(t, start()),
		"real":    clock.NewWallFrom(func() time.Time { return start().Add(time.Hour) }),
	} {
		tw := toyOf(t, engine.Config{Clock: clk, Seed: strings.NewReader(seed)})
		want := []string{"2 at 0:00 bell_rung front", "3 at 1:00 bell_missed 2", "4 at 2:00 bell_rung front"}
		if name != "earlier" {
			want = append(want, "5 at 3:00 bell_missed 4", "6 at 3:00 door_muted front")
		} else if now := tw.ReadClock().Now; !now.Equal(start().Add(2 * time.Minute)) {
			t.Errorf("the clock goes on from %s", now)
		}
		tw.wantHeard(t, want...)
	}
	for bad, says := range map[string]string{
		strings.Replace(seed, `"seq":4`, `"seq":3`, 1):                                                              "line 3: cannot decode event: it says seq 3, and is event 4",
		strings.Replace(seed, `"at":"2026-01-01T00:02:00Z",`, "", 1):                                                "line 3: invalid timestamp: no time",
		seed + "\n" + `{"at":"2026-01-01T00:00:00Z","actor":"owner","type":"door_added","payload":{"door":"back"}}`: "line 5: invalid timestamp: 2026-01-01T00:00:00Z is before",
	} {
		state, err := projection.New(doorbells())
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := engine.New(engine.Config{Clock: manualAt(t, start()), Rand: rng.New(7), State: state, Seed: strings.NewReader(bad)}); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%v\nwant %s", err, says)
		}
	}
	state, err := projection.New(doorbells())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := engine.New(engine.Config{Clock: clock.NewWallFrom(start), Rand: rng.New(7), State: state, Seed: strings.NewReader(seed)}); !errors.Is(err, clock.ErrWallClock) {
		t.Errorf("a seed of the real future: %v", err)
	}
}

// TestToyChecksKeptObjects: a check reads what a module keeps in memory of rows that never
// change, with what it is asked to add; and what is rolled back isn't kept.
func TestToyChecksKeptObjects(t *testing.T) {
	t.Parallel()
	tw := newToy(t, "")
	push := func(to string, plans map[string]string) eventlog.Draft {
		return eventlog.Draft{Actor: "owner", Payload: planPushed{Door: "front", Plans: plans, To: to}}
	}
	tw.did(t, "owner", doorAdded{Door: "front"}, push("b", map[string]string{"a": "", "b": "a"}).Payload)
	if _, failed, err := tw.Do(push("c", map[string]string{"c": "b"}), push("d", map[string]string{"d": "c"}), push("x", map[string]string{"x": "a"})); failed != 2 || !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Fatalf("a push that isn't from the door's plan: %d, %v", failed, err)
	}
	// The two before it are gone, from what is kept as well.
	if _, _, err := tw.Do(push("e", map[string]string{"e": "d"})); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("a push onto a plan that was rolled back: %v", err)
	}
	tw.did(t, "owner", push("c", map[string]string{"c": "b"}).Payload, push("e", map[string]string{"d": "c", "e": "d"}).Payload)
}

// TestToyImage: the state is bytes, and a twin made of them goes on as the first does: what is
// due, the numbers, and the answers.
func TestToyImage(t *testing.T) {
	t.Parallel()
	tw := newToy(t, "")
	tw.did(t, "owner", doorAdded{Door: "front", Relay: "back"}, doorAdded{Door: "back"})
	tw.did(t, "visitor", bellRung{Door: "front"})
	tw.advance(t, 30*time.Second)
	img, err := tw.Image()
	if err != nil {
		t.Fatal(err)
	}
	state, err := projection.FromImage(projection.ImageOf(img.Bytes()), doorbells())
	if err != nil {
		t.Fatal(err)
	}
	again := toyOf(t, engine.Config{Clock: stepFrom(t, start().AddDate(-1, 0, 0)), State: state})
	for _, one := range []*toy{tw, again} {
		one.advance(t, time.Hour)
		one.did(t, "owner", doorRemoved{Door: "back"})
	}
	if a, b := dump(t, tw), dump(t, again); a != b || !strings.Contains(a, "bell_missed") {
		t.Errorf("the first has\n%s\nand the second\n%s", a, b)
	}
	if a, b := tw.ReadClock(), again.ReadClock(); a != b {
		t.Errorf("the first is at %+v, and the second at %+v", a, b)
	}
}

// TestToyControl: a twin's own endpoints are writes the harness causes, and what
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
	c.want(201, "", "POST", "/doors/front/ring", "")
	c.want(200, `"seq":5,"at":"2026-01-01T00:00:10Z"`, "POST", "/_twin/faults", `{"door":"front","at":"2026-01-01T00:00:10Z"}`)
	c.want(400, `bad request: want a jam, such as {\"door\": \"front\"}: json: unknown field`, "POST", "/_twin/faults", `{"gate":"front"}`)
	c.want(200, `lag_set`, "POST", "/_twin/consistency", `{"seconds":2}`)
	c.want(200, `{"seconds":2}`, "GET", "/_twin/consistency", "")

	c.want(422, `line 1: not allowed: only the twin records this event`, "POST", "/_twin/events", `{"actor":"twin","type":"door_muted","payload":{"door":"front"}}`)
	c.want(400, `line 2: cannot decode event: seq 3 given`, "POST", "/_twin/events", "\n"+`{"seq":3,"actor":"owner","type":"door_added","payload":{"door":"back"}}`)
	c.want(422, `unknown event type`, "POST", "/_twin/events", `{"actor":"twin","type":"user_created","payload":{"login":"alice"}}`)
	c.want(409, ``, "POST", "/_twin/clock", `{"set":"2025-01-01T00:00:00Z"}`)
	c.want(501, `without a blob store`, "GET", control.BlobPath+"sha256:00", "")
	c.want(404, `no such control endpoint`, "GET", "/_twin/webhooks", "")
	c.want(405, `use DELETE or GET or POST`, "PUT", "/_twin/faults", "")

	// Whoever waits for a change hears of a write, and of none that is refused.
	changes := func() <-chan struct{} {
		tw.held.Lock()
		defer tw.held.Unlock()
		return tw.held.Changes()
	}()
	if _, _, err := tw.Do(eventlog.Draft{Actor: "visitor", Payload: bellRung{Door: "nowhere"}}); !errors.Is(err, eventlog.ErrReference) {
		t.Fatal(err)
	}
	select {
	case <-changes:
		t.Error("a refusal woke somebody")
	default:
	}
	tw.did(t, "visitor", bellRung{Door: "front"})
	select {
	case <-changes:
	default:
		t.Error("a write woke nobody")
	}
}
