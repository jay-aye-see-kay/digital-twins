package twintest

import (
	"strings"
	"sync"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// World is the base world with the stories named, for twin.Config.From. It is told once in a test
// binary. A twin that is closed leaves its database, put back as the image has it, for the next
// (projection.Image.Reusing): a test must close its twin for that, and may not use it after.
func World(stories ...string) (*twin.Image, error) {
	worlds.mu.Lock()
	defer worlds.mu.Unlock()
	key := strings.Join(stories, " ")
	if img := worlds.told[key]; img != nil {
		return img, nil
	}
	w, err := world.Tell(stories...)
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	img, err := w.Image()
	if err != nil {
		return nil, err //nolint:wrapcheck // as above
	}
	worlds.told[key] = img.Reusing()
	return worlds.told[key], nil
}

var worlds = struct { //nolint:gochecknoglobals // images of immutable worlds, made once a test binary
	mu   sync.Mutex
	told map[string]*twin.Image
}{told: map[string]*twin.Image{}}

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
