//go:build card397

// Runner rules wait for card 397, which puts them on the one state: nothing here is built
// until then.

package control_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/outbox"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// The toy with jobs (internal/engine/runners): the doorbells' repairs. The service
// takes them in and says which come next, and never mends anything, as a real twin
// runs no job: somebody outside does, or a runner rule.

type (
	repairAsked struct {
		Door  string   `json:"door"`
		Kind  string   `json:"kind,omitempty"`
		Tools []string `json:"tools,omitempty"`
		// Priority puts it before others. Then are doors repaired once this one is
		// fixed, and Tries is how often it is tried.
		Priority int      `json:"priority,omitempty"`
		Then     []string `json:"then,omitempty"`
		Tries    int      `json:"tries,omitempty"`
	}
	repairBegun struct {
		Repair int64  `json:"repair"`
		By     string `json:"by"`
	}
	repairEnded struct {
		Repair  int64  `json:"repair"`
		Verdict string `json:"verdict"`
	}
	// repairCalledOff ends a repair nobody has begun, and asks who has begun one to
	// stop.
	repairCalledOff struct {
		Repair int64 `json:"repair"`
	}
	// shopShut keeps anyone from beginning a repair, until shopOpened.
	shopShut   struct{}
	shopOpened struct{}
)

func (repairAsked) EventType() eventlog.Type     { return "repair_asked" }
func (repairBegun) EventType() eventlog.Type     { return "repair_begun" }
func (repairEnded) EventType() eventlog.Type     { return "repair_ended" }
func (repairCalledOff) EventType() eventlog.Type { return "repair_called_off" }
func (shopShut) EventType() eventlog.Type        { return "shop_shut" }
func (shopOpened) EventType() eventlog.Type      { return "shop_opened" }

func repairPayloads() []eventlog.Payload {
	return []eventlog.Payload{repairAsked{}, repairBegun{}, repairEnded{}, repairCalledOff{}, shopShut{}, shopOpened{}}
}

// fix is the toy's outcome, which the engine never reads.
type fix struct {
	Verdict string `json:"verdict"`
}

func checkFix(r runners.Rule[fix]) error {
	if r.Outcome == nil {
		return nil
	}
	f := *r.Outcome
	if f.Verdict != "fixed" && f.Verdict != "broken" {
		return fmt.Errorf("%w: verdict %q", eventlog.ErrInvalid, f.Verdict)
	}
	return nil
}

// cursed is a door that is never fixed, which no runner rule knows: the toy's fault.
const cursed = "cursed"

var errCursed = fmt.Errorf("%w: the cursed door is never fixed", eventlog.ErrNotAllowed)

type repair struct {
	repairAsked

	state string // "waiting", "begun" or how it ended
}

type repairs struct {
	rules *runners.Domain[fix]
	all   map[int64]*repair
	next  []repairAsked // what the last end brings on
	shut  bool
	last  time.Time
}

func newRepairs() []eventlog.Domain {
	rules := runners.New(checkFix, blob.InlineOnly{})
	d := &repairs{rules: rules, all: map[int64]*repair{}}
	rules.Why(func(due runners.Due[fix]) string {
		if d.shut && !due.Ends {
			return "the shop is shut"
		}
		return ""
	})
	return []eventlog.Domain{rules, d}
}

func (*repairs) Payloads() []eventlog.Payload { return repairPayloads() }

func (d *repairs) Check(ev eventlog.Event) error {
	in := func(repair int64, states ...string) error {
		if r := d.all[repair]; r == nil || !slices.Contains(states, r.state) {
			return fmt.Errorf("%w: repair %d is not %v", eventlog.ErrReference, repair, states)
		}
		return nil
	}
	switch p := ev.Payload.(type) {
	case repairBegun:
		if d.shut {
			return fmt.Errorf("%w: the shop is shut", eventlog.ErrNotAllowed)
		}
		return in(p.Repair, "waiting")
	case repairEnded:
		if err := in(p.Repair, "begun"); err != nil {
			return err
		}
		if d.all[p.Repair].Door == cursed && p.Verdict == "fixed" {
			return errCursed
		}
		return nil
	case repairCalledOff:
		return in(p.Repair, "waiting", "begun")
	}
	return nil
}

func repairID(seq int64) string { return strconv.FormatInt(seq, 10) }

func (d *repairs) Apply(ev eventlog.Event) {
	d.last = ev.At
	switch p := ev.Payload.(type) {
	case repairAsked:
		d.next = slices.DeleteFunc(d.next, func(n repairAsked) bool { return reflect.DeepEqual(n, p) })
		d.all[ev.Seq] = &repair{p, "waiting"}
		d.rules.Wait(ev.At, runners.Job{ID: repairID(ev.Seq), Names: slices.DeleteFunc([]string{p.Door, p.Kind}, func(name string) bool { return name == "" }), Labels: p.Tools, Priority: p.Priority})
	case repairBegun:
		d.all[p.Repair].state = "begun"
		d.rules.Start(ev.At, repairID(p.Repair))
	case repairEnded:
		r := d.all[p.Repair]
		r.state = p.Verdict
		d.rules.Over(repairID(p.Repair))
		if p.Verdict == "broken" && r.Tries > 1 {
			again := r.repairAsked
			again.Tries--
			d.next = append(d.next, again)
		}
		if p.Verdict == "fixed" {
			for _, door := range r.Then {
				d.next = append(d.next, repairAsked{Door: door, Kind: r.Kind, Tools: r.Tools})
			}
		}
	case repairCalledOff:
		if r := d.all[p.Repair]; r.state == "begun" {
			d.rules.Stop(ev.At, repairID(p.Repair))
		} else {
			r.state = "called off"
			d.rules.Over(repairID(p.Repair))
		}
	case shopShut, shopOpened:
		_, d.shut = p.(shopShut)
	}
}

func (d *repairs) Follow(last eventlog.Event, skip eventlog.Skip) (eventlog.Draft, bool) {
	for _, next := range d.next {
		if draft := (eventlog.Draft{Actor: eventlog.HarnessActor, Payload: next}); !skip(last.At, draft) {
			return draft, true
		}
	}
	return eventlog.Draft{}, false
}

// Wake is the first thing due that the shop allows.
func (d *repairs) Wake(skip eventlog.Skip) (time.Time, eventlog.Draft, bool) {
	due, ok := d.rules.Next(d.last, func(due runners.Due[fix]) (time.Time, bool) {
		return due.At, (due.Ends || !d.shut) && !skip(due.At, does(due))
	})
	if !ok {
		return time.Time{}, eventlog.Draft{}, false
	}
	return due.At, does(due), true
}

func does(due runners.Due[fix]) eventlog.Draft {
	id, err := strconv.ParseInt(due.Job, 10, 64)
	if err != nil {
		panic(err)
	}
	draft := eventlog.Draft{Actor: "mender", Payload: repairBegun{Repair: id, By: fmt.Sprintf("rule %d", due.Rule)}}
	switch {
	case due.Stopped:
		draft.Payload = repairEnded{Repair: id, Verdict: "given up"}
	case due.Ends:
		draft.Payload = repairEnded{Repair: id, Verdict: due.Outcome.Verdict}
	}
	return draft
}

// repairsTable is the projection's module.
type repairsTable struct{}

func (repairsTable) Name() string { return "repairs" }

func (repairsTable) Types() []eventlog.Type {
	payloads := repairPayloads()
	out := make([]eventlog.Type, 0, len(payloads))
	for _, p := range payloads {
		out = append(out, p.EventType())
	}
	return out
}

func (repairsTable) Schema() []string {
	return []string{`CREATE TABLE repairs (id INTEGER PRIMARY KEY, state TEXT NOT NULL) STRICT`}
}

func (repairsTable) Apply(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
	set := func(id int64, state string) error {
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO repairs VALUES (?, ?)`, id, state); err != nil {
			return fmt.Errorf("%w: %w", projection.ErrDatabase, err)
		}
		return nil
	}
	switch p := ev.Payload.(type) {
	case repairAsked:
		return set(ev.Seq, "waiting")
	case repairBegun:
		return set(p.Repair, "begun")
	case repairEnded:
		return set(p.Repair, p.Verdict)
	}
	return nil
}

func (repairsTable) Systems() []projection.System { return nil }

// noCalls are the rules of an outbox that owes nothing: it is here for the
// goroutine that works on a wall clock.
type noCalls struct{}

func (noCalls) Owes(eventlog.Event) ([]outbox.Call, error)          { return nil, nil }
func (noCalls) Attempt(call int64, _ outbox.Outcome) outbox.Attempt { return phoned{Call: call} }

type workshop struct {
	caller
	*engine.Shell

	box *outbox.Outbox
}

func repairsStart() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

func newWorkshop(t *testing.T, clk *clock.Clock, seed string) *workshop {
	t.Helper()
	return newWorkshopThat(t, eventlog.Refusals{}, clk, seed)
}

func newWorkshopThat(t *testing.T, refusals eventlog.Refusals, clk *clock.Clock, seed string) *workshop {
	t.Helper()
	w := &workshop{}
	var err error
	if w.box, err = outbox.New(noCalls{}, outbox.Config{Clock: clk, Timeout: time.Minute}); err != nil {
		t.Fatal(err)
	}
	var (
		held engine.Held
		proj *projection.Projection
	)
	w.Shell, held, err = engine.New(engine.Config{
		Clock: clk, Rand: rng.New(7), Seed: strings.NewReader(seed), Domains: newRepairs, Refusals: refusals,
		Modules: []projection.Module{repairsTable{}, projection.Tableless("runners", runners.Types()...)},
		Around: func(p *projection.Projection) (before, after []eventlog.Observer, err error) {
			proj = p
			return nil, []eventlog.Observer{w.box}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	w.box.Loaded(held)
	t.Cleanup(func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	})
	rules, err := control.Runners[fix](w.Shell, held, `{"verdict": "fixed"}`)
	if err != nil {
		t.Fatal(err)
	}
	mux := w.api(held, proj)
	mux.Handle("/_twin/", control.New(w.Shell, control.Routes{control.RunnersPath: rules}))
	w.caller = caller{t, mux}
	return w
}

// api is the service's: ask for a repair, and see how it goes.
func (w *workshop) api(held engine.Held, proj *projection.Projection) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /repairs/{door}", func(rw http.ResponseWriter, r *http.Request) {
		var ev eventlog.Event
		err := w.Exclusive(func() (err error) {
			ev, err = held.Append(eventlog.Draft{Actor: "owner", Payload: repairAsked{Door: r.PathValue("door")}})
			return err //nolint:wrapcheck // for the test to see
		})
		if err != nil {
			control.Fail(rw, err)
			return
		}
		control.WriteJSON(rw, http.StatusCreated, map[string]int64{"id": ev.Seq})
	})
	mux.HandleFunc("GET /repairs/{id}", func(rw http.ResponseWriter, r *http.Request) {
		var state string
		ctx := r.Context()
		err := w.Exclusive(func() error {
			db, err := proj.Read(ctx)
			if err != nil {
				return err //nolint:wrapcheck // for the test to see
			}
			return db.QueryRowContext(ctx, `SELECT state FROM repairs WHERE id = ?`, r.PathValue("id")).Scan(&state)
		})
		if err != nil {
			control.Fail(rw, err)
			return
		}
		control.WriteJSON(rw, http.StatusOK, map[string]string{"state": state})
	})
	return mux
}

// manualWorkshop is one on a manual clock at the start.
func manualWorkshop(t *testing.T) *workshop {
	t.Helper()
	return newWorkshop(t, manualAt(t, repairsStart()), "")
}

func manualAt(t *testing.T, at time.Time) *clock.Clock {
	t.Helper()
	clk, err := clock.NewManual(at)
	if err != nil {
		t.Fatal(err)
	}
	return clk
}

func (w *workshop) post(typ, payload string) {
	w.t.Helper()
	w.want(200, ``, "POST", "/_twin/events", fmt.Sprintf(`{"actor":"owner","type":%q,"payload":%s}`, typ, payload))
}

func (w *workshop) rule(body string) {
	w.t.Helper()
	w.want(200, `runner_scripted`, "POST", control.RunnersPath, body)
}

func (w *workshop) advance(by string) {
	w.t.Helper()
	w.want(200, ``, "POST", "/_twin/clock", fmt.Sprintf(`{"advance":%q}`, by))
}

// story is what the log tells, an event a line: how many seconds after the start,
// what, and which repair or door. The rules' own events are left out.
func (w *workshop) story() []string {
	w.t.Helper()
	w.want(200, ``, "GET", "/_twin/status", "") // makes what is due
	evs := w.EventsAfter(0)
	out := make([]string, 0, len(evs))
	for _, ev := range evs {
		var what string
		switch p := ev.Payload.(type) {
		case repairAsked:
			what = fmt.Sprintf("%d asked %s", ev.Seq, p.Door)
		case repairBegun:
			what = fmt.Sprintf("%d begun by %s", p.Repair, p.By)
		case repairEnded:
			what = fmt.Sprintf("%d %s", p.Repair, p.Verdict)
		case repairCalledOff:
			what = fmt.Sprintf("%d called off", p.Repair)
		default:
			continue
		}
		out = append(out, fmt.Sprintf("%d: %s", int(ev.At.Sub(repairsStart()).Seconds()), what))
	}
	return out
}

// tells checks the story, and that the saved log tells it again: it loads to the
// same bytes, and the rules in force have done the same.
func (w *workshop) tells(want ...string) {
	w.t.Helper()
	if got := w.story(); !slices.Equal(got, want) {
		w.t.Fatalf("the log tells\n\t%s\nwant\n\t%s", strings.Join(got, "\n\t"), strings.Join(want, "\n\t"))
	}
	again := w.reloaded()
	for _, path := range []string{"/_twin/events", control.RunnersPath} {
		saved := w.want(200, "", "GET", path, "")
		if got := again.want(200, "", "GET", path, ""); got != saved {
			w.t.Errorf("GET %s of the saved log\n%s\nwant\n%s", path, got, saved)
		}
	}
	if got, want := again.Status().NextDue, w.Status().NextDue; !reflect.DeepEqual(got, want) {
		w.t.Errorf("the saved log is next due at %v, want %v", got, want)
	}
}

// reloaded is a twin made of the saved log, on a manual clock at the same time.
func (w *workshop) reloaded() *workshop {
	w.t.Helper()
	return newWorkshop(w.t, manualAt(w.t, w.Status().Clock.Now), w.want(200, "", "GET", "/_twin/events", ""))
}

const passes = `{"name":"front","start_after":5,"run_for":30,"outcome":{"verdict":"fixed"}}`

func frontStory() []string {
	return []string{"0: 2 asked front", "5: 2 begun by rule 1", "35: 2 fixed"}
}

// askFront is a rule, and a backend that asks for a repair, which it sees the state
// of.
func askFront(w *workshop) {
	w.t.Helper()
	w.want(200, `{"appended":[{"seq":1,"at":"2026-01-01T00:00:00Z","actor":"twin","type":"runner_scripted","payload":`+passes+`}]}`, "POST", control.RunnersPath, passes)
	w.want(201, `{"id":2}`, "POST", "/repairs/front", "")
}

func sees(w *workshop, state string) {
	w.t.Helper()
	w.want(200, `{"state":"`+state+`"}`, "GET", "/repairs/2", "")
}

// TestRunnerRuleOnEachClock: a rule starts a job and ends it at the right seconds,
// for a backend that asks for a job and waits, whatever moves the clock.
func TestRunnerRuleOnEachClock(t *testing.T) {
	t.Parallel()
	t.Run("manual", func(t *testing.T) {
		t.Parallel()
		w := manualWorkshop(t)
		askFront(w)
		for _, step := range []struct{ by, due, state string }{
			{"4s", `"next_due":"2026-01-01T00:00:05Z"`, "waiting"},
			{"1s", `"next_due":"2026-01-01T00:00:35Z"`, "begun"},
			{"29s", `"next_due":"2026-01-01T00:00:35Z"`, "begun"},
			{"1s", `"next_due":null`, "fixed"},
		} {
			w.advance(step.by)
			sees(w, step.state)
			w.want(200, step.due, "GET", "/_twin/status", "")
		}
		w.tells(frontStory()...)
	})
	t.Run("step", func(t *testing.T) {
		t.Parallel()
		// Only the backend's write steps the clock: neither the rule nor what it
		// brings on does.
		w := newWorkshop(t, stepFrom(t, repairsStart()), "")
		askFront(w)
		w.want(200, `"now":"2026-01-01T00:00:01Z"`, "GET", "/_twin/status", "")
		w.advance("3s")
		sees(w, "waiting")
		w.advance("1s")
		sees(w, "begun")
		w.advance("30s")
		sees(w, "fixed")
		w.want(200, `"now":"2026-01-01T00:00:35Z"`, "GET", "/_twin/status", "")
		w.tells(frontStory()...)
	})
}

// TestRunnerRuleOnAWallClock: the same, and it happens with nobody asking for
// anything, as the outbox's goroutine wakes for it.
func TestRunnerRuleOnAWallClock(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		began := time.Now() //nolint:forbidigo // the bubble's
		clk := clock.NewWallFrom(func() time.Time {
			return repairsStart().Add(time.Since(began)) //nolint:forbidigo // the bubble's
		})
		w := newWorkshop(t, clk, "")
		ctx, cancel := context.WithCancel(t.Context())
		ended := make(chan error, 1)
		go func() { ended <- w.box.KeepDelivering(ctx) }()
		askFront(w)
		time.Sleep(35*time.Second + 500*time.Millisecond) //nolint:forbidigo // the bubble's
		synctest.Wait()
		if got := w.EventsAfter(2); len(got) != 2 {
			t.Errorf("made by itself: %v", got)
		}
		sees(w, "fixed")
		w.tells(frontStory()...)
		cancel()
		if err := <-ended; err != nil {
			t.Error(err)
		}
	})
}

// TestRunnerRuleJumpedPast: one move of the clock past every time has each thing
// happen at its own second, and what it brings on be run too.
func TestRunnerRuleJumpedPast(t *testing.T) {
	t.Parallel()
	w := manualWorkshop(t)
	w.rule(`{"start_after":5,"run_for":30,"outcome":{"verdict":"fixed"}}`)
	w.post("repair_asked", `{"door":"front","then":["side","back"]}`)
	w.advance("24h")
	w.tells(
		"0: 2 asked front", "5: 2 begun by rule 1", "35: 2 fixed", "35: 5 asked side", "35: 6 asked back",
		"40: 5 begun by rule 1", "40: 6 begun by rule 1", "70: 5 fixed", "70: 6 fixed",
	)

	// Saved between two of its times, it goes on as it would have.
	w = manualWorkshop(t)
	w.rule(passes)
	w.post("repair_asked", `{"door":"front"}`)
	for _, by := range []string{"3s", "10s"} {
		w.advance(by)
		later := w.reloaded()
		later.advance("1h")
		later.tells("0: 2 asked front", "5: 2 begun by rule 1", "35: 2 fixed")
	}
}

// TestRunnerRulesThatMatch: a rule takes the nth, the next N or all of the jobs it
// matches. Every rule counts each, and the oldest whose window holds it takes it.
func TestRunnerRulesThatMatch(t *testing.T) {
	t.Parallel()
	w := manualWorkshop(t)
	w.rule(`{"name":"front","times":1,"run_for":1,"outcome":{"verdict":"broken"}}`)
	w.rule(`{"labels":["Ladder"],"run_for":2,"outcome":{"verdict":"fixed"}}`)
	w.rule(`{"name":"wood*","after":1,"times":1,"start_after":9}`) // never ends
	w.want(422, `runner rule: give run_for and outcome together`, "POST", control.RunnersPath, `{"run_for":3}`)
	w.want(422, `verdict \"perfect\"`, "POST", control.RunnersPath, `{"run_for":3,"outcome":{"verdict":"perfect"}}`)
	w.want(400, `want a runner rule, such as {\"name\": \"build\"`, "POST", control.RunnersPath, `{"run_for":3,"outcome":{"exit":0}}`)
	w.want(422, `only the harness`, "POST", "/_twin/events", `{"actor":"owner","type":"runners_cleared","payload":{}}`)

	// One that fails is tried again as another job, which both rules match again.
	w.post("repair_asked", `{"door":"front","kind":"wooden","tools":["ladder","saw"],"tries":2}`)
	w.advance("10s")
	w.post("repair_asked", `{"door":"side","kind":"wooden"}`)
	w.post("repair_asked", `{"door":"back","kind":"steel"}`)
	w.advance("1h")
	w.tells(
		"0: 4 asked front", "0: 4 begun by rule 1", "1: 4 broken", "1: 7 asked front", "1: 7 begun by rule 2", "3: 7 fixed",
		"10: 10 asked side", "10: 11 asked back",
	)
	// The third rule's window held the second try, which the second rule had.
	w.want(200, `{"jobs":[{"job":"10","names":["side","wooden"],"labels":[],"state":"waiting"},{"job":"11","names":["back","steel"],"labels":[],"state":"waiting"}],`+
		`"rules":[{"id":1,"at":"2026-01-01T00:00:00Z","name":"front","times":1,"run_for":1,"outcome":{"verdict":"broken"},"matched":2,"fired":1},`+
		`{"id":2,"at":"2026-01-01T00:00:00Z","labels":["Ladder"],"run_for":2,"outcome":{"verdict":"fixed"},"matched":2,"fired":1},`+
		`{"id":3,"at":"2026-01-01T00:00:00Z","name":"wood*","after":1,"times":1,"start_after":9,"matched":3,"fired":0}]}`, "GET", control.RunnersPath, "")
}

// TestRunnerRuleThatMatchesNothing: it changes nothing but the numbers after it.
func TestRunnerRuleThatMatchesNothing(t *testing.T) {
	t.Parallel()
	told := func(rules ...string) []eventlog.Event {
		w := manualWorkshop(t)
		for _, r := range rules {
			w.rule(r)
		}
		w.post("repair_asked", `{"door":"front","tools":["saw"]}`)
		w.advance("240h")
		if due := w.Status().NextDue; due != nil {
			t.Errorf("something is due at %s", due)
		}
		for _, r := range rules {
			w.want(200, strings.Trim(r, "{}")+`,"matched":0,"fired":0}`, "GET", control.RunnersPath, "")
		}
		evs := w.EventsAfter(int64(len(rules)))
		for i := range evs {
			evs[i].Seq -= int64(len(rules))
		}
		return evs
	}
	with, without := told(`{"name":"back","start_after":1}`, `{"labels":["saw","ladder"]}`), told()
	if !reflect.DeepEqual(with, without) {
		t.Errorf("with the rules %v, without %v", with, without)
	}
}

// TestRunnerRuleSetLater: a rule meets the jobs that wait already, in the order a
// runner takes them, and its seconds count from then. A scheduled one is set when the
// clock gets there.
func TestRunnerRuleSetLater(t *testing.T) {
	t.Parallel()
	w := manualWorkshop(t)
	w.post("repair_asked", `{"door":"front"}`)
	w.post("repair_asked", `{"door":"side"}`)
	w.post("repair_asked", `{"door":"back","priority":1}`)
	w.advance("60s")
	w.rule(`{"times":2,"start_after":5,"run_for":30,"outcome":{"verdict":"fixed"}}`)
	w.rule(`{"at":"2026-01-01T00:02:00Z","times":3,"start_after":1}`)
	w.advance("1h")
	// The one with a priority first. The later rule finds the side waiting still, and
	// counts it alone: the others are over.
	w.tells(
		"0: 1 asked front", "0: 2 asked side", "0: 3 asked back",
		"65: 3 begun by rule 4", "65: 1 begun by rule 4", "95: 3 fixed", "95: 1 fixed", "121: 2 begun by rule 9",
	)
}

// TestRunnersCleared: what a rule has started it ends, and what it hasn't waits
// again, for a rule set later.
func TestRunnersCleared(t *testing.T) {
	t.Parallel()
	w := manualWorkshop(t)
	w.rule(passes)
	w.post("repair_asked", `{"door":"front"}`)
	w.advance("6s")
	w.post("repair_asked", `{"door":"front"}`)
	w.advance("1s")
	w.want(200, `runners_cleared`, "DELETE", control.RunnersPath, "")
	w.want(200, `{"jobs":[{"job":"2","names":["front"],"labels":[],"state":"running","rule":1,"next":"2026-01-01T00:00:35Z"},{"job":"4","names":["front"],"labels":[],"state":"waiting"}],"rules":[]}`,
		"GET", control.RunnersPath, "")
	w.post("repair_asked", `{"door":"front"}`)
	w.advance("93s")
	w.tells("0: 2 asked front", "5: 2 begun by rule 1", "6: 4 asked front", "7: 6 asked front", "35: 2 fixed")
	w.rule(`{"times":1,"start_after":5}`)
	w.advance("1h")
	w.tells("0: 2 asked front", "5: 2 begun by rule 1", "6: 4 asked front", "7: 6 asked front", "35: 2 fixed", "105: 4 begun by rule 8")
	w.want(200, `"matched":2,"fired":1`, "GET", control.RunnersPath, "")
}

// TestRunnerRuleOvertaken: a job called off before its start never starts, one called
// off as it runs ends then, and one that somebody else begins, or ends, is theirs.
func TestRunnerRuleOvertaken(t *testing.T) {
	t.Parallel()
	w := manualWorkshop(t)
	w.rule(`{"name":"front","times":4,"start_after":5,"run_for":30,"outcome":{"verdict":"fixed"}}`)
	w.rule(`{"name":"lost","start_after":5}`)
	for range 4 {
		w.post("repair_asked", `{"door":"front"}`) // 3 to 6
	}
	w.post("repair_asked", `{"door":"lost"}`) // 7
	w.advance("2s")
	w.post("repair_called_off", `{"repair":3}`)
	w.post("repair_begun", `{"repair":4,"by":"hand"}`)
	w.advance("8s")
	w.post("repair_called_off", `{"repair":5}`)
	w.post("repair_ended", `{"repair":6,"verdict":"broken"}`)
	w.post("repair_called_off", `{"repair":7}`)
	w.advance("1h")
	w.tells(
		"0: 3 asked front", "0: 4 asked front", "0: 5 asked front", "0: 6 asked front", "0: 7 asked lost",
		"2: 3 called off", "2: 4 begun by hand",
		"5: 5 begun by rule 1", "5: 6 begun by rule 1", "5: 7 begun by rule 2",
		// Who runs the fifth says it stopped. Nobody will of the last.
		"10: 5 called off", "10: 5 given up", "10: 6 broken", "10: 7 called off",
	)
	// The one called off was one of the rule's four all the same.
	w.want(200, `"matched":4,"fired":4`, "GET", control.RunnersPath, "")
	w.post("repair_asked", `{"door":"front"}`)
	w.advance("1h")
	w.want(200, `"next_due":null`, "GET", "/_twin/status", "")
}

// TestRunnerRuleHeldUp: what the service won't have done now is done once it will,
// and a job's length counts from its real start.
func TestRunnerRuleHeldUp(t *testing.T) {
	t.Parallel()
	w := manualWorkshop(t)
	w.rule(passes)
	w.post("repair_asked", `{"door":"front"}`)
	w.post("shop_shut", `{}`)
	w.advance("60s")
	w.want(200, `"next_due":null`, "GET", "/_twin/status", "")
	w.want(200, `"state":"taken","rule":1,"next":"2026-01-01T00:00:05Z","held":"the shop is shut"}]`, "GET", control.RunnersPath, "")
	w.post("shop_opened", `{}`)
	w.advance("1h")
	w.tells("0: 2 asked front", "60: 2 begun by rule 1", "90: 2 fixed")
}

// TestRunnerRulesNeedADomain: a control plane made for another outcome than the
// log's is refused as the twin is made.
func TestRunnerRulesNeedADomain(t *testing.T) {
	t.Parallel()
	tw := newToy(t, "")
	if _, err := control.Runners[fix](tw.Shell, tw.held, `{}`); !errors.Is(err, control.ErrNoRunners) {
		t.Errorf("a twin without jobs: %v", err)
	}
}
