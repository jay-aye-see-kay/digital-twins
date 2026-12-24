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

func saved(t *testing.T, tw *twin.Twin) string {
	t.Helper()
	var b bytes.Buffer
	if err := tw.Save(&b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// TestSeededTwinsAreTheirOwn: the first twin of a seed and the ones after it
// are the twin twin.New makes, each its own: a write to one is in no other,
// before or after.
func TestSeededTwinsAreTheirOwn(t *testing.T) {
	t.Parallel()
	// A seed no other test of the binary has, so the first here is the first.
	seed := append(world.BaseJSONL(), []byte(`{"at":"2026-06-01T00:00:00Z","actor":"seeded-one","type":"user_created","payload":{"login":"seeded-one"}}`+"\n")...)
	now := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	build := func(now time.Time) *twin.Twin {
		t.Helper()
		tw, err := twintest.Seeded(at(t, now), seed)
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
	cfg := at(t, now)
	cfg.Seed = bytes.NewReader(seed)
	fresh, err := twin.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close() //nolint:errcheck // nothing was written
	want := saved(t, fresh)

	// The first is built, and the ones after start from the image.
	first, second := build(now), build(now)
	for i, tw := range []*twin.Twin{first, second, build(now), build(now)} {
		if got := saved(t, tw); got != want {
			t.Errorf("twin %d isn't the fresh load's", i+1)
		}
	}
	const write = `{"actor":"seeded-two","type":"user_created","payload":{"login":"seeded-two"}}`
	if _, _, err := second.Append(strings.NewReader(write)); err != nil {
		t.Fatal(err)
	}
	if saved(t, first) != want || saved(t, build(now)) != want {
		t.Error("a write to one twin is in another")
	}
	if _, _, err := first.Append(strings.NewReader(write)); err != nil {
		t.Fatal(err)
	}
	if got := saved(t, first); got != saved(t, second) || got == want {
		t.Error("the same write leaves the first twin and a copy with other logs")
	}
	// At another time it is another world: the last line is in the future.
	earlier := build(time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC))
	if s := earlier.Status(); s.Pending != 1 || s.Seq != first.Status().Seq-2 {
		t.Errorf("at an earlier time: %d events and %d scheduled", s.Seq, s.Pending)
	}
	for range 2 {
		if s := build(time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)).Status(); s.Pending != 1 {
			t.Errorf("a later twin at the earlier time has %d scheduled", s.Pending)
		}
	}
}

// TestSeededFailsAsNewDoes: a seed that doesn't load fails every twin of it
// alike, and so does one that fails after a base that loads.
func TestSeededFailsAsNewDoes(t *testing.T) {
	t.Parallel()
	bad := []byte(`{"at":"2026-01-01T00:00:00Z","actor":"nobody","type":"org_created","payload":{"login":"seeded-acme"}}` + "\n")
	cfg := at(t, time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC))
	cfg.Seed = bytes.NewReader(bad)
	_, want := twin.New(cfg)
	if want == nil {
		t.Fatal("an organisation of nobody's loaded")
	}
	for range 3 {
		if _, err := twintest.Seeded(at(t, time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)), bad); err == nil || err.Error() != want.Error() {
			t.Errorf("%v, want %v", err, want)
		}
	}
	base := []byte(`{"at":"2026-01-01T00:00:00Z","actor":"seeded-three","type":"user_created","payload":{"login":"seeded-three"}}` + "\n")
	whole := append(bytes.Clone(base), bad...)
	cfg = at(t, time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC))
	cfg.Seed = bytes.NewReader(whole)
	if _, want = twin.New(cfg); want == nil {
		t.Fatal("an organisation of nobody's loaded")
	}
	for range 3 {
		if _, err := twintest.SeededOn(at(t, time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)), base, whole); err == nil || err.Error() != want.Error() {
			t.Errorf("after a base that loads: %v, want %v", err, want)
		}
	}
}

// noItems renders no item of the events feed.
type noItems struct{}

func (noItems) RenderItem(context.Context, webhook.World, feed.Entry) (feed.Rendered, bool, error) {
	return feed.Rendered{}, false, nil
}

// TestSeededOnABase: twins whose seeds begin with one base and go on
// differently are each the twin twin.New makes of its seed, the first and the
// ones after. So is one whose seed doesn't begin with the base, and one whose
// events feed has the base's events in its window, which the image can't serve.
func TestSeededOnABase(t *testing.T) {
	t.Parallel()
	user := func(login string) []byte {
		return []byte(`{"at":"2026-06-01T00:00:00Z","actor":"` + login + `","type":"user_created","payload":{"login":"` + login + `"}}` + "\n")
	}
	base := append(world.BaseJSONL(), user("on-a-base")...)
	now := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	for i, tc := range []struct {
		seed []byte
		now  time.Time
		feed bool
	}{
		{seed: append(bytes.Clone(base), user("first")...), now: now},
		{seed: append(bytes.Clone(base), user("second")...), now: now},
		{seed: base, now: now},
		{seed: append(bytes.Clone(base), user("fourth")...), now: now, feed: true},
		{seed: world.BaseJSONL(), now: now}, // it doesn't begin with the base
		// Within a month of the base's last event, and one more at that time.
		{seed: append(bytes.Clone(base), user("sixth")...), now: time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC), feed: true},
		{seed: append(bytes.Clone(base), user("seventh")...), now: time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC), feed: true},
	} {
		with := func() twin.Config {
			cfg := at(t, tc.now)
			if tc.feed {
				cfg.Feed = noItems{}
			}
			return cfg
		}
		cfg := with()
		cfg.Seed = bytes.NewReader(tc.seed)
		fresh, err := twin.New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		got, err := twintest.SeededOn(with(), base, tc.seed)
		if err != nil {
			t.Fatalf("twin %d: %v", i+1, err)
		}
		if saved(t, got) != saved(t, fresh) || got.Status().Seq != fresh.Status().Seq {
			t.Errorf("twin %d isn't the fresh load's", i+1)
		}
		const write = `{"actor":"seeded-on","type":"user_created","payload":{"login":"seeded-on"}}`
		for _, tw := range []*twin.Twin{got, fresh} {
			if _, _, err := tw.Append(strings.NewReader(write)); err != nil {
				t.Fatal(err)
			}
		}
		if saved(t, got) != saved(t, fresh) {
			t.Errorf("twin %d: the same write leaves another log than the fresh load's", i+1)
		}
		for _, tw := range []*twin.Twin{got, fresh} {
			if err := tw.Close(); err != nil {
				t.Error(err)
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
			tw  *twin.Twin
			err error
		)
		if fresh {
			cfg.Seed = bytes.NewReader(seed)
			tw, err = twin.New(cfg)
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
