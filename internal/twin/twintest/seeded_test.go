package twintest_test

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/feed"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

func at(tb testing.TB, now time.Time) twin.Config {
	tb.Helper()
	clk, err := clock.NewStep(now, time.Second)
	if err != nil {
		tb.Fatal(err)
	}
	return twin.Config{Clock: clk, Rand: rng.New(1)}
}

func user(login string) string {
	return `{"at":"2026-06-01T00:00:00Z","actor":"` + login + `","type":"user_created","payload":{"login":"` + login + `"}}` + "\n"
}

// noItems renders no item of the events feed.
type noItems struct{}

func (noItems) RenderItem(context.Context, webhook.World, feed.Entry) (feed.Rendered, bool, error) {
	return feed.Rendered{}, false, nil
}

// TestSeededOnABase: twins whose seeds begin with one base and go on
// differently are each the twin New makes of its seed, the first and the
// ones after, and each its own. So is one whose seed doesn't begin with the base, and one whose
// events feed has the base's events in its window, which the image can't serve.
func TestSeededOnABase(t *testing.T) {
	t.Parallel()
	base := append(world.BaseJSONL(), user("on-a-base")...) // which no other test of the binary has
	now := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	for i, tc := range []struct {
		more string
		now  time.Time
		feed bool
	}{
		{user("first"), now, false},
		{user("second"), now, false},
		{"", now, false},
		{user("fourth"), now, true},
		// Within a month of the base's last event, and one more at that time.
		{user("fifth"), time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC), true},
		{user("sixth"), time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC), true},
	} {
		seed := append(bytes.Clone(base), tc.more...)
		with := func() twin.Config {
			cfg := at(t, tc.now)
			if tc.feed {
				cfg.Feed = noItems{}
			}
			return cfg
		}
		cfg := with()
		cfg.Seed = bytes.NewReader(seed)
		fresh, err := twintest.New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		got, err := twintest.SeededOn(with(), base, seed)
		if err != nil {
			t.Fatalf("twin %d: %v", i+1, err)
		}
		if got.Written() != fresh.Written() || got.Status() != fresh.Status() {
			t.Errorf("twin %d isn't the fresh load's", i+1)
		}
		for _, tw := range []*twintest.Twin{got, fresh} {
			if _, _, err := tw.Append(strings.NewReader(`{"actor":"after","type":"user_created","payload":{"login":"after"}}`)); err != nil {
				t.Fatal(err)
			}
		}
		if got.Written() != fresh.Written() {
			t.Errorf("twin %d: the same write is another than the fresh load's", i+1)
		}
		for _, tw := range []*twintest.Twin{got, fresh} {
			if err := tw.Close(); err != nil {
				t.Error(err)
			}
		}
	}
}

// TestSeededOnAnother: a seed that doesn't begin with the base is a base of its own.
func TestSeededOnAnother(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	tw, err := twintest.SeededOn(at(t, now), []byte(user("seeded-other")), world.BaseJSONL())
	if err != nil {
		t.Fatalf("a seed that doesn't begin with the base: %v", err)
	}
	cfg := at(t, now)
	cfg.Seed = bytes.NewReader(world.BaseJSONL())
	fresh, err := twintest.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if tw.Written() != fresh.Written() {
		t.Error("a seed that doesn't begin with the base isn't the fresh load's")
	}
	for _, tw := range []*twintest.Twin{tw, fresh} {
		if err := tw.Close(); err != nil {
			t.Error(err)
		}
	}
}

// TestSeededFailsAsNewDoes: a seed that doesn't load fails every twin of it
// alike, and so does one that fails after a base that loads.
func TestSeededFailsAsNewDoes(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	const bad = "nope\n"
	base := user("seeded-three")
	for _, seed := range []string{bad, base + bad} {
		cfg := at(t, now)
		cfg.Seed = strings.NewReader(seed)
		if _, err := twintest.New(cfg); err == nil {
			t.Fatal("it loaded")
		}
		for range 3 {
			if _, err := twintest.SeededOn(at(t, now), []byte(base), []byte(seed)); err == nil || !strings.Contains(err.Error(), "cannot decode event") {
				t.Errorf("%q: %v", seed, err)
			}
		}
	}
}

// BenchmarkSeeded is the base world from its seed and from an image.
func BenchmarkSeeded(b *testing.B) {
	seed := world.BaseJSONL()
	mk := func(fresh bool) {
		cfg := at(b, time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC))
		var (
			tw  *twintest.Twin
			err error
		)
		if fresh {
			cfg.Seed = bytes.NewReader(seed)
			tw, err = twintest.New(cfg)
		} else {
			tw, err = twintest.Seeded(cfg, seed)
		}
		if err != nil {
			b.Fatal(err)
		}
		_ = tw.Close()
	}
	b.Run("fresh", func(b *testing.B) {
		for b.Loop() {
			mk(true)
		}
	})
	b.Run("copied", func(b *testing.B) {
		mk(false)
		mk(false)
		for b.Loop() {
			mk(false)
		}
	})
}
