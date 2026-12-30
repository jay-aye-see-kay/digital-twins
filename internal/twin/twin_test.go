package twin

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

func start() time.Time { return time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC) }

// people is a world with alice, bob and acme. It is told before any test begins, as a story
// can't be in a synctest bubble: Go closes its twin, from outside.
var people = func() *Image { //nolint:gochecknoglobals // an immutable world, as above
	begins := start().Add(-time.Minute)
	w := story.New(begins)
	w.Do("alice", orgdomain.UserCreated{Login: "alice"}).At(begins).Do("bob", orgdomain.UserCreated{Login: "bob"}).
		Do("alice", orgdomain.OrgCreated{Login: "acme"}).
		Do("alice", orgdomain.RepoCreated{Owner: "acme", Name: "api", Visibility: orgdomain.Private}).
		Do("alice", orgdomain.TokenIssued{Token: "alice-token", Login: "alice", Scopes: []string{"repo"}})
	img, err := w.Image()
	if err != nil {
		panic(err)
	}
	return img
}()

// newTwin goes on from people, on a clock that steps.
func newTwin(t *testing.T) *Twin {
	t.Helper()
	return stepTwin(t, start(), Config{From: people})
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

// tell does writes, each now and by itself.
func tell(t *testing.T, tw *Twin, drafts ...eventlog.Draft) (all []eventlog.Event) {
	t.Helper()
	for _, d := range drafts {
		done, _, err := tw.Do(d)
		if err != nil {
			t.Fatalf("%s by %s: %v", d.Payload.EventType(), d.Actor, err)
		}
		all = append(all, done...)
	}
	return all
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

func TestWritesAreStampedFromTheClock(t *testing.T) {
	t.Parallel()

	tw := newTwin(t)
	evs := tell(t, tw, eventlog.By("bob", orgdomain.TokenIssued{Token: "bob-token", Login: "bob", Scopes: []string{"repo"}}),
		eventlog.By("bob", orgdomain.TokenIssued{Token: "bob-2", Login: "bob", Scopes: []string{"repo"}}))
	if len(evs) != 2 || evs[0].Seq != 6 || evs[1].Seq != 7 || !evs[1].At.Equal(start().Add(time.Second)) {
		t.Errorf("appended %+v, want seq 6 and 7 a second apart", evs)
	}
	if got := statusOf(t, tw); got.Seq != 7 || !got.Clock.Now.Equal(start().Add(2*time.Second)) {
		t.Errorf("status after = %+v", got)
	}
}

func TestWritesTogetherAreAtomic(t *testing.T) {
	t.Parallel()

	tw := newTwin(t)
	good := eventlog.By("bob", orgdomain.TokenIssued{Token: "bob-token", Login: "bob", Scopes: []string{"repo"}})
	for name, tc := range map[string]struct {
		bad  eventlog.Draft
		want error
	}{
		"a reference": {eventlog.By("nobody", orgdomain.TokenIssued{Token: "t", Login: "bob", Scopes: []string{"repo"}}), eventlog.ErrReference},
		"a duplicate": {good, eventlog.ErrExists},
	} {
		before := statusOf(t, tw)
		evs, failed, err := tw.Do(good, tc.bad, eventlog.By("bob", orgdomain.TokenIssued{Token: "other", Login: "bob", Scopes: []string{"repo"}}))
		if failed != 1 || !errors.Is(err, tc.want) || len(evs) != 0 {
			t.Errorf("%s: %d events, number %d refused, error %v; want none, the second and %v", name, len(evs), failed, err, tc.want)
		}
		if after := statusOf(t, tw); after.Seq != before.Seq || !after.Clock.Now.Equal(before.Clock.Now) {
			t.Errorf("%s: refused writes changed the twin: %+v to %+v", name, before, after)
		}
	}
	tell(t, tw, good)
}

// Every operation is serialised: under the race detector this fails if any of
// the state, clock or random source is touched by two goroutines.
func TestConcurrentUseIsSerialised(t *testing.T) {
	t.Parallel()

	tw := newTwin(t)
	const workers, rounds = 8, 25
	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			for i := range rounds {
				if _, _, err := tw.Do(eventlog.By("bob", orgdomain.TokenIssued{Token: fmt.Sprintf("bob-%d-%d", w, i), Login: "bob", Scopes: []string{"repo"}})); err != nil {
					t.Errorf("write: %v", err)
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
		t.Errorf("seq = %d, want %d: a write was lost", got, want)
	}
}
