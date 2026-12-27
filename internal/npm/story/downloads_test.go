package story_test

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/countdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmpack"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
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
	type run struct {
		from, version string
		days          int
	}
	var got []run
	for _, ev := range told(t, w) {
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

// TestDownloadsFollowTags, over random releases and moves of latest: each day's downloads
// are of the version that latest was on at its end, whatever else was tagged, taken off or
// deprecated.
func TestDownloadsFollowTags(t *testing.T) {
	t.Parallel()
	const days = 30
	start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	for seed := range uint64(20) {
		r := rng.New(seed)
		w := story.New(start).User("ann", "ann@acme.test").Publish("ann", npmpack.Package{Name: "other", Version: "9.0.0"})
		w.Publish("ann", npmpack.Package{Name: "web", Version: "0.0.0"})
		versions, latest, said := []string{"0.0.0"}, "0.0.0", 0
		want := make([]string, days)
		for day := range days {
			w.At(start.AddDate(0, 0, day).Add(time.Hour))
			for range r.IntN(3) {
				v := versions[r.IntN(len(versions))]
				switch r.IntN(4) {
				case 0:
					v = fmt.Sprintf("0.0.%d", len(versions))
					tag := []string{"latest", "next"}[r.IntN(2)]
					w.Publish("ann", npmpack.Package{Name: "web", Version: v}, story.Tagged(tag))
					versions = append(versions, v)
					if tag == "latest" {
						latest = v
					}
				case 1:
					if v != latest {
						w.Tag("ann", "web", "latest", v)
						latest = v
					}
				case 2:
					w.Tag("ann", "web", "lts", v).Untag("ann", "web", "lts")
				default:
					said++
					w.Deprecate("ann", "web", strconv.Itoa(said), v)
				}
			}
			want[day] = latest
		}
		w.Downloads("web", "2025-01-01", days, story.Daily(1))
		got := versionsByDay(told(t, w))
		if !slices.Equal(got, want) {
			t.Errorf("seed %d: %v, want %v", seed, got, want)
		}
	}
}

// versionsByDay are what each day's downloads were told to be of, a version by itself.
func versionsByDay(events []eventlog.Event) (out []string) {
	for _, ev := range events {
		if p, ok := ev.Payload.(countdomain.DownloadsCounted); ok {
			for version := range p.Versions {
				out = append(out, slices.Repeat([]string{version}, len(p.Days))...)
			}
		}
	}
	return out
}

// told is a story's events.
func told(t *testing.T, w *story.World) []eventlog.Event {
	t.Helper()
	seed, err := w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	l, err := eventlog.Load(bytes.NewReader(seed), nil, twin.Domains)
	if err != nil {
		t.Fatal(err)
	}
	return l.Events()
}

// TestAdopted: an event for each stretch, with the days between it and the next.
func TestAdopted(t *testing.T) {
	t.Parallel()
	start := time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)
	web := func() *story.World {
		return story.New(start).User("ann", "ann@acme.test").
			Publish("ann", npmpack.Package{Name: "web", Version: "1.0.0"}).Publish("ann", npmpack.Package{Name: "web", Version: "2.0.0"})
	}
	both := countdomain.Shares{"1.0.0": 1, "2.0.0": 3}
	w := web().Adopted("web", 5, story.Daily(8).Growing(2), story.Stretch{From: "2025-01-01", Of: countdomain.All("1.0.0")}, story.Stretch{From: "2025-01-03", Of: both})
	var got []countdomain.DownloadsCounted
	for _, ev := range told(t, w) {
		if p, ok := ev.Payload.(countdomain.DownloadsCounted); ok {
			got = append(got, p)
		}
	}
	want := []countdomain.DownloadsCounted{
		{Package: "web", From: "2025-01-01", Days: []int64{8, 10}, Versions: countdomain.All("1.0.0")},
		{Package: "web", From: "2025-01-03", Days: []int64{12, 14, 16}, Versions: both},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}
	of := func(from string) story.Stretch { return story.Stretch{From: from, Of: both} }
	for name, stretches := range map[string][]story.Stretch{
		"none": nil, "on no day": {of("2025-01-32")}, "the second on no day": {of("2025-01-01"), of("then")},
		"one before another": {of("2025-01-02"), of("2025-01-01")}, "two of a day": {of("2025-01-01"), of("2025-01-01")}, "past the end": {of("2025-01-01"), of("2025-01-06")},
	} {
		if w := web().Adopted("web", 5, story.Daily(1), stretches...); !errors.Is(w.Err(), story.ErrStory) {
			t.Errorf("%s: %v", name, w.Err())
		} else if w.Adopted("web", 5, story.Daily(1), of("2025-01-01")); w.Err() == nil {
			t.Errorf("%s: forgotten", name)
		}
	}
}
