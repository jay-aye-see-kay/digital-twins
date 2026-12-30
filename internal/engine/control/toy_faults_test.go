package control_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// The doors that the toy panics at: as it checks a ring, and as it has changed half of the
// rows and is reading.
const (
	pit      = "pit"
	trapdoor = "trapdoor"
)

func fallAt(door, at string) {
	if door == at {
		panic("fell through the " + at)
	}
}

func fallReading(tx projection.Tx, door string) error {
	if door != trapdoor {
		return nil
	}
	_, err := projection.QueryAll(tx.Context(), tx, func(*sql.Rows) (int, error) {
		fallAt(door, trapdoor)
		return 0, nil
	}, `SELECT name FROM doors`)
	return err //nolint:wrapcheck // for the test to see
}

func dump(t *testing.T, tw *toy) string {
	t.Helper()
	var out string
	if err := tw.Exclusive(func() (err error) {
		out, err = tw.state.Dump(t.Context())
		return err //nolint:wrapcheck // for the test to see
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestToyAllOrNothing: whatever fails, half way through a batch, in a check, a change or what a
// write or the clock brings on, refused or panicking, leaves no trace: not in the state, on
// the clock, or in who waits. One request hears of it, over HTTP, and the twin goes on.
func TestToyAllOrNothing(t *testing.T) {
	t.Parallel()
	doors := []string{"front", pit, trapdoor}
	ring := func(door string) eventlog.Draft { return eventlog.By("visitor", bellRung{Door: door}) }
	relay := func(to string) eventlog.Draft { return eventlog.By("owner", doorAdded{Door: "relay", Relay: to}) }
	for name, c := range map[string]struct {
		status int
		says   string
		does   []eventlog.Draft // nil for a ring at the trapdoor, over HTTP
	}{
		"half way":               {422, `event 8 (bell_rung): unknown reference: door "nowhere"`, []eventlog.Draft{ring("front"), ring("front"), ring("nowhere")}},
		"a check":                {500, "fell through the pit (internal/engine/control/toy_faults_test.go:", []eventlog.Draft{ring("front"), ring(pit)}},
		"a change":               {500, "fell through the trapdoor", []eventlog.Draft{ring("front"), ring(trapdoor)}},
		"over the API":           {500, "fell through the trapdoor", nil},
		"a follow-up's check":    {500, "fell through the pit", []eventlog.Draft{relay(pit), ring("relay")}},
		"a follow-up's change":   {500, "fell through the trapdoor", []eventlog.Draft{relay(trapdoor), ring("relay")}},
		"a follow-up is refused": {500, `the twin refused what it called for itself, which is a fault of the twin's: event 8 (bell_rung): unknown reference: door "nowhere"`, []eventlog.Draft{relay("nowhere"), ring("relay")}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tw := newToy(t)
			for _, door := range doors {
				tw.did(t, "owner", doorAdded{Door: door})
			}
			tw.did(t, "visitor", bellRung{Door: "front"}, bellRung{Door: "front"})
			before, clk := dump(t, tw), tw.ReadClock()
			if c.does == nil {
				(caller{t, tw.handler()}).want(c.status, c.says, "POST", "/doors/"+trapdoor+"/ring", "")
			} else if _, _, err := tw.Do(c.does...); err == nil || control.StatusFor(err) != c.status || !strings.Contains(err.Error(), c.says) {
				t.Errorf("%v, want a %d with %s", err, c.status, c.says)
			}
			if after := dump(t, tw); after != before || tw.ReadClock() != clk {
				t.Errorf("at %+v it left\n%s\nwant\n%s", tw.ReadClock(), after, before)
			}
			tw.did(t, "visitor", bellRung{Door: "front"})
			tw.advance(t, time.Hour)
		})
	}
}

// TestToyDeadlineFails: a deadline that is refused in a test fails the clock's move, all of it.
func TestToyDeadlineFails(t *testing.T) {
	t.Parallel()
	tw := toyOf(t, engine.Config{Clock: manualAt(t, start())}, cursed())
	tw.did(t, "owner", doorAdded{Door: "front"}, curse{At: 90})
	tw.did(t, "visitor", bellRung{Door: "front"})
	before := dump(t, tw)
	for range 2 {
		if _, err := tw.AdvanceClock(time.Hour); !errors.Is(err, engine.ErrRefusedOwn) || !errors.Is(err, projection.ErrFault) || errors.Is(err, eventlog.ErrNotAllowed) {
			t.Errorf("the clock's move: %v", err)
		}
	}
	if after := dump(t, tw); after != before || !tw.ReadClock().Now.Equal(start()) {
		t.Errorf("at %s it left\n%s\nwant\n%s", tw.ReadClock().Now, after, before)
	}
	tw.advance(t, 89*time.Second) // up to there all is well
}

// curse is a module's fault: a deadline, and a follow-up of any ring at a door called again,
// that it offers and won't take while the curse lasts, or a follow-up that never ends.
type (
	curse struct {
		At int64 `json:"at"`
		// Full has the deadline's change find the disk full, on which SQLite may roll back all of
		// a transaction, and not the change alone.
		Full bool `json:"full,omitempty"`
	}
	curseLifted struct{}
	cursedDue   struct{}
)

func (curse) EventType() eventlog.Type       { return "curse" }
func (curseLifted) EventType() eventlog.Type { return "curse_lifted" }
func (cursedDue) EventType() eventlog.Type   { return "cursed_due" }

func cursed() projection.Module {
	return projection.Module{
		Name:     "cursed",
		Payloads: []eventlog.Payload{curse{}, curseLifted{}, cursedDue{}},
		Schema:   []string{`CREATE TABLE curses (due TEXT NOT NULL, refused INTEGER NOT NULL, done INTEGER NOT NULL, full INTEGER NOT NULL) STRICT`},
		Check: func(db projection.DB, ev eventlog.Event) error {
			if _, ok := ev.Payload.(cursedDue); ok && db.Has(`SELECT 1 FROM curses WHERE refused`) {
				return eventlog.ErrNotAllowed
			}
			return nil
		},
		Apply: func(tx projection.Tx, ev eventlog.Event) error {
			switch p := ev.Payload.(type) {
			case curse:
				tx.Exec(`INSERT INTO curses VALUES (?, ?, 0, ?)`, projection.FormatTime(ev.At.Add(time.Duration(p.At)*time.Second)), !p.Full, p.Full)
			case curseLifted:
				tx.Exec(`UPDATE curses SET refused = 0`)
			case cursedDue:
				if tx.Has(`SELECT 1 FROM curses WHERE full`) {
					if _, err := tx.ExecContext(tx.Context(), `ROLLBACK`); err != nil {
						return err //nolint:wrapcheck // for the test to see
					}
					panic("disk full")
				}
				tx.Exec(`UPDATE curses SET done = 1`)
			}
			return nil
		},
		Deadlines: []projection.Deadline{func(db projection.DB, _ time.Time, offer func(time.Time, func() eventlog.Draft) bool) {
			var due time.Time
			if db.Get(`SELECT due FROM curses WHERE NOT done`, nil, projection.ScanTime(&due)) {
				offer(due, func() eventlog.Draft { return twins(cursedDue{}) })
			}
		}},
	}
}

// TestToyLeavesOut: a command's twin goes on without what it refuses of its own: it says so
// once, makes what is behind it, isn't due for it again, and makes it after all if a later
// write has the state take it.
func TestToyLeavesOut(t *testing.T) {
	t.Parallel()
	var log bytes.Buffer
	tw := toyOf(t, engine.Config{Clock: manualAt(t, start()), LeaveOut: true, Logger: slog.New(slog.NewTextHandler(&log, nil))}, cursed())
	c := caller{t, tw.handler()}
	tw.did(t, "owner", doorAdded{Door: "front", Relay: "gone"}, doorAdded{Door: "back", Relay: "side"}, doorAdded{Door: "side"}, curse{At: 10})
	if _, _, err := tw.Do(eventlog.Draft{Actor: "visitor", Payload: bellRung{Door: "front"}}, eventlog.Draft{Actor: "visitor", Payload: bellRung{Door: "back"}}); err != nil {
		t.Fatal(err)
	}
	c.want(200, `"next_due":"2026-01-01T00:00:10Z","refused_follow_ups":1}`, "GET", "/__control/status", "")
	c.want(200, ``, "POST", "/__control/clock", `{"advance":"20s"}`)
	c.want(200, `"next_due":"2026-01-01T00:01:00Z","refused_follow_ups":2}`, "GET", "/__control/status", "")
	tw.did(t, "owner", bellAnswered{Door: "front"}) // asked again, and refused again, which is no news
	c.want(200, `"refused_follow_ups":2}`, "GET", "/__control/status", "")
	if n := strings.Count(log.String(), "a fault of the twin's, please report it"); n != 2 || !strings.Contains(log.String(), "door \\\"gone\\\"") {
		t.Errorf("it says\n%s", &log)
	}
	tw.did(t, "owner", curseLifted{})
	c.want(200, `"next_due":"2026-01-01T00:01:00Z"`, "GET", "/__control/status", "")
	if n, err := tw.one(t.Context(), `SELECT done FROM curses`); n != 1 || err != nil {
		t.Errorf("the deadline wasn't made once it could be: %v", err)
	}
	tw.wantHeard(t, "5 at 0:00 bell_rung front", "6 at 0:00 bell_rung back", "7 at 0:00 bell_rung side")

	// One that panics half way, with rows still open, is undone alone.
	tw.did(t, "owner", doorAdded{Door: trapdoor}, doorAdded{Door: "last", Relay: trapdoor})
	tw.did(t, "visitor", bellRung{Door: "last"})
	c.want(200, `"refused_follow_ups":3}`, "GET", "/__control/status", "")
	if n, err := tw.one(t.Context(), `SELECT rings FROM doors WHERE name = ?`, trapdoor); n != 0 || err != nil {
		t.Errorf("a follow-up that panicked rang %d times, %v", n, err)
	}
}

// TestToyDiskFull: what the twin would leave out takes all of the request with it, if the
// database has gone back to before that: the rest of it would be done without a transaction.
func TestToyDiskFull(t *testing.T) {
	t.Parallel()
	tw := toyOf(t, engine.Config{Clock: manualAt(t, start()), LeaveOut: true}, cursed())
	tw.did(t, "owner", doorAdded{Door: "front"}, curse{At: 10, Full: true})
	before, clk := dump(t, tw), tw.ReadClock()
	if _, err := tw.AdvanceClock(20 * time.Second); !errors.Is(err, projection.ErrRollback) {
		t.Errorf("the clock's move: %v", err)
	}
	if after := dump(t, tw); after != before || tw.ReadClock() != clk {
		t.Errorf("at %+v it left\n%s\nwant\n%s", tw.ReadClock(), after, before)
	}
	tw.did(t, "visitor", bellRung{Door: "front"})
}

// TestToyWithoutEnd: a chain of follow-ups that never ends is a fault, and no hang.
func TestToyWithoutEnd(t *testing.T) {
	t.Parallel()
	tw := newToy(t)
	tw.did(t, "owner", doorAdded{Door: "front", Relay: "back"}, doorAdded{Door: "back", Relay: "front"})
	before := dump(t, tw)
	if _, _, err := tw.Do(eventlog.Draft{Actor: "visitor", Payload: bellRung{Door: "front"}}); !errors.Is(err, engine.ErrRefusedOwn) {
		t.Errorf("it ended with %v", err)
	}
	if after := dump(t, tw); after != before {
		t.Error("it left a trace")
	}
}

// sick is a module whose question fails where the state says so: as it is asked, or as it says
// what is to be done.
func sick() projection.Module {
	type ail struct{ asked, said bool }
	is := func(db projection.DB, what string) (a ail) {
		db.Get(`SELECT asked, said FROM sick WHERE what = ?`, []any{what}, &a.asked, &a.said)
		if a.asked {
			db.Get(`SELECT nothing FROM nowhere`, nil)
		}
		return a
	}
	ring := func(a ail) eventlog.Draft {
		if a.said {
			panic("lost for words")
		}
		return twins(bellRung{Door: "front"})
	}
	return projection.Module{
		Name:     "sick",
		Payloads: []eventlog.Payload{fell{}},
		Schema:   []string{`CREATE TABLE sick (what TEXT PRIMARY KEY, asked INTEGER NOT NULL, said INTEGER NOT NULL) STRICT`},
		Apply: func(tx projection.Tx, ev eventlog.Event) error {
			if p, ok := ev.Payload.(fell); ok {
				tx.Exec(`INSERT OR REPLACE INTO sick VALUES (?, ?, ?)`, p.What, p.Asked, p.Said)
			}
			return nil
		},
		FollowUps: []projection.FollowUp{func(db projection.DB, offer func(eventlog.Draft) bool) {
			if a := is(db, "follow-up"); a.said {
				offer(ring(a))
			}
		}},
		Deadlines: []projection.Deadline{func(db projection.DB, _ time.Time, offer func(time.Time, func() eventlog.Draft) bool) {
			if a := is(db, "deadline"); a.said {
				offer(start(), func() eventlog.Draft { return ring(a) })
			}
		}},
	}
}

// fell has sick's question of a kind fail.
type fell struct {
	What  string `json:"what"`
	Asked bool   `json:"asked,omitempty"`
	Said  bool   `json:"said,omitempty"`
}

func (fell) EventType() eventlog.Type { return "fell" }

func fallsIll() []fell {
	return []fell{{"deadline", true, false}, {"deadline", false, true}, {"follow-up", true, false}, {"follow-up", false, true}}
}

// TestToyQuestionFails: a question of the twin's own that fails is left out as a write that is
// refused is: the twin says so once, counts it, and does all else, the deadlines of others too,
// until it works again.
func TestToyQuestionFails(t *testing.T) {
	t.Parallel()
	for _, how := range fallsIll() {
		var log bytes.Buffer
		tw := toyOf(t, engine.Config{Clock: manualAt(t, start()), LeaveOut: true, Logger: slog.New(slog.NewTextHandler(&log, nil))}, sick())
		c := caller{t, tw.handler()}
		tw.did(t, "owner", doorAdded{Door: "front"}, doorAdded{Door: "back"})
		tw.did(t, "visitor", bellRung{Door: "back"})
		tw.did(t, "owner", how)
		for range 2 {
			c.want(200, `"next_due":"2026-01-01T00:01:00Z","refused_follow_ups":1}`, "GET", "/__control/status", "")
			tw.did(t, "visitor", bellRung{Door: "front"})
		}
		if n := strings.Count(log.String(), "a fault of the twin's, please report it"); n != 1 || !strings.Contains(log.String(), `question="`+how.What+` 1 of sick"`) {
			t.Errorf("%+v: it says\n%s", how, &log)
		}
		tw.advance(t, time.Minute)
		if n, err := tw.one(t.Context(), `SELECT missed FROM doors WHERE name = 'back'`); n != 1 || err != nil {
			t.Errorf("%+v: the deadline of another was made %d times, %v", how, n, err)
		}
		tw.did(t, "owner", fell{What: how.What})
		c.want(200, `"refused_follow_ups":1}`, "GET", "/__control/status", "")
	}
}

// TestToyQuestionFailsLoudly: in a test such a question fails what it is asked in, which leaves
// nothing: the write that a follow-up comes after, and of a deadline whatever comes next.
func TestToyQuestionFailsLoudly(t *testing.T) {
	t.Parallel()
	for _, how := range fallsIll() {
		tw := toyOf(t, engine.Config{Clock: manualAt(t, start())}, sick())
		before := dump(t, tw)
		_, _, err := tw.Do(eventlog.By("owner", how))
		if how.What == "deadline" {
			if err != nil {
				t.Fatal(err)
			}
			_, err = tw.Status()
		} else if after := dump(t, tw); after != before {
			t.Errorf("%+v: it left\n%s\nwant\n%s", how, after, before)
		}
		if !errors.Is(err, projection.ErrFault) || !errors.Is(err, engine.ErrRefusedOwn) {
			t.Errorf("%+v: %v", how, err)
		}
	}
}

// TestToyAnswersInOneHold: /__control answers a change in the hold of the twin in which it made it,
// so that an answer that fails leaves nothing of the change.
func TestToyAnswersInOneHold(t *testing.T) {
	t.Parallel()
	tw := newToy(t)
	before := dump(t, tw)
	h := control.New(tw.Shell, nil, control.Routes{"/__control/consistency": control.Settings(tw.Shell, func(ctx context.Context) (any, error) {
		if n, err := tw.one(ctx, `SELECT seconds FROM lag`); n == 0 || err != nil {
			return n, err
		}
		panic("an answer that fails")
	}, "", func(p lagSet) (eventlog.Payload, error) { return p, nil })})
	c := caller{t, h}
	c.want(500, "an answer that fails", "PUT", "/__control/consistency", `{"seconds":2}`)
	if after := dump(t, tw); after != before {
		t.Errorf("it left\n%s\nwant\n%s", after, before)
	}
	c.want(200, "0", "GET", "/__control/consistency", "")
}
