package twintest

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
)

// world is one seed: how many twins that begin with it were asked for, and its
// image, nil if it has none.
type world struct {
	asked int
	once  sync.Once
	img   *twin.Image
}

// worlds are the test binary's, by their seeds' digests.
var worlds = struct { //nolint:gochecknoglobals // images of immutable worlds, built once a test binary
	mu sync.Mutex
	by map[[sha256.Size]byte]*world
}{by: map[[sha256.Size]byte]*world{}}

// Seeded is twin.New with cfg.Seed set to seed, for a test whose world other
// tests of its binary start from too: SeededOn, the whole seed being what they
// share.
func Seeded(cfg twin.Config, seed []byte) (*twin.Twin, error) {
	return SeededOn(cfg, seed, seed)
}

// SeededOn is twin.New with cfg.Seed set to seed, for a test whose seed begins
// with a world, base, that the seeds of other tests of its binary begin with
// too. The first twin on a base is built from its seed. The ones after start
// from an image of the base (twin.Image), which is the same twin without the
// ticks of the base's events: each is its own, and what one test writes no
// other sees.
//
// The image is of a twin of the base alone with its clock at the base's last
// event, built for it when the second twin is asked for. It is about a megabyte
// for the base world and is kept for the life of the binary, which is why a
// base only one test loads has none. A twin that is closed leaves its database,
// put back as the image has it, for the next (twin.Image.Reusing): a test must
// close its twin for that, and may not use it after, which fails.
//
// A seed that doesn't begin with the base is its own base. A twin that can't
// start from the image is built from its seed, every time: one with a blob
// store or a wall clock, one whose clock is before the base's last event, and
// one whose outbox or events feed would have made something of the base's
// events (twin.Config.From).
func SeededOn(cfg twin.Config, base, seed []byte) (*twin.Twin, error) {
	fresh := func() (*twin.Twin, error) {
		cfg.Seed, cfg.From = bytes.NewReader(seed), nil
		return twin.New(cfg)
	}
	if cfg.Clock == nil || cfg.Clock.Mode() == clock.Wall || cfg.Blobs != nil {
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
	w.once.Do(func() { w.img = imageOf(base) })
	if w.img == nil {
		return fresh()
	}
	cfg.Seed, cfg.From = bytes.NewReader(seed), w.img
	tw, err := twin.New(cfg)
	if errors.Is(err, twin.ErrConfig) {
		// The image doesn't fit this twin, or the configuration is wrong, which
		// a load from the seed says as it always did.
		return fresh()
	}
	return tw, err //nolint:wrapcheck // it is twin.New
}

// imageOf is the image of a twin of the seed alone with its clock at the seed's
// last event, so that it has recorded them all and nothing that time brings
// after: nil if the seed doesn't load.
func imageOf(seed []byte) *twin.Image {
	lines := bytes.Split(bytes.TrimSpace(seed), []byte("\n"))
	var last struct {
		At time.Time `json:"at"`
	}
	if err := json.Unmarshal(lines[len(lines)-1], &last); err != nil {
		return nil
	}
	clk, err := clock.NewManual(last.At)
	if err != nil {
		return nil
	}
	tw, err := twin.New(twin.Config{Clock: clk, Rand: rng.New(0), Seed: bytes.NewReader(seed)})
	if err != nil {
		return nil
	}
	img, err := tw.Image()
	if errors.Join(err, tw.Close()) != nil {
		return nil
	}
	return img.Reusing()
}
