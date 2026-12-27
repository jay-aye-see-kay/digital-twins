package projection_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

var (
	errBoom      = errors.New("boom")
	errSystemRan = errors.New("system failed")
)

// userModule is a minimal module: it records each user_created in a table and
// runs a system that counts them. A login of "boom" fails Apply, and "sys"
// fails the system, after Apply wrote its row, and "panic" has it panic.
type userModule struct{ name string }

func (m userModule) Name() string { return m.name }
func (userModule) Types() []eventlog.Type {
	return []eventlog.Type{orgdomain.TypeUserCreated}
}

func (m userModule) Schema() []string {
	return []string{`CREATE TABLE ` + m.name + `_users (id INTEGER PRIMARY KEY, login TEXT NOT NULL) STRICT`,
		`CREATE TABLE ` + m.name + `_count (n INTEGER NOT NULL) STRICT`,
		`INSERT INTO ` + m.name + `_count (n) VALUES (0)`}
}

func (m userModule) Apply(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
	login := ev.Payload.(orgdomain.UserCreated).Login //nolint:forcetypeassert // the test only feeds user_created
	if login == "boom" {
		return errBoom
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO `+m.name+`_users (id, login) VALUES (?, ?)`, ev.Seq, login) //nolint:gosec // the test names its own tables
	return err                                                                                             //nolint:wrapcheck // a test double
}

func (m userModule) Systems() []projection.System {
	return []projection.System{{Name: "count", Run: func(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
		switch ev.Payload.(orgdomain.UserCreated).Login { //nolint:forcetypeassert // as above
		case "sys":
			return errSystemRan
		case "panic":
			panic("the system panicked")
		}
		_, err := tx.ExecContext(ctx, `UPDATE `+m.name+`_count SET n = (SELECT COUNT(*) FROM `+m.name+`_users)`) //nolint:gosec // as above
		return err                                                                                               //nolint:wrapcheck // a test double
	}}}
}

// newProjection returns a projection bound to a freshness function that
// does nothing, as these tests have no log.
func newProjection(t *testing.T, modules ...projection.Module) *projection.Projection {
	t.Helper()
	p, err := projection.New(modules...)
	if err != nil {
		t.Fatal(err)
	}
	p.Bind(func() (time.Time, error) { return time.Time{}, nil })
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
	return eventlog.Event{
		Seq: seq, At: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Actor: login,
		Payload: orgdomain.UserCreated{Login: login},
	}
}

func count(t *testing.T, p *projection.Projection, table string) int {
	t.Helper()
	var n int
	if err := readDB(t, p).QueryRowContext(context.Background(), `SELECT COUNT(*) FROM `+table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestOneEventPerTick(t *testing.T) {
	t.Parallel()

	p := newProjection(t, userModule{name: "a"})
	defer p.Close() //nolint:errcheck // a test
	for i, login := range []string{"alice", "bob"} {
		if err := p.Observe(userEvent(int64(i+1), login)); err != nil {
			t.Fatal(err)
		}
	}
	if p.Applied() != 2 || count(t, p, "a_users") != 2 {
		t.Errorf("applied %d, rows %d", p.Applied(), count(t, p, "a_users"))
	}
	var n int
	if err := readDB(t, p).QueryRowContext(context.Background(), `SELECT n FROM a_count`).Scan(&n); err != nil || n != 2 {
		t.Errorf("the system saw %d users (%v), want 2: it runs in the same tick as the apply", n, err)
	}
	if err := p.Observe(userEvent(5, "carol")); !errors.Is(err, projection.ErrOutOfOrder) {
		t.Errorf("skipping a sequence number: %v", err)
	}
	if err := p.Observe(userEvent(2, "carol")); !errors.Is(err, projection.ErrOutOfOrder) {
		t.Errorf("repeating one: %v", err)
	}
}

func TestFailedTickRollsBack(t *testing.T) {
	t.Parallel()

	p := newProjection(t, userModule{name: "a"})
	defer p.Close() //nolint:errcheck // a test
	if err := p.Observe(userEvent(1, "alice")); err != nil {
		t.Fatal(err)
	}
	before, err := p.Dump(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Observe(userEvent(2, "boom")); !errors.Is(err, projection.ErrApply) || !errors.Is(err, errBoom) {
		t.Errorf("apply failure: %v", err)
	}
	// The system fails after Apply wrote its row: the row must go too.
	if err := p.Observe(userEvent(2, "sys")); !errors.Is(err, projection.ErrSystem) || !errors.Is(err, errSystemRan) {
		t.Errorf("system failure: %v", err)
	}
	after, err := p.Dump(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if before != after || p.Applied() != 1 {
		t.Errorf("a failed tick left a trace (applied %d):\n%s\n%s", p.Applied(), before, after)
	}
	if err := p.Observe(userEvent(2, "bob")); err != nil {
		t.Errorf("the projection should carry on after a rolled-back tick: %v", err)
	}
}

// choosy is a userModule whose system runs for the types that it is told of.
type choosy struct {
	userModule

	runs map[eventlog.Type]bool
}

func (m choosy) Systems() []projection.System {
	systems := m.userModule.Systems()
	systems[0].Runs = m.runs
	return systems
}

// TestASystemDecidesOnEveryType: one that says for which types it runs is run for no other,
// and there is no projection until it has said of each.
func TestASystemDecidesOnEveryType(t *testing.T) {
	t.Parallel()

	a := userModule{name: "a"}
	if _, err := projection.New(choosy{a, map[eventlog.Type]bool{"another": true}}); !errors.Is(err, projection.ErrUndecided) || !strings.Contains(err.Error(), "a.count, user_created") {
		t.Errorf("a type nobody decided on: %v", err)
	}
	for runs, want := range map[bool]int{true: 1, false: 0} {
		p := newProjection(t, choosy{a, map[eventlog.Type]bool{orgdomain.TypeUserCreated: runs, "another": true}})
		defer p.Close() //nolint:errcheck // a test
		if err := p.Observe(userEvent(1, "alice")); err != nil {
			t.Fatal(err)
		}
		var n int
		if err := readDB(t, p).QueryRowContext(context.Background(), `SELECT n FROM a_count`).Scan(&n); err != nil || n != want || count(t, p, "a_users") != 1 {
			t.Errorf("runs %v: it counted %d (%v), want %d", runs, n, err, want)
		}
	}
}

func TestModuleRegistration(t *testing.T) {
	t.Parallel()

	if _, err := projection.New(userModule{name: "a"}, userModule{name: "b"}); !errors.Is(err, projection.ErrDuplicateType) {
		t.Errorf("two modules for one type: %v", err)
	}
	p := newProjection(t, userModule{name: "a"})
	defer p.Close() //nolint:errcheck // a test
	if got := p.EventTypes(); len(got) != 1 || got[0] != orgdomain.TypeUserCreated {
		t.Errorf("event types %v", got)
	}
	other := eventlog.Event{Seq: 1, At: userEvent(1, "x").At, Actor: "x", Payload: orgdomain.UserProfileChanged{Login: "x"}}
	if err := p.Observe(other); !errors.Is(err, projection.ErrNoModule) {
		t.Errorf("an event type no module applies: %v", err)
	}
}

func TestRebuildMatchesAndFailsAtomically(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	events := []eventlog.Event{userEvent(1, "alice"), userEvent(2, "bob"), userEvent(3, "carol")}
	inc := newProjection(t, userModule{name: "a"})
	defer inc.Close() //nolint:errcheck // a test
	for _, ev := range events {
		if err := inc.Observe(ev); err != nil {
			t.Fatal(err)
		}
	}
	want, err := inc.Dump(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(want, `# a_users (id, login)`) || !strings.Contains(want, `2 | "bob"`) {
		t.Errorf("unexpected dump:\n%s", want)
	}

	reb := newProjection(t, userModule{name: "a"})
	defer reb.Close() //nolint:errcheck // a test
	if err := reb.Observe(userEvent(1, "stale")); err != nil {
		t.Fatal(err)
	}
	if err := reb.Rebuild(events); err != nil {
		t.Fatal(err)
	}
	if got, err := reb.Dump(ctx); err != nil || got != want || reb.Applied() != 3 {
		t.Errorf("rebuild differs (%v, applied %d):\n%s", err, reb.Applied(), got)
	}

	bad := []eventlog.Event{userEvent(1, "alice"), userEvent(2, "boom")}
	if err := reb.Rebuild(bad); !errors.Is(err, errBoom) {
		t.Errorf("rebuild with a bad event: %v", err)
	}
	if got, err := reb.Dump(ctx); err != nil || got != want || reb.Applied() != 3 {
		t.Error("a failed rebuild changed the projection")
	}
	if err := reb.Observe(userEvent(4, "dave")); err != nil {
		t.Errorf("the projection should still work after a failed rebuild: %v", err)
	}
}

// TestObserverFailureBreaksTheLog is the carry-over from card 005: the
// projection is the one fallible observer, and its error makes the log fatally
// broken.
func TestObserverFailureBreaksTheLog(t *testing.T) {
	t.Parallel()

	clk, err := clock.NewStep(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	l, err := eventlog.New(clk, func() []eventlog.Domain { return []eventlog.Domain{orgdomain.New()} })
	if err != nil {
		t.Fatal(err)
	}
	p := newProjection(t, userModule{name: "a"})
	defer p.Close() //nolint:errcheck // a test
	l.Subscribe(p)
	if _, err := l.Append(eventlog.Draft{Actor: "alice", Payload: orgdomain.UserCreated{Login: "alice"}}); err != nil {
		t.Fatal(err)
	}
	_, err = l.Append(eventlog.Draft{Actor: "boom", Payload: orgdomain.UserCreated{Login: "boom"}})
	if !errors.Is(err, eventlog.ErrObserver) || !errors.Is(err, errBoom) {
		t.Fatalf("append the failing event: %v", err)
	}
	if _, err := l.Append(eventlog.Draft{Actor: "bob", Payload: orgdomain.UserCreated{Login: "bob"}}); !errors.Is(err, eventlog.ErrBroken) {
		t.Errorf("append after the failure: %v, want ErrBroken", err)
	}
	if l.Len() != 1 || p.Applied() != 1 || count(t, p, "a_users") != 1 {
		t.Errorf("log has %d events, projection applied %d: they diverged", l.Len(), p.Applied())
	}
}

// TestAPanicEndsItsTick: a tick that panics is rolled back and returned as an error, and
// the database is there for whoever asks next.
func TestAPanicEndsItsTick(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	p := newProjection(t, userModule{name: "a"})
	defer p.Close() //nolint:errcheck // a test
	if err := p.Observe(userEvent(1, "alice")); err != nil {
		t.Fatal(err)
	}
	before, err := p.Dump(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Observe(userEvent(2, "panic")); !errors.Is(err, eventlog.ErrPanic) || !strings.Contains(err.Error(), "the system panicked (internal/projection/projection_test.go:") {
		t.Errorf("a tick that panics: %v", err)
	}
	if after, err := p.Dump(ctx); err != nil || after != before || p.Applied() != 1 {
		t.Errorf("after the panic, %v, %d applied:\n%s", err, p.Applied(), after)
	}
	if err := p.Observe(userEvent(2, "bob")); err != nil || count(t, p, "a_users") != 2 {
		t.Errorf("the next tick: %v", err)
	}
}

func TestReadNeedsAFreshnessFunction(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	p, err := projection.New(userModule{name: "a"})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close() //nolint:errcheck // a test
	if _, err := p.Read(ctx); !errors.Is(err, projection.ErrUnbound) {
		t.Errorf("read before Bind: %v, want ErrUnbound", err)
	}
	calls := 0
	p.Bind(func() (time.Time, error) { calls++; return time.Time{}, nil })
	if _, err := p.Read(ctx); err != nil || calls != 1 {
		t.Errorf("read: %v after %d freshness calls, want 1", err, calls)
	}
	p.Bind(func() (time.Time, error) { return time.Time{}, errBoom })
	if _, err := p.Read(ctx); !errors.Is(err, projection.ErrStale) || !errors.Is(err, errBoom) {
		t.Errorf("read with a failing freshness function: %v, want ErrStale", err)
	}
}

// TestReadNowFollowsEveryRead checks that ReadNow is the moment of the latest
// Read, as it stays, moves forward and back, across a Rebuild (at the moment
// of the read before it), and as ReadState
// reports it.
func TestReadNowFollowsEveryRead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p, err := projection.New(userModule{name: "a"})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close() //nolint:errcheck // a test
	var now time.Time
	p.Bind(func() (time.Time, error) { return now, nil })
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i, at := range []time.Time{t0, t0, t0.Add(time.Second), t0.Add(time.Second), t0, t0.Add(time.Hour), {}} {
		if i == 3 {
			if err := p.Rebuild([]eventlog.Event{userEvent(1, "x")}); err != nil {
				t.Fatal(err)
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
		if _, readAt := p.ReadState(); !readAt.Equal(at) {
			t.Errorf("read %d at %s: ReadState says %s", i, at, readAt)
		}
	}
}

// TestPinnedReadsReleaseNothing: inside Pinned a read is made at the given
// moment, before Bind too, and never asks what makes the projection current.
func TestPinnedReadsReleaseNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := newProjection(t, userModule{name: "a"})
	now := func() string {
		t.Helper()
		var got string
		if err := readDB(t, p).QueryRowContext(ctx, `SELECT `+projection.ReadNow).Scan(&got); err != nil { //nolint:contextcheck // readDB makes its own, as in every test here
			t.Fatal(err)
		}
		return got
	}
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	p.Bind(func() (time.Time, error) { return at.Add(time.Hour), nil })
	if err := p.Pinned(at, func() error {
		p.Bind(func() (time.Time, error) { return time.Time{}, errBoom })
		if got := now(); got != projection.FormatTime(at) {
			t.Errorf("pinned: %s", got)
		}
		if err := p.Pinned(at, func() error { return nil }); !errors.Is(err, projection.ErrPinned) {
			t.Errorf("nested: %v, want ErrPinned", err)
		}
		return errBoom
	}); !errors.Is(err, errBoom) {
		t.Errorf("pinned: %v, want fn's error", err)
	}
	p.Bind(func() (time.Time, error) { return at.Add(time.Hour), nil })
	if got := now(); got != projection.FormatTime(at.Add(time.Hour)) {
		t.Errorf("after: %s, want the clock's again", got)
	}

	// Held, it is the same for as long as somebody wants, and what is pinned meanwhile goes
	// before it.
	p.Hold(at)
	if got := now(); got != projection.FormatTime(at) {
		t.Errorf("held: %s", got)
	}
	if err := p.Pinned(at.Add(time.Minute), func() error {
		if got := now(); got != projection.FormatTime(at.Add(time.Minute)) {
			t.Errorf("pinned while it is held: %s", got)
		}
		return nil
	}); err != nil {
		t.Error(err)
	}
	p.Release()
	if got := now(); got != projection.FormatTime(at.Add(time.Hour)) {
		t.Errorf("released: %s, want the clock's again", got)
	}
}
