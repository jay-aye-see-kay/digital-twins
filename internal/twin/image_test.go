package twin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/feed"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook/webhooktest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// baseNow is after the base world's last event, as the API's tests have it.
func baseNow() time.Time { return time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC) }

// everything is all that a twin with webhooks and the events feed answers from.
type everything struct {
	Rows       string
	Status     Status
	Deliveries []webhook.Delivery
	Items      []feed.Item
}

func everythingOf(t *testing.T, tw *Twin) (all everything) {
	t.Helper()
	all.Status = statusOf(t, tw)
	var err error
	if all.Deliveries, err = tw.Webhooks(); err != nil {
		t.Fatal(err)
	}
	if err = tw.Exclusive(func() error {
		all.Items, _ = tw.Feed().Seen()
		all.Rows, err = tw.state.Dump(context.Background())
		return err //nolint:wrapcheck // a test
	}); err != nil {
		t.Fatal(err)
	}
	return all
}

// TestAnImageGoesOnAsALoadDoes: a twin made of a seed that goes on from an image of the base
// world, or from its story's, is the one that a load of all of it makes, as made and after
// the same writes; and none sees another's.
func TestAnImageGoesOnAsALoadDoes(t *testing.T) {
	t.Parallel()
	img, err := world.Base().Image()
	if err != nil {
		t.Fatal(err)
	}
	w, err := world.AppReviewer("http://127.0.0.1:9/hook")
	if err != nil {
		t.Fatal(err)
	}
	seed, err := w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	// Late enough for the seed's events to be out of the feed's window, and so the writes'
	// alone in it.
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	with := func(from *Image, seed []byte) *Twin {
		return stepTwin(t, now, Config{Seed: bytes.NewReader(seed), From: from, Feed: rest.NewFeedItems(), Webhooks: webhooktest.Checked(t, rest.NewPayloads("http://twin.test"))})
	}
	after := seed[len(world.BaseJSONL()):]
	fresh, first, second := with(nil, seed), with(img, after), with(img, after)
	made := everythingOf(t, fresh)
	if len(made.Deliveries) == 0 {
		t.Fatal("the story's own events caused no delivery")
	}
	for _, tw := range []*Twin{first, second} {
		if got := everythingOf(t, tw); !reflect.DeepEqual(got, made) {
			t.Error("a twin of the image isn't the fresh load's")
		}
	}
	for _, tw := range []*Twin{fresh, first} {
		appendLines(t, tw, `{"actor":"alice","type":"pr_edited","payload":{"repo":"acme/ledger","number":1,"body":"Edited after the copy"}}
{"actor":"bob","type":"repo_starred","payload":{"repo":"acme/ledger"}}`)
	}
	want := everythingOf(t, fresh)
	if got := everythingOf(t, first); !reflect.DeepEqual(got, want) {
		t.Error("after the writes, a twin of the image isn't the fresh load's")
	}
	if len(want.Deliveries) <= len(made.Deliveries) || len(want.Items) == 0 {
		t.Errorf("the writes owe %d deliveries and make %d items", len(want.Deliveries)-len(made.Deliveries), len(want.Items))
	}
	if got := everythingOf(t, second); !reflect.DeepEqual(got, made) {
		t.Error("a second twin of the image saw the first one's writes")
	}
}

type noItems struct{}

func (noItems) RenderItem(context.Context, webhook.World, feed.Entry) (feed.Rendered, bool, error) {
	return feed.Rendered{}, false, nil
}

// TestWhatAnImageRefuses: a twin whose outbox or events feed would have something of the
// image's writes isn't made from it.
func TestWhatAnImageRefuses(t *testing.T) {
	t.Parallel()
	image := func(seed string) *Image {
		img, err := stepTwin(t, start(), Config{Seed: strings.NewReader(seed)}).Image()
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	plain, hooked := image(seed), image(seed+strings.Replace(hookedApp, "{", `{"at":"2026-01-01T00:00:05Z",`, 1))
	renders := renderFunc(func(webhook.Payload) (json.RawMessage, string, error) { return json.RawMessage(`{}`), "", nil })
	later := start().Add(feed.Window + time.Hour)
	for name, c := range map[string]struct {
		now  time.Time
		cfg  Config
		want error
	}{
		"nothing beside the state":  {start(), Config{From: hooked}, nil},
		"an outbox":                 {start(), Config{From: plain, Webhooks: renders}, nil},
		"an outbox, and a webhook":  {start(), Config{From: hooked, Webhooks: renders}, ErrConfig},
		"a feed, and a late write":  {start(), Config{From: plain, Feed: noItems{}}, ErrConfig},
		"a feed, and none for long": {later, Config{From: plain, Feed: noItems{}}, nil},
	} {
		clk, err := clock.NewManual(c.now)
		if err != nil {
			t.Fatal(err)
		}
		c.cfg.Clock, c.cfg.Rand = clk, rng.New(7)
		tw, err := New(c.cfg)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
		if err == nil {
			_ = tw.Close()
		}
	}
}
