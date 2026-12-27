package story_test

import (
	"bytes"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/countdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmpack"
)

// TestShapes, by the numbers they make. 2026-01-05 is a Monday.
func TestShapes(t *testing.T) {
	t.Parallel()
	const monday = "2026-01-05"
	for name, c := range map[string]struct {
		shape story.Shape
		want  []int64
	}{
		"the same":      {story.Daily(100), []int64{100, 100, 100, 100, 100, 100, 100, 100}},
		"weekends":      {story.Daily(100).Weekends(0.3), []int64{100, 100, 100, 100, 100, 30, 30, 100}},
		"growing":       {story.Daily(100).Growing(1.7), []int64{100, 110, 120, 130, 140, 150, 160, 170}},
		"falling":       {story.Daily(80).Growing(0), []int64{80, 69, 57, 46, 34, 23, 11, 0}},
		"a spike":       {story.Daily(64).Spike("2026-01-06", 9), []int64{64, 576, 320, 192, 128, 96, 80, 72}},
		"one before it": {story.Daily(64).Spike("2026-01-01", 9), []int64{96, 80, 72, 64, 64, 64, 64, 64}},
		"a bot":         {story.Daily(100).Weekends(0.5).Flood("2026-01-09", 2, 5000), []int64{100, 100, 100, 100, 5100, 5050, 50, 100}},
		"noise":         {story.Daily(1000).Noise(7), nil},
	} {
		got, err := c.shape.Days(monday, 8)
		again, _ := c.shape.Days(monday, 8)
		if err != nil || c.want != nil && !slices.Equal(got, c.want) || !slices.Equal(got, again) {
			t.Errorf("%s: %v, then %v, %v, want %v", name, got, again, err, c.want)
		}
		if c.want == nil && (slices.Min(got) < 900 || slices.Max(got) > 1100 || slices.Min(got) == slices.Max(got)) {
			t.Errorf("%s: %v", name, got)
		}
	}
	if one, err := story.Daily(5).Growing(3).Days(monday, 1); err != nil || !slices.Equal(one, []int64{5}) {
		t.Errorf("a day: %v, %v", one, err)
	}
	for name, shape := range map[string]story.Shape{"a spike": story.Daily(1).Spike("then", 2), "a flood": story.Daily(1).Flood("then", 2, 2)} {
		if _, err := shape.Days(monday, 2); !errors.Is(err, story.ErrStory) {
			t.Errorf("%s of no day: %v", name, err)
		}
	}
}

// TestDownloadsFollowLatest: a run for each version that latest was on, the days ahead
// among them.
func TestDownloadsFollowLatest(t *testing.T) {
	t.Parallel()
	start := time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)
	publish := func(w *story.World, days int, version string, how ...string) {
		w.At(start.AddDate(0, 0, days))
		if len(how) > 0 {
			w.Publish("ann", npmpack.Package{Name: "web", Version: version}, story.Tagged(how...))
			return
		}
		w.Publish("ann", npmpack.Package{Name: "web", Version: version})
	}
	w := story.New(start).User("ann", "ann@acme.test")
	publish(w, 0, "1.0.0-rc.1", "next") // the first is latest too
	publish(w, 2, "1.0.0")
	publish(w, 3, "2.0.0-rc.1", "next")
	publish(w, 4, "1.0.1")
	publish(w, 4, "1.0.2")
	w.Downloads("web", "2025-01-01", 1106, story.Daily(3))
	seed, err := w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	l, err := eventlog.Load(bytes.NewReader(seed), nil, twin.Domains)
	if err != nil {
		t.Fatal(err)
	}
	type run struct {
		from, version string
		days          int
	}
	var got []run
	for _, ev := range l.Events() {
		if p, ok := ev.Payload.(countdomain.DownloadsCounted); ok {
			for version := range p.Versions {
				got = append(got, run{p.From, version, len(p.Days)})
			}
		}
	}
	if want := []run{{"2025-01-01", "1.0.0-rc.1", 2}, {"2025-01-03", "1.0.0", 2}, {"2025-01-05", "1.0.2", 1100}, {"2028-01-10", "1.0.2", 2}}; !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
	for name, tell := range map[string]func(*story.World){
		"before it was published": func(w *story.World) { w.Downloads("web", "2024-12-31", 2, story.Daily(1)) },
		"of nothing":              func(w *story.World) { w.Downloads("wed", "2025-01-01", 2, story.Daily(1)) },
		"on no day":               func(w *story.World) { w.Downloads("web", "2025-01-32", 2, story.Daily(1)) },
		"no days":                 func(w *story.World) { w.Downloads("web", "2025-01-01", 0, story.Daily(1)) },
	} {
		w := story.New(start).User("ann", "ann@acme.test").Publish("ann", npmpack.Package{Name: "web", Version: "1.0.0"})
		tell(w)
		if w.Err() == nil {
			t.Errorf("%s: no refusal", name)
		}
		w.Downloads("web", "2025-01-01", 1, story.Daily(1)) // nor does a story go on
		if w.Err() == nil {
			t.Errorf("%s: forgotten", name)
		}
	}
}
