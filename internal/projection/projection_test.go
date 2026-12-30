package projection_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

var (
	errBoom      = errors.New("boom")
	errSystemRan = errors.New("system failed")
)

type userCreated struct{ Login string }

func (userCreated) EventType() eventlog.Type { return "user_created" }

// users is a minimal module: it records each user_created in a table and
// runs a system that counts them. A login of "" is refused, "boom" fails Apply, and "sys"
// fails the system, after Apply wrote its row, and "panic" has it panic.
func users(name string) projection.Module {
	login := func(ev eventlog.Event) string { return ev.Payload.(userCreated).Login } //nolint:forcetypeassert // the tests only feed those
	return projection.Module{
		Name: name, Payloads: []eventlog.Payload{userCreated{}},
		Schema: []string{`CREATE TABLE ` + name + `_users (id INTEGER PRIMARY KEY, login TEXT NOT NULL) STRICT`,
			`CREATE TABLE ` + name + `_count (n INTEGER NOT NULL) STRICT`,
			`INSERT INTO ` + name + `_count (n) VALUES (0)`},
		Check: func(_ projection.DB, ev eventlog.Event) error {
			if login(ev) == "" {
				return eventlog.ErrInvalid
			}
			return nil
		},
		Apply: func(tx projection.Tx, ev eventlog.Event) error {
			if login(ev) == "boom" {
				return errBoom
			}
			tx.Exec(`INSERT INTO `+name+`_users (id, login) VALUES (?, ?)`, ev.Seq, login(ev))
			return nil
		},
		Systems: []projection.System{{Name: "count", Run: func(tx projection.Tx, ev eventlog.Event) error {
			switch login(ev) {
			case "sys":
				return errSystemRan
			case "panic":
				panic("the system panicked")
			}
			tx.Exec(`UPDATE ` + name + `_count SET n = (SELECT COUNT(*) FROM ` + name + `_users)`)
			return nil
		}}},
	}
}

// newProjection returns a projection for which it is always the zero time.
func newProjection(t *testing.T, modules ...projection.Module) *projection.Projection {
	t.Helper()
	p, err := projection.New(modules...)
	if err != nil {
		t.Fatal(err)
	}
	p.Bind(func() time.Time { return time.Time{} })
	return p
}

func readDB(t *testing.T, p *projection.Projection) projection.ReadDB {
	t.Helper()
	db, err := p.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func userEvent(seq int64, login string) eventlog.Event {
	return eventlog.Event{Seq: seq, At: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Actor: login, Payload: userCreated{Login: login}}
}

// do does one write.
func do(p *projection.Projection, ev eventlog.Event) error {
	return p.Atomically(func(tx projection.Tx) error { return p.Do(tx, ev, nil) }) //nolint:wrapcheck // for the test to see
}

func count(t *testing.T, p *projection.Projection, table string) int {
	t.Helper()
	var n int
	if err := readDB(t, p).QueryRowContext(context.Background(), `SELECT COUNT(*) FROM `+table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestAWriteAndItsSystems(t *testing.T) {
	t.Parallel()

	p := newProjection(t, users("a"))
	defer p.Close() //nolint:errcheck // a test
	for i, login := range []string{"alice", "bob"} {
		if err := do(p, userEvent(int64(i+1), login)); err != nil {
			t.Fatal(err)
		}
	}
	if p.Applied() != 2 || !p.Last().Equal(userEvent(0, "").At) || count(t, p, "a_users") != 2 {
		t.Errorf("applied %d, rows %d", p.Applied(), count(t, p, "a_users"))
	}
	var n int
	if err := readDB(t, p).QueryRowContext(context.Background(), `SELECT n FROM a_count`).Scan(&n); err != nil || n != 2 {
		t.Errorf("the system saw %d users (%v), want 2: it runs after the change", n, err)
	}
}

// TestWhatFailsRollsBack, all of it: a refusal is the module's, and anything else a fault,
// which is no refusal whatever caused it.
func TestWhatFailsRollsBack(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	p := newProjection(t, users("a"))
	defer p.Close() //nolint:errcheck // a test
	if err := do(p, userEvent(1, "alice")); err != nil {
		t.Fatal(err)
	}
	before, err := p.Dump(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for login, want := range map[string]struct {
		is   error
		says string
	}{
		"":      {eventlog.ErrInvalid, "event 3 (user_created): invalid event"},
		"boom":  {projection.ErrFault, "event 3 (user_created): a: boom"},
		"sys":   {projection.ErrFault, "event 3 (user_created): a.count: system failed"},
		"panic": {projection.ErrFault, "the system panicked (internal/projection/projection_test.go:"},
	} {
		ran := false
		err := p.Atomically(func(tx projection.Tx) error {
			tx.OnCommit(func() { ran = true })
			if err := p.Do(tx, userEvent(2, "bob"), nil); err != nil {
				return err //nolint:wrapcheck // for the test to see
			}
			return p.Do(tx, userEvent(3, login), nil)
		})
		if !errors.Is(err, want.is) || !strings.Contains(err.Error(), want.says) || errors.Is(err, errBoom) || errors.Is(err, errSystemRan) || ran {
			t.Errorf("%q: %v, want %s", login, err, want.says)
		}
		if after, err := p.Dump(ctx); err != nil || after != before || p.Applied() != 1 {
			t.Errorf("%q left a trace (%v, applied %d):\n%s\n%s", login, err, p.Applied(), before, after)
		}
	}
	if err := do(p, userEvent(2, "bob")); err != nil {
		t.Errorf("the projection should carry on: %v", err)
	}
}

// TestAroundSeesBothSides of a write that was checked, with every read at the write's time.
func TestAroundSeesBothSides(t *testing.T) {
	t.Parallel()
	p := newProjection(t, users("a"))
	defer p.Close() //nolint:errcheck // a test
	var saw []int
	var committed []string
	look := func() {
		var at string
		if err := readDB(t, p).QueryRowContext(context.Background(), `SELECT `+projection.ReadNow).Scan(&at); err != nil || at != "2026-01-01T00:00:00Z" {
			t.Errorf("a read inside a write is made at %s, %v", at, err)
		}
		saw = append(saw, count(t, p, "a_users"))
	}
	around := func(tx projection.Tx, ev eventlog.Event) (func() error, error) {
		look()
		if ev.Actor == "eve" {
			return nil, eventlog.ErrNotAllowed
		}
		return func() error {
			look()
			tx.OnCommit(func() { committed = append(committed, ev.Actor) })
			return nil
		}, nil
	}
	err := p.Atomically(func(tx projection.Tx) error {
		for i, login := range []string{"alice", "", "eve", "sys", "bob"} {
			want := map[string]error{"": eventlog.ErrInvalid, "eve": eventlog.ErrNotAllowed, "sys": projection.ErrFault}[login]
			if err := p.Atomically(func(tx projection.Tx) error { return p.Do(tx, userEvent(int64(i+1), login), around) }); !errors.Is(err, want) {
				t.Errorf("%q: %v, want %v", login, err, want)
			}
		}
		if committed != nil {
			t.Error("told before all is done")
		}
		return nil
	})
	if err != nil || !slices.Equal(saw, []int{0, 1, 1, 1, 1, 2}) || !slices.Equal(committed, []string{"alice", "bob"}) {
		t.Errorf("%v; it saw %v users, and committed %v", err, saw, committed)
	}
	if at := p.Last(); count(t, p, "a_users") != 2 || p.Applied() != 5 || at.IsZero() {
		t.Errorf("%d users after event %d at %s", count(t, p, "a_users"), p.Applied(), at)
	}
}

// TestARuleAsks: what a query can't answer is a fault of whoever asked, with no error to
// look at in the rule.
func TestARuleAsks(t *testing.T) {
	t.Parallel()
	p := newProjection(t, users("a"))
	defer p.Close() //nolint:errcheck // a test
	if err := do(p, userEvent(1, "alice")); err != nil {
		t.Fatal(err)
	}
	if err := p.Ask(t.Context(), func(db projection.DB) error {
		var id int64
		if !db.Has(`SELECT 1 FROM a_users WHERE login = ?`, "alice") || db.Has(`SELECT 1 FROM a_users WHERE login = ?`, "bob") ||
			!db.Get(`SELECT id FROM a_users`, nil, &id) || id != 1 || db.Get(`SELECT id FROM a_users WHERE id > 1`, nil, &id) {
			t.Error("the rows aren't what is asked of")
		}
		return errBoom
	}); !errors.Is(err, errBoom) {
		t.Errorf("a rule's own answer: %v", err)
	}
	if err := p.Ask(t.Context(), func(db projection.DB) error { db.Has(`SELECT nope FROM a_users`); return nil }); !errors.Is(err, projection.ErrFault) || !strings.Contains(err.Error(), "nope") {
		t.Errorf("a query that fails: %v", err)
	}
	for says, query := range map[string]string{"0 rows changed, not 1": `UPDATE a_users SET id = 1 WHERE id = 7`, "nope": `UPDATE a_users SET nope = 1`} {
		if err := p.Atomically(func(tx projection.Tx) error { tx.Exec(query); return nil }); !errors.Is(err, projection.ErrFault) || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v", query, err)
		}
	}
}

// TestASystemDecidesOnEveryType: one that says for which types it runs is run for no other,
// and there is no projection until it has said of each.
func TestASystemDecidesOnEveryType(t *testing.T) {
	t.Parallel()

	choosy := func(runs map[eventlog.Type]bool) projection.Module {
		m := users("a")
		m.Systems[0].Runs = runs
		return m
	}
	if _, err := projection.New(choosy(map[eventlog.Type]bool{"another": true})); !errors.Is(err, projection.ErrUndecided) || !strings.Contains(err.Error(), "a.count, user_created") {
		t.Errorf("a type nobody decided on: %v", err)
	}
	for runs, want := range map[bool]int{true: 1, false: 0} {
		p := newProjection(t, choosy(map[eventlog.Type]bool{"user_created": runs, "another": true}))
		defer p.Close() //nolint:errcheck // a test
		if err := do(p, userEvent(1, "alice")); err != nil {
			t.Fatal(err)
		}
		var n int
		if err := readDB(t, p).QueryRowContext(context.Background(), `SELECT n FROM a_count`).Scan(&n); err != nil || n != want || count(t, p, "a_users") != 1 {
			t.Errorf("runs %v: it counted %d (%v), want %d", runs, n, err, want)
		}
	}
}

type unheardOf struct{}

func (unheardOf) EventType() eventlog.Type { return "unheard_of" }

func TestModuleRegistration(t *testing.T) {
	t.Parallel()

	if _, err := projection.New(users("a"), users("b")); !errors.Is(err, eventlog.ErrDuplicateType) {
		t.Errorf("two modules for one type: %v", err)
	}
	p := newProjection(t, users("a"))
	defer p.Close() //nolint:errcheck // a test
	if got := p.EventTypes(); len(got) != 1 || got[0] != "user_created" {
		t.Errorf("event types %v", got)
	}
	if err := do(p, eventlog.Event{Seq: 1, Actor: "x", Payload: unheardOf{}}); !errors.Is(err, eventlog.ErrUnknownType) {
		t.Errorf("a type no module has: %v", err)
	}
}

// TestReadNowFollowsEveryRead checks that ReadNow is the moment of the latest
// Read, as it stays, moves forward and back, across a write that is rolled back once it has
// read, and as ReadState reports it.
func TestReadNowFollowsEveryRead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p, err := projection.New(users("a"))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close() //nolint:errcheck // a test
	if _, err := p.Read(ctx); !errors.Is(err, projection.ErrUnbound) {
		t.Errorf("read before Bind: %v, want ErrUnbound", err)
	}
	var now time.Time
	p.Bind(func() time.Time { return now })
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	states := map[int64]bool{}
	for i, at := range []time.Time{t0, t0, t0.Add(time.Second), t0.Add(time.Second), t0, t0.Add(time.Hour), {}} {
		if i == 3 {
			if err := p.Atomically(func(tx projection.Tx) error {
				return p.Do(tx, userEvent(1, "sys"), func(projection.Tx, eventlog.Event) (func() error, error) {
					count(t, p, "a_users")
					state, _ := p.ReadState()
					states[state] = true
					return nil, nil
				})
			}); err == nil {
				t.Fatal("the system didn't fail")
			}
		}
		now = at
		var got string
		if err := readDB(t, p).QueryRowContext(ctx, `SELECT `+projection.ReadNow).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if want := projection.FormatTime(at); got != want {
			t.Errorf("read %d at %s: ReadNow %q, want %q", i, at, got, want)
		}
		state, readAt := p.ReadState()
		if !readAt.Equal(at) {
			t.Errorf("read %d at %s: ReadState says %s", i, at, readAt)
		}
		if i == 3 && states[state] {
			t.Error("the state after a write that was rolled back has the number of the one inside it")
		}
	}
}
