package control_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// The toy's requests as transactions. Each ring at the API costs a coin, whatever it is
// answered, and draws a tune.

func coins() projection.Module {
	return projection.Module{Name: "coins", Schema: []string{`CREATE TABLE coins (spent INTEGER NOT NULL) STRICT`, `INSERT INTO coins VALUES (0)`}}
}

func (t *toy) spend() error {
	return t.held.UseUp(func(tx projection.Tx) error { //nolint:wrapcheck // for the test to see
		tx.Exec(`UPDATE coins SET spent = spent + 1`)
		return nil
	})
}

func (t *toy) tune() (tune int, err error) {
	err = t.held.Draw("tunes", func(from *rng.Source) { tune = from.IntN(1_000_000) })
	return tune, err //nolint:wrapcheck // for the test to see
}

// stands is all that a request can change: the coins spent, the writes, the bells rung at the
// front, and the clock.
type stands struct {
	coins, writes, rings int
	at                   time.Duration
}

func (t *toy) stands(tb testing.TB) (s stands) {
	tb.Helper()
	ctx := tb.Context()
	if err := t.Exclusive(func() error {
		var err, err2 error
		s.coins, err = t.one(ctx, `SELECT spent FROM coins`)
		s.rings, err2 = t.one(ctx, `SELECT rings FROM doors WHERE name = 'front'`)
		s.writes, s.at = int(t.held.Seq()), t.Clock().Now().Sub(start())
		return errors.Join(err, err2)
	}); err != nil {
		tb.Fatal(err)
	}
	return s
}

var errOwn = errors.New("the twin's own")

// TestToyRequestIsOneTransaction: what a request uses up stands whatever it is answered, a
// write that is refused leaves nothing beside it, and a fault of the twin's own leaves nothing
// of the request at all, the clock's step included.
func TestToyRequestIsOneTransaction(t *testing.T) {
	t.Parallel()
	ring, nowhere := eventlog.Draft{Actor: "visitor", Payload: bellRung{Door: "front"}}, eventlog.Draft{Actor: "visitor", Payload: bellRung{Door: "nowhere"}}
	for name, c := range map[string]struct {
		request func(tw *toy) error
		want    stands
		fault   error
	}{
		"a read": {func(tw *toy) error { return tw.spend() }, stands{1, 1, 0, time.Second}, nil},
		"a write": {func(tw *toy) error {
			_, _, err := tw.held.Do(ring)
			return errors.Join(tw.spend(), err)
		}, stands{1, 2, 1, 2 * time.Second}, nil},
		"one that is refused, after another that is taken with it": {func(tw *toy) error {
			err := tw.spend()
			if _, failed, refused := tw.held.Do(ring, nowhere); failed != 1 || !errors.Is(refused, eventlog.ErrReference) {
				t.Errorf("%d, %v", failed, refused)
			}
			return errors.Join(err, tw.spend())
		}, stands{2, 1, 0, time.Second}, nil},
		"one that is refused, beside one that was taken before": {func(tw *toy) error {
			_, _, err := tw.held.Do(ring)
			if _, _, refused := tw.held.Do(nowhere); !errors.Is(refused, eventlog.ErrReference) {
				t.Error(refused)
			}
			return errors.Join(err, tw.spend())
		}, stands{1, 2, 1, 2 * time.Second}, nil},
		"an error of the twin's own": {func(tw *toy) error {
			_, _, err := tw.held.Do(ring)
			return errors.Join(tw.spend(), err, errOwn)
		}, stands{0, 1, 0, time.Second}, errOwn},
		"a panic": {func(tw *toy) error {
			if err := tw.spend(); err != nil {
				return err
			}
			if _, _, err := tw.held.Do(ring); err != nil {
				return err //nolint:wrapcheck // for the test to see
			}
			panic("the twin's own")
		}, stands{0, 1, 0, time.Second}, projection.ErrFault},
		"a panic as it uses something up": {func(tw *toy) error {
			return tw.held.UseUp(func(tx projection.Tx) error { //nolint:wrapcheck // for the test to see
				tx.Exec(`UPDATE coins SET spent = spent + 1`)
				tx.Exec(`UPDATE coins SET spent = 0 WHERE spent > 9`)
				return nil
			})
		}, stands{0, 1, 0, time.Second}, projection.ErrFault},
	} {
		tw := toyOf(t, engine.Config{Clock: stepFrom(t, start())}, coins())
		tw.did(t, "owner", doorAdded{Door: "front"})
		if err := tw.Exclusive(func() error { return c.request(tw) }); !errors.Is(err, c.fault) {
			t.Errorf("%s: %v", name, err)
		}
		if got := tw.stands(t); got != c.want {
			t.Errorf("%s: it stands at %+v, want %+v", name, got, c.want)
		}
		// And it goes on.
		tw.did(t, "visitor", bellRung{Door: "front"})
		if got := tw.stands(t); got.writes != c.want.writes+1 || got.rings != c.want.rings+1 {
			t.Errorf("%s: after one more ring it stands at %+v", name, got)
		}
	}
}

// TestToyDrawsGoOn: a random stream goes on from an image where it was, and what a request drew
// that failed is drawn again. The clock and the seed are the image's, unless others are given.
func TestToyDrawsGoOn(t *testing.T) {
	t.Parallel()
	draw := func(tw *toy, n int) (all []int) {
		t.Helper()
		for range n {
			if err := tw.Exclusive(func() error {
				tune, err := tw.tune()
				all = append(all, tune)
				return err
			}); err != nil {
				t.Fatal(err)
			}
		}
		return all
	}
	fresh := func() *toy { return toyOf(t, engine.Config{Clock: stepFrom(t, start().Add(time.Hour))}, coins()) }
	want := draw(fresh(), 6)

	tw := fresh()
	got := draw(tw, 2)
	if err := tw.Exclusive(func() error {
		_, err := tw.tune()
		return errors.Join(err, errOwn)
	}); !errors.Is(err, errOwn) {
		t.Fatal(err)
	}
	img, err := tw.Image()
	if err != nil {
		t.Fatal(err)
	}
	if first := append(slices.Clone(got), draw(tw, 4)...); !slices.Equal(first, want) {
		t.Errorf("it draws %v, want %v", first, want)
	}
	again := goOn(t, img, engine.Config{})
	if a, b := again.ReadClock(), tw.ReadClock(); a != b {
		t.Errorf("its clock is %+v, and the first's %+v", a, b)
	}
	if second := append(got, draw(again, 4)...); !slices.Equal(second, want) {
		t.Errorf("from its image it draws %v, want %v", second, want)
	}
	other := goOn(t, img, engine.Config{Clock: manualAt(t, start()), Rand: rng.New(8)})
	if s := other.ReadClock(); !s.Now.Equal(start().Add(time.Hour)) || s.Step != 0 {
		t.Errorf("another clock is at %+v", s)
	}
	if drawn := draw(other, 2); slices.Equal(drawn, want[:2]) || slices.Equal(drawn, want[2:4]) {
		t.Errorf("another seed draws %v", drawn)
	}
}

// goOn is a toy with coins that goes on from an image, with nothing of its own but what cfg has.
func goOn(t *testing.T, img *projection.Image, cfg engine.Config) *toy {
	t.Helper()
	var err error
	if cfg.State, err = engine.NewState(img, doorbells(), coins()); err != nil {
		t.Fatal(err)
	}
	tw := &toy{state: cfg.State}
	if tw.Shell, tw.held, err = engine.New(cfg); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tw.Close() })
	return tw
}
