package twin

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/feed"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// ErrImage means the twin has state an image doesn't carry, so there is none
// of it.
var ErrImage = errors.New("no image of this twin")

// Image is a twin's world as it stood: its saved log, and its projection as
// bytes (projection.Image). A twin made from one (Config.From) is the twin
// that New makes of the saved log as a seed, without the ticks: the same
// events, the same schedule, the same answers to every read, and the same log
// after the same writes. It is how tests that each need a world of their own to
// write to pay for building it once (twintest.Seeded;
// docs/tools-and-shipping.md#how-the-checks-run).
//
// With a seed of its own (Config.Seed) such a twin is the one New makes of
// that seed, whose first events must be the image's: the image spares their
// ticks, and the rest are loaded as ever. So tests whose seeds begin with one
// world share its image.
//
// Like a restart from the saved log, it carries nothing that isn't in the log:
// the events dropped, the rate-limit budgets spent, the faults counted and the
// random draws made all start again. Nor does it carry what the log caused
// outside the projection, so a twin with webhooks or the events feed starts
// from one only if the image's events leave both empty (projection), and one
// with a blob store never does.
//
// One difference from a load is left: a seed that New refuses because a rule of
// the webhook catalogue fails on one of the image's events, which the events
// feed runs for every event, loads from the image. An image is of a world that
// loads.
//
// An image is never changed, so any number of twins can be made from one, at
// once.
type Image struct {
	log []byte
	// events are the recorded ones, which proj has applied, and lines each of
	// them as the log saves it.
	events []eventlog.Event
	lines  [][]byte
	proj   *projection.Image
}

// Image is the twin's world now. It fails with ErrImage for a twin that
// derives webhook deliveries or the events feed, or has a blob store: they
// hold what the log caused outside the projection (rendered for one origin,
// kept in one directory), which an image doesn't carry.
func (t *Twin) Image() (*Image, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.outbox != nil || t.feed != nil || t.blobs != nil {
		return nil, fmt.Errorf("%w: it has webhooks, the events feed or a blob store", ErrImage)
	}
	if err := t.healthy(); err != nil {
		return nil, err
	}
	var log bytes.Buffer
	if err := t.log.Save(&log); err != nil {
		return nil, fmt.Errorf("image: save events: %w", err)
	}
	proj, err := t.proj.Image(context.Background())
	if err != nil {
		return nil, fmt.Errorf("image: %w", err)
	}
	img := &Image{log: log.Bytes(), events: t.log.Events(), proj: proj}
	if img.lines, err = lines(img.events); err != nil {
		return nil, err
	}
	return img, nil
}

// Reusing is the image with its twins' databases used again: closing a twin
// puts its database back as the image has it, for the next twin to start from
// (projection.Image.Reusing). It is for tests, which close their twins; what
// one wrote no later one sees, and the twins are the image's in every answer.
func (i *Image) Reusing() *Image {
	out := *i
	out.proj = i.proj.Reusing()
	return &out
}

// fits says whether a twin of cfg can start from the image: nil if there is
// none.
func (i *Image) fits(cfg Config) error {
	switch {
	case i == nil:
		return nil
	case cfg.Blobs != nil:
		return fmt.Errorf("%w: an image carries no blobs", ErrConfig)
	case cfg.Clock.Mode() == clock.Wall:
		return fmt.Errorf("%w: an image is for a simulated clock", ErrConfig)
	}
	return nil
}

// projection is the image's projection, for a log that begins with the image's
// events: the ones it has applied. The log's events after them are still to be
// fed to it, and to the outbox and the events feed of cfg, which start empty.
// So the image's events must be ones they make nothing of: none that gives
// anyone a webhook or is about a delivery, and none within the feed's window.
//
// A log loaded from the image's own at a clock before the image's records
// fewer events than the image has, and is refused.
func (i *Image) projection(l *eventlog.Log, modules []projection.Module, cfg Config) (*projection.Projection, error) {
	n := len(i.events)
	recorded := l.Events()
	same := len(recorded) >= n
	if same {
		first, err := lines(recorded[:n])
		if err != nil {
			return nil, err
		}
		same = slices.EqualFunc(first, i.lines, bytes.Equal)
	}
	if !same {
		return nil, fmt.Errorf("%w: the log doesn't begin with the image's %d events (it has %d): a seed must begin with them, and the clock be no earlier than the image's",
			ErrConfig, n, len(recorded))
	}
	if cfg.Webhooks != nil && !webhook.Quiet(i.events) {
		return nil, fmt.Errorf("%w: an image carries no webhook deliveries, and its events may cause some", ErrConfig)
	}
	if cfg.Feed != nil && !feed.Outside(i.events, cfg.Clock.Now()) {
		return nil, fmt.Errorf("%w: an image carries no events feed, and its events are within the feed's window", ErrConfig)
	}
	return projection.FromImage(i.proj, modules...) //nolint:wrapcheck // New says it is the projection's
}

// lines are the events as the log saves them, by which two are the same event.
func lines(events []eventlog.Event) ([][]byte, error) {
	out := make([][]byte, len(events))
	for i, ev := range events {
		var err error
		if out[i], err = ev.MarshalJSON(); err != nil {
			return nil, fmt.Errorf("image: event %d: %w", ev.Seq, err)
		}
	}
	return out, nil
}
