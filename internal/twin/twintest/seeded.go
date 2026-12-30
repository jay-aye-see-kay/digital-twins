package twintest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"sync"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/command"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/feed"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
)

// world is one seed: how many twins that begin with it were asked for, and its
// image, nil if it has none.
type world struct {
	asked int
	once  sync.Once
	img   *twin.Image
	wrote []eventlog.Event // by the seed
	// hooked is whether it has a webhook, and end the time of its last event.
	hooked bool
	end    time.Time
}

// tells is whether a twin made of the world would have something of its events that its image
// hasn't, as that is of a twin with no renderers: a webhook's deliveries, or items of the
// events feed.
func (w *world) tells(cfg twin.Config) bool {
	return cfg.Webhooks != nil && w.hooked || cfg.Feed != nil && !w.end.Before(cfg.Clock.Now().Add(-feed.Window))
}

// worlds are the test binary's, by their seeds' digests.
var worlds = struct { //nolint:gochecknoglobals // images of immutable worlds, built once a test binary
	mu sync.Mutex
	by map[[sha256.Size]byte]*world
}{by: map[[sha256.Size]byte]*world{}}

// Seeded is New with cfg.Seed set to seed, for a test whose world other
// tests of its binary start from too: SeededOn, the whole seed being what they
// share.
func Seeded(cfg twin.Config, seed []byte) (*Twin, error) {
	return SeededOn(cfg, seed, seed)
}

// SeededOn is New with cfg.Seed set to seed, for a test whose seed begins
// with a world, base, that the seeds of other tests of its binary begin with
// too. The first twin on a base is built from its seed. The ones after start
// from an image of the base (twin.Config.From): each is its own, and what one test writes no
// other sees.
//
// The image is of a twin of the base alone with its clock at the base's last
// event, built for it when the second twin is asked for. It is about a megabyte
// for the base world and is kept for the life of the binary, which is why a
// base only one test loads has none. A twin that is closed leaves its database,
// put back as the image has it, for the next (projection.Image.Reusing): a test must
// close its twin for that, and may not use it after, which fails.
//
// A seed that doesn't begin with the base is its own base. A twin that can't
// start from the image is built from its seed, every time: one with
// a wall clock, and one whose outbox or events feed would have made something of
// the base's events.
func SeededOn(cfg twin.Config, base, seed []byte) (*Twin, error) {
	fresh := func() (*Twin, error) {
		cfg.Seed, cfg.From = bytes.NewReader(seed), nil
		return New(cfg)
	}
	if cfg.Clock == nil || cfg.Clock.Mode() == clock.Wall {
		return fresh()
	}
	if !bytes.HasPrefix(seed, base) {
		base = seed
	}
	key := sha256.Sum256(base)
	worlds.mu.Lock()
	w := worlds.by[key]
	if w == nil {
		w = &world{}
		worlds.by[key] = w
	}
	w.asked++
	alone := w.asked == 1
	worlds.mu.Unlock()
	if alone {
		return fresh()
	}
	w.once.Do(func() { w.build(base) })
	if w.img == nil || w.tells(cfg) {
		return fresh()
	}
	cfg.Seed, cfg.From = bytes.NewReader(seed[len(base):]), w.img
	return keeping(cfg, w.wrote)
}

// build makes the image, of a twin of the seed alone, unless the seed doesn't load.
func (w *world) build(seed []byte) {
	var err error
	if w.end, err = command.SeedEnd(seed); err != nil {
		return
	}
	clk, err := clock.NewManual(w.end)
	if err != nil {
		return
	}
	tw, err := New(twin.Config{Clock: clk, Rand: rng.New(0), Seed: bytes.NewReader(seed)})
	if err != nil {
		return
	}
	img, err := tw.Image()
	w.wrote = tw.EventsAfter(0)
	asked := tw.Exclusive(func() error {
		return tw.Ask(context.Background(), func(db projection.DB) error {
			w.hooked = db.Has(`SELECT 1 FROM app_webhooks UNION ALL SELECT 1 FROM own_webhooks`)
			return nil
		})
	})
	if errors.Join(err, asked, tw.Close()) == nil {
		w.img = img.Reusing()
	}
}
