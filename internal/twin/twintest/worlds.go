package twintest

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// told is a world with its image, and what its story wrote.
type told struct {
	img   *twin.Image
	wrote []eventlog.Event
}

var worlds = struct { //nolint:gochecknoglobals // images of immutable worlds, made once a test binary
	mu   sync.Mutex
	told map[string]told
}{told: map[string]told{}}

func tellOnce(stories []string) (told, error) {
	worlds.mu.Lock()
	defer worlds.mu.Unlock()
	key := strings.Join(stories, " ")
	if is, ok := worlds.told[key]; ok {
		return is, nil
	}
	clk, err := clock.NewManual(world.Began())
	if err != nil {
		return told{}, err //nolint:wrapcheck // it says what it is
	}
	tw, err := New(twin.Config{Clock: clk, Rand: rng.New(0)})
	if err != nil {
		return told{}, err
	}
	defer tw.Close() //nolint:errcheck // a failure costs memory
	if err := world.TellIn(story.On(tw.Shell), stories...); err != nil {
		return told{}, err //nolint:wrapcheck // it says what it is
	}
	img, err := tw.Image()
	if err != nil {
		return told{}, err //nolint:wrapcheck // it says what it is
	}
	is := told{img: img.Reusing(), wrote: tw.EventsAfter(0)}
	worlds.told[key] = is
	return is, nil
}

// World is the base world with the stories named, for twin.Config.From. It is told once in a test
// binary. A twin that is closed leaves its database, put back as the image has it, for the next
// (projection.Image.Reusing): a test must close its twin for that, and may not use it after.
func World(stories ...string) (*twin.Image, error) {
	is, err := tellOnce(stories)
	return is.img, err
}

// Told is what the story of World wrote, and what the twin made of it by itself.
func Told(tb testing.TB, stories ...string) []eventlog.Event {
	tb.Helper()
	is, err := tellOnce(stories)
	if err != nil {
		tb.Fatal(err)
	}
	return is.wrote
}

// Base is World with no story.
func Base(tb testing.TB) *twin.Image { tb.Helper(); return Stories(tb) }

// Stories is World.
func Stories(tb testing.TB, names ...string) *twin.Image {
	tb.Helper()
	img, err := World(names...)
	if err != nil {
		tb.Fatal(err)
	}
	return img
}

// Of is the world that a story has come to, for twin.Config.From.
func Of(tb testing.TB, w *story.World) *twin.Image {
	tb.Helper()
	img, err := w.Image()
	if err != nil {
		tb.Fatal(err)
	}
	return img
}

// JSON is a value written as JSON, for one of a write's that is as a test's table or its
// request has it.
func JSON[T any](tb testing.TB, text string) (v T) {
	tb.Helper()
	dec := json.NewDecoder(strings.NewReader(text))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil || dec.InputOffset() != int64(len(text)) {
		tb.Fatalf("%s: %v, or more than one value", text, err)
	}
	return v
}
