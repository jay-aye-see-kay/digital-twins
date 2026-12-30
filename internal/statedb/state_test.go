package statedb_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

var (
	errBoom      = errors.New("boom")
	errSystemRan = errors.New("system failed")
)

type userCreated struct{ Login string }

func (userCreated) WriteType() write.Type { return "user_created" }

// users is a minimal module: it records each user_created in a table and
// runs a system that counts them. A login of "" is refused, "boom" fails Apply, and "sys"
// fails the system, after Apply wrote its row, and "panic" has it panic.
func users(name string) statedb.Module {
	login := func(w write.Write) string { return w.Payload.(userCreated).Login } //nolint:forcetypeassert // the tests only feed those
	return statedb.Module{
		Name: name, Payloads: []write.Payload{userCreated{}},
		Schema: []string{`CREATE TABLE ` + name + `_users (id INTEGER PRIMARY KEY, login TEXT NOT NULL) STRICT`,
			`CREATE TABLE ` + name + `_count (n INTEGER NOT NULL) STRICT`,
			`INSERT INTO ` + name + `_count (n) VALUES (0)`},
		Check: func(_ statedb.DB, w write.Write) error {
			if login(w) == "" {
				return write.ErrInvalid
			}
			return nil
		},
		Apply: func(tx statedb.Tx, w write.Write) error {
			if login(w) == "boom" {
				return errBoom
			}
			tx.Exec(`INSERT INTO `+name+`_users (id, login) VALUES (?, ?)`, w.Seq, login(w))
			return nil
		},
		Systems: []statedb.System{{Name: "count", Run: func(tx statedb.Tx, w write.Write) error {
			switch login(w) {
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

// newState returns a state for which it is always the zero time.
func newState(t *testing.T, modules ...statedb.Module) *statedb.State {
	t.Helper()
	p, err := statedb.New(modules...)
	if err != nil {
		t.Fatal(err)
	}
	p.Bind(func() time.Time { return time.Time{} })
	return p
}

func readDB(t *testing.T, p *statedb.State) statedb.ReadDB {
	t.Helper()
	db, err := p.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func newUser(seq int64, login string) write.Write {
	return write.Write{Seq: seq, At: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Actor: login, Payload: userCreated{Login: login}}
}

// do does one write.
func do(p *statedb.State, w write.Write) error {
	return p.Atomically(func(tx statedb.Tx) error { return p.Do(tx, w, nil) }) //nolint:wrapcheck // for the test to see
}

func count(t *testing.T, p *statedb.State, table string) int {
	t.Helper()
	var n int
	if err := readDB(t, p).QueryRowContext(context.Background(), `SELECT COUNT(*) FROM `+table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestAWriteAndItsSystems(t *testing.T) {
	t.Parallel()

	p := newState(t, users("a"))
	defer p.Close() //nolint:errcheck // a test
	for i, login := range []string{"alice", "bob"} {
		if err := do(p, newUser(int64(i+1), login)); err != nil {
			t.Fatal(err)
		}
	}
	if p.Applied() != 2 || !p.Last().Equal(newUser(0, "").At) || count(t, p, "a_users") != 2 {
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
	p := newState(t, users("a"))
	defer p.Close() //nolint:errcheck // a test
	if err := do(p, newUser(1, "alice")); err != nil {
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
		"":      {write.ErrInvalid, "event 3 (user_created): invalid event"},
		"boom":  {statedb.ErrFault, "event 3 (user_created): a: boom"},
		"sys":   {statedb.ErrFault, "event 3 (user_created): a.count: system failed"},
		"panic": {statedb.ErrFault, "the system panicked (internal/statedb/state_test.go:"},
	} {
		err := p.Atomically(func(tx statedb.Tx) error {
			if err := p.Do(tx, newUser(2, "bob"), nil); err != nil {
				return err //nolint:wrapcheck // for the test to see
			}
			return p.Do(tx, newUser(3, login), nil)
		})
		if !errors.Is(err, want.is) || !strings.Contains(err.Error(), want.says) || errors.Is(err, errBoom) || errors.Is(err, errSystemRan) {
			t.Errorf("%q: %v, want %s", login, err, want.says)
		}
		if after, err := p.Dump(ctx); err != nil || after != before || p.Applied() != 1 {
			t.Errorf("%q left a trace (%v, applied %d):\n%s\n%s", login, err, p.Applied(), before, after)
		}
	}
	if err := do(p, newUser(2, "bob")); err != nil {
		t.Errorf("the state should carry on: %v", err)
	}
}

// TestAroundSeesBothSides of a write that was checked, with every read at the write's time.
func TestAroundSeesBothSides(t *testing.T) {
	t.Parallel()
	p := newState(t, users("a"))
	defer p.Close() //nolint:errcheck // a test
	var saw []int
	look := func() {
		var at string
		if err := readDB(t, p).QueryRowContext(context.Background(), `SELECT `+statedb.ReadNow).Scan(&at); err != nil || at != "2026-01-01T00:00:00Z" {
			t.Errorf("a read inside a write is made at %s, %v", at, err)
		}
		saw = append(saw, count(t, p, "a_users"))
	}
	around := func(_ statedb.Tx, w write.Write) (func() error, error) {
		look()
		if w.Actor == "eve" {
			return nil, write.ErrNotAllowed
		}
		return func() error {
			look()
			return nil
		}, nil
	}
	err := p.Atomically(func(tx statedb.Tx) error {
		for i, login := range []string{"alice", "", "eve", "sys", "bob"} {
			want := map[string]error{"": write.ErrInvalid, "eve": write.ErrNotAllowed, "sys": statedb.ErrFault}[login]
			if err := p.Atomically(func(tx statedb.Tx) error { return p.Do(tx, newUser(int64(i+1), login), around) }); !errors.Is(err, want) {
				t.Errorf("%q: %v, want %v", login, err, want)
			}
		}
		return nil
	})
	if err != nil || !slices.Equal(saw, []int{0, 1, 1, 1, 1, 2}) {
		t.Errorf("%v; it saw %v users", err, saw)
	}
	if at := p.Last(); count(t, p, "a_users") != 2 || p.Applied() != 5 || at.IsZero() {
		t.Errorf("%d users after write %d at %s", count(t, p, "a_users"), p.Applied(), at)
	}
}

// TestARuleAsks: what a query can't answer is a fault of whoever asked, with no error to
// look at in the rule.
func TestARuleAsks(t *testing.T) {
	t.Parallel()
	p := newState(t, users("a"))
	defer p.Close() //nolint:errcheck // a test
	if err := do(p, newUser(1, "alice")); err != nil {
		t.Fatal(err)
	}
	if err := p.Ask(t.Context(), func(db statedb.DB) error {
		var id int64
		if !db.Has(`SELECT 1 FROM a_users WHERE login = ?`, "alice") || db.Has(`SELECT 1 FROM a_users WHERE login = ?`, "bob") ||
			!db.Get(`SELECT id FROM a_users`, nil, &id) || id != 1 || db.Get(`SELECT id FROM a_users WHERE id > 1`, nil, &id) {
			t.Error("the rows aren't what is asked of")
		}
		return errBoom
	}); !errors.Is(err, errBoom) {
		t.Errorf("a rule's own answer: %v", err)
	}
	if err := p.Ask(t.Context(), func(db statedb.DB) error { db.Has(`SELECT nope FROM a_users`); return nil }); !errors.Is(err, statedb.ErrFault) || !strings.Contains(err.Error(), "nope") {
		t.Errorf("a query that fails: %v", err)
	}
	for says, query := range map[string]string{"0 rows changed, not 1": `UPDATE a_users SET id = 1 WHERE id = 7`, "nope": `UPDATE a_users SET nope = 1`} {
		if err := p.Atomically(func(tx statedb.Tx) error { tx.Exec(query); return nil }); !errors.Is(err, statedb.ErrFault) || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v", query, err)
		}
	}
}

// TestASystemDecidesOnEveryType: one that says for which types it runs is run for no other,
// and there is no state until it has said of each.
func TestASystemDecidesOnEveryType(t *testing.T) {
	t.Parallel()

	choosy := func(runs map[write.Type]bool) statedb.Module {
		m := users("a")
		m.Systems[0].Runs = runs
		return m
	}
	if _, err := statedb.New(choosy(map[write.Type]bool{"another": true})); !errors.Is(err, statedb.ErrUndecided) || !strings.Contains(err.Error(), "a.count, user_created") {
		t.Errorf("a type nobody decided on: %v", err)
	}
	for runs, want := range map[bool]int{true: 1, false: 0} {
		p := newState(t, choosy(map[write.Type]bool{"user_created": runs, "another": true}))
		defer p.Close() //nolint:errcheck // a test
		if err := do(p, newUser(1, "alice")); err != nil {
			t.Fatal(err)
		}
		var n int
		if err := readDB(t, p).QueryRowContext(context.Background(), `SELECT n FROM a_count`).Scan(&n); err != nil || n != want || count(t, p, "a_users") != 1 {
			t.Errorf("runs %v: it counted %d (%v), want %d", runs, n, err, want)
		}
	}
}

type unheardOf struct{}

func (unheardOf) WriteType() write.Type { return "unheard_of" }

func TestModuleRegistration(t *testing.T) {
	t.Parallel()

	if _, err := statedb.New(users("a"), users("b")); !errors.Is(err, write.ErrDuplicateType) {
		t.Errorf("two modules for one type: %v", err)
	}
	p := newState(t, users("a"))
	defer p.Close() //nolint:errcheck // a test
	if got := p.WriteTypes(); len(got) != 1 || got[0] != "user_created" {
		t.Errorf("write types %v", got)
	}
	if err := do(p, write.Write{Seq: 1, Actor: "x", Payload: unheardOf{}}); !errors.Is(err, write.ErrUnknownType) {
		t.Errorf("a type no module has: %v", err)
	}
}

// TestReadNowFollowsEveryRead checks that ReadNow is the moment of the latest
// Read, as it stays, moves forward and back, across a write that is rolled back once it has
// read, and as ReadState reports it.
func TestReadNowFollowsEveryRead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p, err := statedb.New(users("a"))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close() //nolint:errcheck // a test
	if _, err := p.Read(ctx); !errors.Is(err, statedb.ErrUnbound) {
		t.Errorf("read before Bind: %v, want ErrUnbound", err)
	}
	var now time.Time
	p.Bind(func() time.Time { return now })
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	states := map[int64]bool{}
	for i, at := range []time.Time{t0, t0, t0.Add(time.Second), t0.Add(time.Second), t0, t0.Add(time.Hour), {}} {
		if i == 3 {
			if err := p.Atomically(func(tx statedb.Tx) error {
				return p.Do(tx, newUser(1, "sys"), func(statedb.Tx, write.Write) (func() error, error) {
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
		if err := readDB(t, p).QueryRowContext(ctx, `SELECT `+statedb.ReadNow).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if want := statedb.FormatTime(at); got != want {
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
