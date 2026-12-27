package twin

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

func start() time.Time { return time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC) }

// seed has alice, bob and acme at the start, and carol with a token dated an
// hour after start.
const seed = `{"at":"2026-01-01T00:00:00Z","actor":"alice","type":"user_created","payload":{"login":"alice"}}
{"at":"2026-01-01T00:00:00Z","actor":"bob","type":"user_created","payload":{"login":"bob"}}
{"at":"2026-01-01T00:00:01Z","actor":"alice","type":"org_created","payload":{"login":"acme"}}
{"at":"2026-01-01T00:00:02Z","actor":"alice","type":"repo_created","payload":{"owner":"acme","name":"api","visibility":"private"}}
{"at":"2026-01-01T00:00:03Z","actor":"alice","type":"token_issued","payload":{"token":"alice-token","login":"alice","scopes":["repo"]}}
{"at":"2026-01-01T01:01:00Z","actor":"carol","type":"user_created","payload":{"login":"carol"}}
`

func newTwin(t *testing.T, mode clock.Mode, logs *bytes.Buffer) *Twin {
	t.Helper()
	var (
		clk *clock.Clock
		err error
	)
	switch mode {
	case clock.Step:
		clk, err = clock.NewStep(start(), time.Second)
	case clock.Manual:
		clk, err = clock.NewManual(start())
	case clock.Wall:
		t.Fatal("a wall clock can't be moved, so no test twin uses one")
	default:
		t.Fatalf("unknown mode %v", mode)
	}
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{Clock: clk, Rand: rng.New(7), Seed: strings.NewReader(seed)}
	if logs != nil {
		cfg.Logger = slog.New(slog.NewTextHandler(logs, nil))
	}
	tw, err := New(cfg)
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

func appendLines(t *testing.T, tw *Twin, lines string) []eventlog.Event {
	t.Helper()
	evs, line, err := tw.Append(strings.NewReader(lines))
	if err != nil {
		t.Fatalf("append (line %d): %v", line, err)
	}
	return evs
}

func TestNewLoadsTheSeedAndSchedulesTheFuture(t *testing.T) {
	t.Parallel()

	tw := newTwin(t, clock.Step, nil)
	s := tw.Status()
	if s.Seq != 5 || s.Pending != 1 || s.Dropped != 0 || s.Broken != nil || s.RandomSeed != 7 {
		t.Errorf("status = %+v, want 5 recorded, 1 pending, nothing dropped, not broken, seed 7", s)
	}
	if want := time.Date(2026, 1, 1, 1, 1, 0, 0, time.UTC); s.NextDue == nil || !s.NextDue.Equal(want) {
		t.Errorf("next due = %v, want %v", s.NextDue, want)
	}
	if s.Clock.Mode != clock.Step || s.Clock.Step != time.Second || !s.Clock.Now.Equal(start()) {
		t.Errorf("clock = %+v", s.Clock)
	}
}

func TestNewRequiresClockAndRand(t *testing.T) {
	t.Parallel()

	clk, err := clock.NewManual(start())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New(Config{Rand: rng.New(1)}); !errors.Is(err, ErrConfig) {
		t.Errorf("no clock: error = %v, want ErrConfig", err)
	}
	if _, err := New(Config{Clock: clk}); !errors.Is(err, ErrConfig) {
		t.Errorf("no random source: error = %v, want ErrConfig", err)
	}
}

func TestBadSeedFailsLoudly(t *testing.T) {
	t.Parallel()

	clk, err := clock.NewManual(start())
	if err != nil {
		t.Fatal(err)
	}
	bad := `{"at":"2026-01-01T00:00:00Z","actor":"alice","type":"org_created","payload":{"login":"acme"}}` + "\n"
	_, err = New(Config{Clock: clk, Rand: rng.New(1), Seed: strings.NewReader(bad)})
	if !errors.Is(err, eventlog.ErrReference) || !strings.Contains(err.Error(), "line 1") {
		t.Errorf("a seed with an unknown actor: error = %v, want ErrReference naming line 1", err)
	}
}

func TestAppendStampsFromTheClock(t *testing.T) {
	t.Parallel()

	tw := newTwin(t, clock.Step, nil)
	evs := appendLines(t, tw, `{"actor":"bob","type":"token_issued","payload":{"token":"bob-token","login":"bob","scopes":["repo"]}}`+"\n\n"+
		`{"actor":"bob","type":"token_issued","payload":{"token":"bob-2","login":"bob","scopes":["repo"]}}`)
	if len(evs) != 2 || evs[0].Seq != 6 || evs[1].Seq != 7 || !evs[1].At.Equal(start().Add(time.Second)) {
		t.Errorf("appended %+v, want seq 6 and 7 a second apart", evs)
	}
	if got := tw.Status(); got.Seq != 7 || !got.Clock.Now.Equal(start().Add(2*time.Second)) {
		t.Errorf("status after = %+v", got)
	}
}

func TestAppendBatchIsAtomic(t *testing.T) {
	t.Parallel()

	tw := newTwin(t, clock.Step, nil)
	good := `{"actor":"bob","type":"token_issued","payload":{"token":"bob-token","login":"bob","scopes":["repo"]}}` + "\n"
	for name, tc := range map[string]struct {
		bad  string
		want error
	}{
		"a reference":      {`{"actor":"nobody","type":"token_issued","payload":{"token":"t","login":"bob","scopes":["repo"]}}`, eventlog.ErrReference},
		"a decode failure": {`{"actor":"bob","type":"token_issued","payload":{"tok":"t"}}`, eventlog.ErrDecode},
		"a duplicate":      {strings.TrimSpace(good), eventlog.ErrExists}, // of line 1, in the same batch
	} {
		before := tw.Status()
		// The bad line is line 3 (line 2 is blank), after a good one.
		evs, line, err := tw.Append(strings.NewReader(good + "\n" + tc.bad + "\n" + strings.ReplaceAll(good, "bob-token", "other")))
		if line != 3 {
			t.Errorf("%s: line %d, want 3", name, line)
		}
		if !errors.Is(err, tc.want) || len(evs) != 0 {
			t.Errorf("%s: %d events, error %v; want none and %v", name, len(evs), err, tc.want)
		}
		if after := tw.Status(); after.Seq != before.Seq || !after.Clock.Now.Equal(before.Clock.Now) {
			t.Errorf("%s: a refused batch changed the twin: %+v to %+v", name, before, after)
		}
	}
	// And the good lines on their own go in.
	evs, _, err := tw.Append(strings.NewReader(good + "\n\n"))
	if err != nil || len(evs) != 1 {
		t.Errorf("a good batch with trailing blank lines: %v, %v", evs, err)
	}
}

func TestClockMovesReleaseScheduledEventsAndReportDrops(t *testing.T) {
	t.Parallel()

	tw := newTwin(t, clock.Manual, nil)
	// Alice's token "shared" is valid when scheduled, but bob takes the name
	// first with a live write, so it is refused when it comes due.
	appendLines(t, tw, `{"at":"2026-01-01T01:00:00Z","actor":"alice","type":"token_issued","payload":{"token":"shared","login":"alice","scopes":["repo"]}}`)
	appendLines(t, tw, `{"actor":"bob","type":"token_issued","payload":{"token":"shared","login":"bob","scopes":["repo"]}}`)
	if got := tw.Status(); got.Pending != 2 || got.Seq != 6 {
		t.Fatalf("status = %+v, want 2 pending and bob's token recorded", got)
	}

	hour := time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)
	state, dropped, err := tw.SetClock(hour)
	if err != nil || len(dropped) != 1 || !errors.Is(dropped[0].Err, eventlog.ErrExists) || !state.Now.Equal(hour) {
		t.Fatalf("set the clock to the hour = %+v, %v, %v; want alice's duplicate dropped", state, dropped, err)
	}
	if got := tw.Status(); got.Pending != 1 || got.Seq != 6 || got.Dropped != 1 {
		t.Errorf("status = %+v, want carol's still pending and no sequence gap", got)
	}
	if got := tw.Dropped(); len(got) != 1 || got[0].Event.Seq != 0 || got[0].Event.Actor != "alice" {
		t.Errorf("dropped = %+v, want alice's token", got)
	}

	if _, _, err := tw.SetClock(start()); !errors.Is(err, clock.ErrBackwards) {
		t.Errorf("setting the clock back: error = %v, want ErrBackwards", err)
	}
	if _, _, err := tw.AdvanceClock(1500 * time.Millisecond); !errors.Is(err, clock.ErrPrecision) {
		t.Errorf("advancing by a fraction of a second: error = %v, want ErrPrecision", err)
	}
	if _, dropped, err := tw.AdvanceClock(time.Minute); err != nil || len(dropped) != 0 {
		t.Errorf("advance to carol's time: %v, %v", dropped, err)
	}
	if got := tw.Status(); got.Pending != 0 || got.NextDue != nil || got.Seq != 7 {
		t.Errorf("status = %+v, want everything released", got)
	}
}

func TestSaveRebuildsTheSameTwin(t *testing.T) {
	t.Parallel()

	tw := newTwin(t, clock.Step, nil)
	appendLines(t, tw, `{"actor":"bob","type":"token_issued","payload":{"token":"bob-token","login":"bob","scopes":["repo"]}}`)
	var saved bytes.Buffer
	if err := tw.Save(&saved); err != nil {
		t.Fatal(err)
	}

	clk, err := clock.NewStep(start().Add(time.Second), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	again, err := New(Config{Clock: clk, Rand: rng.New(7), Seed: bytes.NewReader(saved.Bytes())})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = again.Close() }() // a test twin
	var resaved bytes.Buffer
	if err := again.Save(&resaved); err != nil {
		t.Fatal(err)
	}
	if saved.String() != resaved.String() {
		t.Errorf("saved events changed across a reload:\n%s\n%s", saved.String(), resaved.String())
	}
	if a, b := tw.Status().Seq, again.Status().Seq; a != b {
		t.Errorf("seq %d vs %d", a, b)
	}
}

// Every operation is serialised: under the race detector this fails if any of
// the log, clock, projection or random source is touched by two goroutines.
func TestConcurrentUseIsSerialised(t *testing.T) {
	t.Parallel()

	tw := newTwin(t, clock.Step, nil)
	const workers, rounds = 8, 25
	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			for i := range rounds {
				line := fmt.Sprintf(`{"actor":"bob","type":"token_issued","payload":{"token":"bob-%d-%d","login":"bob","scopes":["repo"]}}`, w, i)
				if _, _, err := tw.Append(strings.NewReader(line)); err != nil {
					t.Errorf("append: %v", err)
					return
				}
				if _, _, err := tw.AdvanceClock(time.Second); err != nil {
					t.Errorf("advance: %v", err)
					return
				}
				err := tw.Exclusive(func() error {
					_ = tw.Rand().IntN(10)
					_ = tw.Clock().Now()
					_, err := tw.Reader().ViewerForToken(context.Background(), "alice-token")
					return err //nolint:wrapcheck // a test
				})
				if err != nil {
					t.Errorf("read: %v", err)
					return
				}
				_ = tw.Status()
			}
		})
	}
	wg.Wait()
	if got, want := tw.Status().Seq, int64(5+workers*rounds); got != want {
		t.Errorf("seq = %d, want %d: an append was lost", got, want)
	}
}

// A projection failure breaks the log. The twin must say so, refuse to serve
// stale data and keep saying it, but still report its status.
func TestBrokenTwinRefusesAndSaysSo(t *testing.T) {
	t.Parallel()

	var logs bytes.Buffer
	tw := newTwin(t, clock.Step, &logs)
	// Break the projection under the log's feet: the next tick can't apply.
	if err := tw.proj.Close(); err != nil {
		t.Fatal(err)
	}
	_, line, err := tw.Append(strings.NewReader(`{"actor":"bob","type":"token_issued","payload":{"token":"bob-token","login":"bob","scopes":["repo"]}}`))
	if !errors.Is(err, ErrBroken) || !errors.Is(err, eventlog.ErrObserver) || line != 1 {
		t.Fatalf("append on a failing projection: line %d, error %v; want ErrBroken wrapping ErrObserver", line, err)
	}

	ran := false
	if err := tw.Exclusive(func() error { ran = true; return nil }); !errors.Is(err, ErrBroken) || ran {
		t.Errorf("Exclusive on a broken twin: ran %v, error %v; want ErrBroken without running", ran, err)
	}
	if _, _, err := tw.AdvanceClock(time.Second); !errors.Is(err, ErrBroken) {
		t.Errorf("advance: error = %v, want ErrBroken", err)
	}
	var saved bytes.Buffer // which is how somebody gets their world back
	if err := tw.Save(&saved); err != nil || bytes.Count(saved.Bytes(), []byte("\n")) != 5+1 {
		t.Errorf("save: %v\n%s", err, saved.String())
	}
	if s := tw.Status(); !errors.Is(s.Broken, ErrBroken) || s.Seq != 5 {
		t.Errorf("status = %+v, want broken, with the event that failed not recorded", s)
	}
	if n := strings.Count(logs.String(), "the twin is broken"); n != 1 {
		t.Errorf("logged the breakage %d times, want once:\n%s", n, logs.String())
	}
}
