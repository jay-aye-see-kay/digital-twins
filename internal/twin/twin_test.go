package twin

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

func start() time.Time { return time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC) }

// seed has alice, bob and acme before the start.
func seed() []eventlog.Draft {
	return []eventlog.Draft{
		eventlog.Draft{Actor: "alice", At: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Payload: orgdomain.UserCreated{Login: "alice"}},
		eventlog.Draft{Actor: "bob", At: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Payload: orgdomain.UserCreated{Login: "bob"}},
		eventlog.Draft{Actor: "alice", At: time.Date(2026, 1, 1, 0, 0, 1, 0, time.UTC), Payload: orgdomain.OrgCreated{Login: "acme"}},
		eventlog.Draft{Actor: "alice", At: time.Date(2026, 1, 1, 0, 0, 2, 0, time.UTC), Payload: orgdomain.RepoCreated{Owner: "acme", Name: "api", Visibility: orgdomain.Private}},
		eventlog.Draft{Actor: "alice", At: time.Date(2026, 1, 1, 0, 0, 3, 0, time.UTC), Payload: orgdomain.TokenIssued{Token: "alice-token", Login: "alice", Scopes: []string{"repo"}}},
	}
}

// newTwin is a twin of the seed, on a clock that steps.
func newTwin(t *testing.T) *Twin {
	t.Helper()
	return stepTwin(t, start(), Config{Seed: strings.NewReader(seed())})
}

// stepTwin is a twin of cfg on a clock at now that steps a second a write.
func stepTwin(t *testing.T, now time.Time, cfg Config) *Twin {
	t.Helper()
	clk, err := clock.NewStep(now, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Clock, cfg.Rand = clk, rng.New(7)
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

func statusOf(t *testing.T, tw *Twin) Status {
	t.Helper()
	s, err := tw.Status()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func appendLines(t *testing.T, tw *Twin, lines []eventlog.Draft) []eventlog.Event {
	t.Helper()
	evs, line, err := tw.Append(strings.NewReader(lines))
	if err != nil {
		t.Fatalf("append (line %d): %v", line, err)
	}
	return evs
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
	bad := []eventlog.Draft{eventlog.Draft{Actor: "alice", At: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Payload: orgdomain.OrgCreated{Login: "acme"}}}
	_, err = New(Config{Clock: clk, Rand: rng.New(1), Seed: strings.NewReader(bad)})
	if !errors.Is(err, eventlog.ErrReference) || !strings.Contains(err.Error(), "line 1") {
		t.Errorf("a seed with an unknown actor: error = %v, want ErrReference naming line 1", err)
	}
}

func TestAppendStampsFromTheClock(t *testing.T) {
	t.Parallel()

	tw := newTwin(t)
	evs := appendLines(t, tw, []eventlog.Draft{
		eventlog.By("bob", orgdomain.TokenIssued{Token: "bob-token", Login: "bob", Scopes: []string{"repo"}}),
		eventlog.By("bob", orgdomain.TokenIssued{Token: "bob-2", Login: "bob", Scopes: []string{"repo"}}),
	})
	if len(evs) != 2 || evs[0].Seq != 6 || evs[1].Seq != 7 || !evs[1].At.Equal(start().Add(time.Second)) {
		t.Errorf("appended %+v, want seq 6 and 7 a second apart", evs)
	}
	if got := statusOf(t, tw); got.Seq != 7 || !got.Clock.Now.Equal(start().Add(2*time.Second)) {
		t.Errorf("status after = %+v", got)
	}
}

func TestAppendBatchIsAtomic(t *testing.T) {
	t.Parallel()

	tw := newTwin(t)
	good := []eventlog.Draft{eventlog.By("bob", orgdomain.TokenIssued{Token: "bob-token", Login: "bob", Scopes: []string{"repo"}})}
	for name, tc := range map[string]struct {
		bad  []eventlog.Draft
		want error
	}{
		"a reference":      {[]eventlog.Draft{eventlog.By("nobody", orgdomain.TokenIssued{Token: "t", Login: "bob", Scopes: []string{"repo"}})}, eventlog.ErrReference},
		"a decode failure": {`{"actor":"bob","type":"token_issued","payload":{"tok":"t"}}`, eventlog.ErrDecode},
		"a duplicate":      {strings.TrimSpace(good), eventlog.ErrExists}, // of line 1, in the same batch
	} {
		before := statusOf(t, tw)
		// The bad line is line 3 (line 2 is blank), after a good one.
		evs, line, err := tw.Append(strings.NewReader(good + "\n" + tc.bad + "\n" + strings.ReplaceAll(good, "bob-token", "other")))
		if line != 3 {
			t.Errorf("%s: line %d, want 3", name, line)
		}
		if !errors.Is(err, tc.want) || len(evs) != 0 {
			t.Errorf("%s: %d events, error %v; want none and %v", name, len(evs), err, tc.want)
		}
		if after := statusOf(t, tw); after.Seq != before.Seq || !after.Clock.Now.Equal(before.Clock.Now) {
			t.Errorf("%s: a refused batch changed the twin: %+v to %+v", name, before, after)
		}
	}
	// And the good lines on their own go in.
	evs, _, err := tw.Append(strings.NewReader(good + "\n\n"))
	if err != nil || len(evs) != 1 {
		t.Errorf("a good batch with trailing blank lines: %v, %v", evs, err)
	}
}

// Every operation is serialised: under the race detector this fails if any of
// the log, clock, projection or random source is touched by two goroutines.
func TestConcurrentUseIsSerialised(t *testing.T) {
	t.Parallel()

	tw := newTwin(t)
	const workers, rounds = 8, 25
	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			for i := range rounds {
				line := []eventlog.Draft{eventlog.By("bob", orgdomain.TokenIssued{Token: fmt.Sprintf("bob-%d-%d", w, i), Login: "bob", Scopes: []string{"repo"}})}
				if _, _, err := tw.Append(strings.NewReader(line)); err != nil {
					t.Errorf("append: %v", err)
					return
				}
				if _, err := tw.AdvanceClock(time.Second); err != nil {
					t.Errorf("advance: %v", err)
					return
				}
				err := tw.Exclusive(func() error {
					_ = tw.Rand().IntN(10)
					_ = tw.Clock().Now()
					_, err := tw.Reader().ViewerForToken(context.Background(), "alice-token")
					return err
				})
				if err != nil {
					t.Errorf("read: %v", err)
					return
				}
				_ = statusOf(t, tw)
			}
		})
	}
	wg.Wait()
	if got, want := statusOf(t, tw).Seq, int64(5+workers*rounds); got != want {
		t.Errorf("seq = %d, want %d: an append was lost", got, want)
	}
}
