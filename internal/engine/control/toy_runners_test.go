package control_test

import (
	"context"
	"encoding/json"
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

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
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
		// For is what the end of another calls for, for one of the twin's own.
		For int64 `json:"for,omitempty"`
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

func checkFix(_ projection.DB, r runners.Rule[fix]) error {
	if r.Outcome == nil {
		return nil
	}
	f := *r.Outcome
	if f.Verdict != "fixed" && f.Verdict != "broken" {
		return fmt.Errorf("%w: verdict %q", eventlog.ErrInvalid, f.Verdict)
	}
	return nil
}

// repairs is the module.
func repairs() projection.Module {
	return projection.Module{
		Name: "repairs", Payloads: repairPayloads(), Check: checkRepair, Apply: applyRepair,
		Schema: []string{
			`CREATE TABLE repairs (id INTEGER PRIMARY KEY, asked TEXT NOT NULL, state TEXT NOT NULL DEFAULT 'waiting') STRICT`, // or begun, or how it ended
			`CREATE TABLE owed (id INTEGER PRIMARY KEY, asked TEXT NOT NULL) STRICT`,                                           // repairs that an end calls for
			`CREATE TABLE shop (shut INTEGER NOT NULL) STRICT`,
			`INSERT INTO shop VALUES (0)`,
		},
		FollowUps: []projection.FollowUp{owedRepairs}, Deadlines: []projection.Deadline{ruled},
	}
}

func isShut(db projection.DB) bool { return db.Has(`SELECT 1 FROM shop WHERE shut`) }

func repairOf(db projection.DB, id int64) (asked repairAsked, state string) {
	db.Get(`SELECT asked, state FROM repairs WHERE id = ?`, []any{id}, projection.ScanJSON(&asked), &state)
	return asked, state
}

func checkRepair(db projection.DB, ev eventlog.Event) error {
	in := func(repair int64, states ...string) error {
		if _, state := repairOf(db, repair); !slices.Contains(states, state) {
			return fmt.Errorf("%w: repair %d is not %v", eventlog.ErrReference, repair, states)
		}
		return nil
	}
	switch p := ev.Payload.(type) {
	case repairBegun:
		if isShut(db) {
			return fmt.Errorf("%w: the shop is shut", eventlog.ErrNotAllowed)
		}
		return in(p.Repair, "waiting")
	case repairEnded:
		return in(p.Repair, "begun")
	case repairCalledOff:
		return in(p.Repair, "waiting", "begun")
	}
	return nil
}

func repairID(seq int64) string { return strconv.FormatInt(seq, 10) }

func applyRepair(tx projection.Tx, ev eventlog.Event) error {
	set := func(id int64, state string) { tx.Exec(`UPDATE repairs SET state = ? WHERE id = ?`, state, id) }
	owe := func(p repairAsked) error {
		asked, err := json.Marshal(p)
		tx.Exec(`INSERT INTO owed (asked) VALUES (?)`, string(asked))
		return err //nolint:wrapcheck // for the test to see
	}
	switch p := ev.Payload.(type) {
	case repairAsked:
		tx.ExecAll(`DELETE FROM owed WHERE id = ?`, p.For)
		asked, err := json.Marshal(p)
		if err != nil {
			return err //nolint:wrapcheck // for the test to see
		}
		tx.Exec(`INSERT INTO repairs (id, asked) VALUES (?, ?)`, ev.Seq, string(asked))
		runners.Wait(tx, ev.At, runners.Job{ID: repairID(ev.Seq), Names: slices.DeleteFunc([]string{p.Door, p.Kind}, func(name string) bool { return name == "" }), Labels: p.Tools, Priority: p.Priority})
	case repairBegun:
		set(p.Repair, "begun")
		runners.Start(tx, ev.At, repairID(p.Repair))
	case repairEnded:
		set(p.Repair, p.Verdict)
		runners.Over(tx, repairID(p.Repair))
		r, _ := repairOf(tx.DB, p.Repair)
		if r.For = 0; p.Verdict == "broken" && r.Tries > 1 {
			r.Tries--
			return owe(r)
		}
		if p.Verdict == "fixed" {
			for _, door := range r.Then {
				if err := owe(repairAsked{Door: door, Kind: r.Kind, Tools: r.Tools}); err != nil {
					return err
				}
			}
		}
	case repairCalledOff:
		if _, state := repairOf(tx.DB, p.Repair); state == "begun" {
			runners.Stop(tx, ev.At, repairID(p.Repair))
		} else {
			set(p.Repair, "called off")
			runners.Over(tx, repairID(p.Repair))
		}
	case shopShut, shopOpened:
		_, shut := p.(shopShut)
		tx.Exec(`UPDATE shop SET shut = ?`, shut)
	}
	return nil
}

func owedRepairs(db projection.DB, offer func(eventlog.Draft) bool) {
	var p repairAsked
	var id int64
	for i := 0; db.Get(`SELECT id, asked FROM owed ORDER BY id LIMIT 1 OFFSET ?`, []any{i}, &id, projection.ScanJSON(&p)); i++ {
		if p.For = id; !offer(twins(p)) {
			return
		}
		p = repairAsked{}
	}
}

// ruled is what the rules have due, of what the shop allows.
func ruled(db projection.DB, until time.Time, offer func(time.Time, func() eventlog.Draft) bool) {
	runners.Next(db, until, func(due runners.Due[fix]) (from time.Time, ok bool) { return from, whyNot(db, due) == "" },
		func(due runners.Due[fix]) bool { return offer(due.At, func() eventlog.Draft { return does(due) }) })
}

func whyNot(db projection.DB, due runners.Due[fix]) string {
	if !due.Ends && isShut(db) {
		return "the shop is shut"
	}
	return ""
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

// noCalls are the rules of an outbox that owes nothing: it is here for the
// goroutine that works on a wall clock.
type noCalls struct{}

func (noCalls) Owes(eventlog.Event) (func() ([]outbox.Call, error), error) { return nil, nil } //nolint:nilnil // nobody is owed anything
func (noCalls) Attempt(call int64, _ outbox.Outcome) outbox.Attempt        { return phoned{Call: call} }
func (noCalls) Stamp(outbox.Call, time.Time) []outbox.Header               { return nil }
func (noCalls) Swaps(_, _ outbox.Call) bool                                { return false }

type workshop struct {
	caller
	*engine.Shell

	box     *outbox.Outbox
	writes  controltest.Writes
	modules []projection.Module
}

// newWorkshop is one with nothing asked of it, or that goes on from an image.
func newWorkshop(t *testing.T, clk *clock.Clock, from *projection.Image) *workshop {
	t.Helper()
	w := &workshop{}
	state, err := engine.NewState(from, repairs(), runners.Module(checkFix), outbox.Module())
	if err != nil {
		t.Fatal(err)
	}
	w.modules = state.Modules()
	if w.box, err = outbox.New(state, noCalls{}, outbox.Config{Timeout: time.Minute}); err != nil {
		t.Fatal(err)
	}
	var held engine.Held
	if w.Shell, held, err = engine.New(engine.Config{Clock: clk, Rand: rng.New(7), State: state, Around: []projection.Around{w.writes.Around}}); err != nil {
		t.Fatal(err)
	}
	w.box.Begin(held)
	t.Cleanup(func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	})
	mux := w.api(held, state)
	mux.Handle("/__control/", control.New(w.Shell, nil, control.Routes{control.RunnersPath: control.Runners(w.Shell, state, `{"verdict": "fixed"}`, whyNot)}))
	w.caller = caller{t, mux}
	return w
}

// api is the service's: ask for a repair, and see how it goes.
func (w *workshop) api(held engine.Held, state *projection.Projection) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /repairs/{door}", func(rw http.ResponseWriter, r *http.Request) {
		var done []eventlog.Event
		err := w.Exclusive(func() (err error) {
			done, _, err = held.Do(eventlog.Draft{Actor: "owner", Payload: repairAsked{Door: r.PathValue("door")}})
			return err //nolint:wrapcheck // for the test to see
		})
		if err != nil {
			control.Fail(rw, err)
			return
		}
		control.WriteJSON(rw, http.StatusCreated, map[string]int64{"id": done[0].Seq})
	})
	mux.HandleFunc("GET /repairs/{id}", func(rw http.ResponseWriter, r *http.Request) {
		var is string
		ctx := r.Context()
		err := w.Exclusive(func() error {
			db, err := state.Read(ctx)
			if err != nil {
				return err //nolint:wrapcheck // for the test to see
			}
			return db.QueryRowContext(ctx, `SELECT state FROM repairs WHERE id = ?`, r.PathValue("id")).Scan(&is)
		})
		if err != nil {
			control.Fail(rw, err)
			return
		}
		control.WriteJSON(rw, http.StatusOK, map[string]string{"state": is})
	})
	return mux
}

// manualWorkshop is one on a manual clock at the start.
func manualWorkshop(t *testing.T) *workshop {
	t.Helper()
	return newWorkshop(t, manualAt(t, start()), nil)
}

// last is the number of the last write.
func (w *workshop) last() int64 {
	w.t.Helper()
	s, err := w.Status()
	if err != nil {
		w.t.Fatal(err)
	}
	return s.Seq
}

func (w *workshop) post(typ, payload string) {
	w.t.Helper()
	if _, _, err := w.Do(eventlog.By("owner", controltest.Payload(w.t, w.modules, typ, payload))); err != nil {
		w.t.Fatal(err)
	}
}

func (w *workshop) rule(body string) {
	w.t.Helper()
	w.want(200, `"rules":[{"id":`, "POST", control.RunnersPath, body)
}

func (w *workshop) advance(by string) {
	w.t.Helper()
	w.want(200, ``, "POST", "/__control/clock", fmt.Sprintf(`{"advance":%q}`, by))
}

// story is what was written, a line each: how many seconds after the start,
// what, and which repair or door. The rules' own writes are left out.
func (w *workshop) story() []string {
	w.t.Helper()
	w.want(200, ``, "GET", "/__control/status", "") // makes what is due
	evs := w.writes.Between(0, w.last())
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
		out = append(out, fmt.Sprintf("%d: %s", int(ev.At.Sub(start()).Seconds()), what))
	}
	return out
}

func (w *workshop) tells(want ...string) {
	w.t.Helper()
	if got := w.story(); !slices.Equal(got, want) {
		w.t.Fatalf("it tells\n\t%s\nwant\n\t%s", strings.Join(got, "\n\t"), strings.Join(want, "\n\t"))
	}
}

// again is another that goes on from an image of this one, on a manual clock.
func (w *workshop) again() *workshop {
	w.t.Helper()
	img, err := w.Image()
	if err != nil {
		w.t.Fatal(err)
	}
	return newWorkshop(w.t, manualAt(w.t, start()), projection.ImageOf(img.Bytes()))
}

const passes = `{"name":"front","start_after":5,"run_for":30,"outcome":{"verdict":"fixed"}}`

func frontStory() []string {
	return []string{"0: 2 asked front", "5: 2 begun by rule 1", "35: 2 fixed"}
}

// askFront is a rule, and a backend that asks for a repair, which it sees the state
// of.
func askFront(w *workshop) {
	w.t.Helper()
	w.want(200, `{"jobs":[],"rules":[{"id":1,"at":"2026-01-01T00:00:00Z",`+strings.TrimSuffix(strings.TrimPrefix(passes, "{"), "}")+`,"matched":0,"fired":0}]}`, "POST", control.RunnersPath, passes)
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
			w.want(200, step.due, "GET", "/__control/status", "")
		}
		w.tells(frontStory()...)
	})
	t.Run("step", func(t *testing.T) {
		t.Parallel()
		// Only the backend's write steps the clock: neither the rule nor what it
		// brings on does.
		w := newWorkshop(t, stepFrom(t, start()), nil)
		askFront(w)
		w.want(200, `"now":"2026-01-01T00:00:01Z"`, "GET", "/__control/status", "")
		w.advance("3s")
		sees(w, "waiting")
		w.advance("1s")
		sees(w, "begun")
		w.advance("30s")
		sees(w, "fixed")
		w.want(200, `"now":"2026-01-01T00:00:35Z"`, "GET", "/__control/status", "")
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
			return start().Add(time.Since(began)) //nolint:forbidigo // the bubble's
		})
		w := newWorkshop(t, clk, nil)
		ctx, cancel := context.WithCancel(t.Context())
		ended := make(chan error, 1)
		go func() { ended <- w.box.KeepDelivering(ctx) }()
		askFront(w)
		time.Sleep(35*time.Second + 500*time.Millisecond) //nolint:forbidigo // the bubble's
		synctest.Wait()
		if got := w.writes.Between(2, w.last()); len(got) != 2 {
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

	// An image of it between two of its times goes on as it would have.
	w = manualWorkshop(t)
	w.rule(passes)
	w.post("repair_asked", `{"door":"front"}`)
	for by, want := range map[string][]string{"3s": {"5: 2 begun by rule 1", "35: 2 fixed"}, "10s": {"35: 2 fixed"}} {
		w := w.again()
		w.advance(by)
		later := w.again()
		later.advance("1h")
		later.tells(want...)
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
	if _, _, err := w.Do(eventlog.By("owner", controltest.Payload(t, w.modules, "runners_cleared", `{}`))); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("rules cleared by the owner: %v", err)
	}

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
		w.want(200, `"next_due":null`, "GET", "/__control/status", "")
		for _, r := range rules {
			w.want(200, strings.Trim(r, "{}")+`,"matched":0,"fired":0}`, "GET", control.RunnersPath, "")
		}
		evs := w.writes.Between(int64(len(rules)), w.last())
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
// runner takes them, and its seconds count from then.
func TestRunnerRuleSetLater(t *testing.T) {
	t.Parallel()
	w := manualWorkshop(t)
	w.post("repair_asked", `{"door":"front"}`)
	w.post("repair_asked", `{"door":"side"}`)
	w.post("repair_asked", `{"door":"back","priority":1}`)
	w.advance("60s")
	w.rule(`{"times":2,"start_after":5,"run_for":30,"outcome":{"verdict":"fixed"}}`)
	w.advance("60s")
	w.rule(`{"times":3,"start_after":1}`)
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
	w.want(200, `"rules":[]`, "DELETE", control.RunnersPath, "")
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
	w.want(200, `"next_due":null`, "GET", "/__control/status", "")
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
	w.want(200, `"next_due":null`, "GET", "/__control/status", "")
	w.want(200, `"state":"taken","rule":1,"next":"2026-01-01T00:00:05Z","held":"the shop is shut"}]`, "GET", control.RunnersPath, "")
	w.post("shop_opened", `{}`)
	w.advance("1h")
	w.tells("0: 2 asked front", "60: 2 begun by rule 1", "90: 2 fixed")
}
