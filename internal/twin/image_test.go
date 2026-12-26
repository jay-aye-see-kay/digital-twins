package twin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/feed"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook/webhooktest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// baseNow is after the base world's last event, as the API's tests have it.
func baseNow() time.Time { return time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC) }

// stepTwin is a twin of cfg on a clock at now that steps a second a write.
func stepTwin(t *testing.T, now time.Time, cfg Config) *Twin {
	t.Helper()
	clk, err := clock.NewStep(now, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Clock, cfg.Rand = clk, rng.New(7)
	tw, err := New(cfg)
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

// state is all of a twin that a restart from its log keeps: the saved log,
// every row of the projection, and what Status says.
type state struct {
	log, rows string
	status    Status
}

func stateOf(t *testing.T, tw *Twin) state {
	t.Helper()
	var log bytes.Buffer
	if err := tw.Save(&log); err != nil {
		t.Fatal(err)
	}
	rows, err := tw.proj.Dump(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return state{log: log.String(), rows: rows, status: tw.Status()}
}

// alike fails unless two twins have the same state.
func alike(t *testing.T, what string, got, want *Twin) {
	t.Helper()
	g, w := stateOf(t, got), stateOf(t, want)
	if g.log != w.log {
		t.Errorf("%s: the saved logs differ:\n%s\nwant:\n%s", what, tail(g.log), tail(w.log))
	}
	if g.rows != w.rows {
		t.Errorf("%s: the projections differ (%d and %d bytes of rows)", what, len(g.rows), len(w.rows))
	}
	if gs, ws := statusLine(t, g.status), statusLine(t, w.status); gs != ws {
		t.Errorf("%s: status %s, want %s", what, gs, ws)
	}
}

func tail(log string) string {
	lines := strings.Split(strings.TrimSpace(log), "\n")
	return strings.Join(lines[max(0, len(lines)-4):], "\n")
}

func statusLine(t *testing.T, s Status) string {
	t.Helper()
	due := "none"
	if s.NextDue != nil {
		due = s.NextDue.Format(time.RFC3339)
	}
	return fmt.Sprintf("seq %d, clock %+v, %d pending, next due %s, %d dropped, broken %v, seed %d",
		s.Seq, s.Clock, s.Pending, due, s.Dropped, s.Broken, s.RandomSeed)
}

// writes are what each twin of a comparison is asked next, in order: events the
// clock stamps, one in the future, one that is refused, and the clock moved
// past the future one.
func writes(t *testing.T, tw *Twin) {
	t.Helper()
	before := tw.Status().Seq
	appendLines(t, tw, `{"actor":"zed","type":"user_created","payload":{"login":"zed"}}
{"actor":"alice","type":"pr_edited","payload":{"repo":"acme/api","number":3,"body":"Edited after the copy"}}
{"at":"2027-01-01T00:00:00Z","actor":"yan","type":"user_created","payload":{"login":"yan"}}`)
	if _, _, err := tw.Append(strings.NewReader(`{"actor":"zed","type":"user_created","payload":{"login":"zed"}}`)); err == nil {
		t.Fatal("a login taken was created again")
	}
	if _, _, err := tw.SetClock(time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	appendLines(t, tw, `{"actor":"yan","type":"org_created","payload":{"login":"yans"}}`)
	if got := tw.Status().Seq - before; got != 4 {
		t.Fatalf("the writes recorded %d events, want 4", got)
	}
}

// TestACopyIsAFreshLoad: a twin made from an image of the base world is the
// twin a fresh load makes, row for row, and stays so through the same writes:
// their saved logs are the same bytes. What one copy is asked, neither the twin
// the image is of nor another copy sees.
func TestACopyIsAFreshLoad(t *testing.T) {
	t.Parallel()
	seed := world.BaseJSONL()
	source := stepTwin(t, baseNow(), Config{Seed: bytes.NewReader(seed)})
	img, err := source.Image()
	if err != nil {
		t.Fatal(err)
	}
	fresh := stepTwin(t, baseNow(), Config{Seed: bytes.NewReader(seed)})
	copied := stepTwin(t, baseNow(), Config{From: img})
	alike(t, "as made", copied, fresh)
	if n := copied.Status().Seq; n < 100 {
		t.Fatalf("the base world has %d events", n)
	}
	// A copy's own image is the same world again.
	again, err := copied.Image()
	if err != nil {
		t.Fatal(err)
	}
	alike(t, "a copy of the copy", stepTwin(t, baseNow(), Config{From: again}), fresh)

	untouched := stateOf(t, source)
	writes(t, copied)
	writes(t, fresh)
	alike(t, "after the writes", copied, fresh)
	if got := stateOf(t, source); got.log != untouched.log || got.rows != untouched.rows {
		t.Error("the twin the image is of saw a copy's writes")
	}
	second := stepTwin(t, baseNow(), Config{From: img})
	if got := stateOf(t, second); got.log != untouched.log || got.rows != untouched.rows {
		t.Error("a second copy saw the first one's writes")
	}
	writes(t, second)
	alike(t, "a second copy, after the writes", second, fresh)
}

// TestAReusedCopyIsAFreshLoad: twins made one after another from a reusing image
// have one database, and each is the twin a fresh load makes, whatever the one
// before it did: the same writes, one that left it broken, and nothing.
func TestAReusedCopyIsAFreshLoad(t *testing.T) {
	t.Parallel()
	seed := world.BaseJSONL()
	img, err := stepTwin(t, baseNow(), Config{Seed: bytes.NewReader(seed)}).Image()
	if err != nil {
		t.Fatal(err)
	}
	img = img.Reusing()
	asMade := stepTwin(t, baseNow(), Config{Seed: bytes.NewReader(seed)})
	written := stepTwin(t, baseNow(), Config{Seed: bytes.NewReader(seed)})
	writes(t, written)
	uses := []func(*Twin){
		func(tw *Twin) {
			writes(t, tw)
			alike(t, "after the writes", tw, written)
		},
		func(tw *Twin) {
			writes(t, tw)
			// An event the projection isn't expecting breaks a tick, and one
			// whose repository isn't there breaks it half way.
			ev := tw.log.Events()[0]
			if err := tw.proj.Observe(ev); !errors.Is(err, projection.ErrOutOfOrder) {
				t.Errorf("an event again: %v", err)
			}
			ev.Seq, ev.Payload = tw.proj.Applied()+1, orgdomain.RepoArchived{Repo: "acme/nowhere"}
			if err := tw.proj.Observe(ev); !errors.Is(err, projection.ErrApply) {
				t.Errorf("an event of no repository: %v", err)
			}
			alike(t, "after a broken tick", tw, written)
		},
		func(*Twin) {},
	}
	reused := 0
	for i := range 2 * len(uses) {
		clk, err := clock.NewStep(baseNow(), time.Second)
		if err != nil {
			t.Fatal(err)
		}
		tw, err := New(Config{Clock: clk, Rand: rng.New(7), From: img})
		if err != nil {
			t.Fatal(err)
		}
		if tw.proj.Reused() {
			reused++
		}
		alike(t, fmt.Sprintf("twin %d as made", i+1), tw, asMade)
		uses[i%len(uses)](tw)
		if err := tw.Close(); err != nil {
			t.Error(err)
		}
	}
	// Only this test has the image, so only the bound could take one away.
	if reused != 2*len(uses)-1 {
		t.Errorf("%d twins had the database of the one before, want %d", reused, 2*len(uses)-1)
	}
}

// TestAnImageOfAUsedTwin: an image taken after writes, with an event still
// scheduled, starts the twin that the saved log does as a seed with the clock
// at the same time.
func TestAnImageOfAUsedTwin(t *testing.T) {
	t.Parallel()
	source := stepTwin(t, baseNow(), Config{Seed: bytes.NewReader(world.BaseJSONL())})
	appendLines(t, source, `{"actor":"zed","type":"user_created","payload":{"login":"zed"}}
{"at":"2026-12-25T00:00:00Z","actor":"wren","type":"user_created","payload":{"login":"wren"}}
{"at":"2027-01-01T00:00:00Z","actor":"yan","type":"user_created","payload":{"login":"yan"}}`)
	if _, _, err := source.SetClock(time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	img, err := source.Image()
	if err != nil {
		t.Fatal(err)
	}
	var saved bytes.Buffer
	if err := source.Save(&saved); err != nil {
		t.Fatal(err)
	}
	now := source.ReadClock().Now
	if s := source.Status(); s.Pending != 1 {
		t.Fatalf("%d events are scheduled, want 1", s.Pending)
	}
	fresh := stepTwin(t, now, Config{Seed: bytes.NewReader(saved.Bytes())})
	copied := stepTwin(t, now, Config{From: img})
	alike(t, "as made", copied, fresh)
	alike(t, "and the twin it is of", copied, source)
	for _, tw := range []*Twin{copied, fresh} {
		if _, _, err := tw.SetClock(time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
		appendLines(t, tw, `{"actor":"yan","type":"org_created","payload":{"login":"yans"}}`)
	}
	alike(t, "after the scheduled event and a write", copied, fresh)
}

// served is what a twin with webhooks and the events feed has beside its log
// and projection: every delivery, and every item of the feed.
func served(t *testing.T, tw *Twin) (deliveries []webhook.Delivery, items []feed.Item) {
	t.Helper()
	deliveries, err := tw.Webhooks()
	if err != nil {
		t.Fatal(err)
	}
	err = tw.Exclusive(func() error {
		var ok bool
		if items, ok = tw.Feed().Seen(); !ok {
			t.Fatal("the twin has no events feed")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return deliveries, items
}

// TestAnImageUnderASeed: a twin with webhooks and the events feed, made of a
// story's seed from an image of the base world the seed begins with, is the
// twin a load of the whole seed makes: the same log, rows, deliveries and feed,
// as made and after the same writes.
func TestAnImageUnderASeed(t *testing.T) {
	t.Parallel()
	img, err := stepTwin(t, baseNow(), Config{Seed: bytes.NewReader(world.BaseJSONL())}).Image()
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
	// Late enough for the story's events, of a year before, to be out of the
	// feed's window, and so the writes' alone in it.
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	cfg := func(from *Image) Config {
		return Config{
			Seed: bytes.NewReader(seed), From: from, Feed: rest.NewFeedItems(),
			Webhooks: webhooktest.Checked(t, rest.NewPayloads("http://twin.test")),
		}
	}
	fresh, copied := stepTwin(t, now, cfg(nil)), stepTwin(t, now, cfg(img))
	same := func(what string) (deliveries, items int) {
		t.Helper()
		alike(t, what, copied, fresh)
		gotD, gotI := served(t, copied)
		wantD, wantI := served(t, fresh)
		if !reflect.DeepEqual(gotD, wantD) {
			t.Errorf("%s: the deliveries differ (%d and %d)", what, len(gotD), len(wantD))
		}
		if !reflect.DeepEqual(gotI, wantI) {
			t.Errorf("%s: the feeds differ (%d and %d items)", what, len(gotI), len(wantI))
		}
		return len(wantD), len(wantI)
	}
	past, _ := same("as made")
	if past == 0 {
		t.Fatal("the story's own events caused no delivery")
	}
	if n := fresh.Status().Seq - int64(len(img.events)); n < 5 {
		t.Fatalf("the story has %d events past the base world's", n)
	}
	for _, tw := range []*Twin{copied, fresh} {
		appendLines(t, tw, `{"actor":"alice","type":"pr_edited","payload":{"repo":"acme/ledger","number":1,"body":"Edited after the copy"}}
{"actor":"bob","type":"repo_starred","payload":{"repo":"acme/ledger"}}`)
	}
	deliveries, items := same("after the writes")
	if deliveries == past || items == 0 {
		t.Fatalf("the writes caused %d deliveries and %d items of the feed", deliveries-past, items)
	}
}

type noItems struct{}

func (noItems) RenderItem(context.Context, webhook.World, feed.Entry) (feed.Rendered, bool, error) {
	return feed.Rendered{}, false, nil
}

// TestWhatAnImageRefuses: there is no image of a twin with state outside the
// log and the projection, and no twin from one whose log wouldn't begin with
// the image's events, or whose outbox or feed would have made something of
// them.
func TestWhatAnImageRefuses(t *testing.T) {
	t.Parallel()
	render := renderFunc(func(webhook.Payload) (json.RawMessage, string, error) { return json.RawMessage(`{}`), "", nil })
	store, err := blob.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	for name, cfg := range map[string]Config{
		"webhooks": {Webhooks: render}, "the events feed": {Feed: noItems{}}, "a blob store": {Blobs: store},
	} {
		cfg.Seed = strings.NewReader(seed)
		if _, err := stepTwin(t, start(), cfg).Image(); !errors.Is(err, ErrImage) {
			t.Errorf("an image of a twin with %s: %v", name, err)
		}
	}

	img, withHook := seedImages(t)
	other := strings.Replace(seed, `"alice-token"`, `"another-token"`, 1)
	shorter, _, _ := strings.Cut(seed, `{"at":"2026-01-01T00:00:03Z"`)
	for name, cfg := range map[string]Config{
		"a seed that begins otherwise":       {Clock: manualAt(t, start()), Seed: strings.NewReader(other)},
		"a seed that is shorter":             {Clock: manualAt(t, start()), Seed: strings.NewReader(shorter)},
		"a blob store":                       {Clock: manualAt(t, start()), Blobs: store},
		"a wall clock":                       {Clock: clock.NewWall()},
		"an earlier clock":                   {Clock: manualAt(t, start().Add(-59*time.Second))},
		"the feed, its events in its window": {Clock: manualAt(t, start()), Feed: noItems{}},
		"webhooks, and a webhook in it":      {Clock: manualAt(t, start().Add(time.Minute)), Webhooks: render, From: withHook},
	} {
		cfg.Rand = rng.New(7)
		if cfg.From == nil {
			cfg.From = img
		}
		if tw, err := New(cfg); !errors.Is(err, ErrConfig) {
			t.Errorf("a twin from an image with %s: %v", name, err)
			if err == nil {
				_ = tw.Close()
			}
		}
	}
}

// seedImages are an image of the seed, which has carol an hour after start,
// scheduled, and one of the seed and then a repository's webhook.
func seedImages(t *testing.T) (img, withHook *Image) {
	t.Helper()
	img, err := stepTwin(t, start(), Config{Seed: strings.NewReader(seed)}).Image()
	if err != nil {
		t.Fatal(err)
	}
	hooked := stepTwin(t, start(), Config{Seed: strings.NewReader(seed)})
	appendLines(t, hooked, `{"actor":"alice","type":"repository_webhook_created","payload":{"repo":"acme/api","webhook":{"url":"http://127.0.0.1:9/hook","content_type":"json"},"events":["push"]}}`)
	if withHook, err = hooked.Image(); err != nil {
		t.Fatal(err)
	}
	return img, withHook
}

func manualAt(t *testing.T, now time.Time) *clock.Clock {
	t.Helper()
	clk, err := clock.NewManual(now)
	if err != nil {
		t.Fatal(err)
	}
	return clk
}

// TestWhatAnImageAllows: a twin from an image is the twin a load makes with
// the image's own seed again, at a clock past a scheduled event, which is then
// recorded, and with an outbox and a feed that would have made nothing of its
// events.
func TestWhatAnImageAllows(t *testing.T) {
	t.Parallel()
	render := renderFunc(func(webhook.Payload) (json.RawMessage, string, error) { return json.RawMessage(`{}`), "", nil })
	img, withHook := seedImages(t)
	month := 31 * 24 * time.Hour
	for name, cfg := range map[string]Config{
		"its seed":                 {Clock: manualAt(t, start()), Seed: strings.NewReader(seed)},
		"a clock past an event":    {Clock: manualAt(t, start().Add(2*time.Hour))},
		"webhooks":                 {Clock: manualAt(t, start()), Webhooks: render},
		"the feed, a month later":  {Clock: manualAt(t, start().Add(month)), Feed: noItems{}},
		"a webhook, and no outbox": {Clock: manualAt(t, start().Add(time.Minute)), From: withHook},
	} {
		cfg.Rand = rng.New(7)
		if cfg.From == nil {
			cfg.From = img
		}
		copied, err := New(cfg)
		if err != nil {
			t.Errorf("a twin from an image with %s: %v", name, err)
			continue
		}
		var saved bytes.Buffer
		if err := copied.Save(&saved); err != nil {
			t.Fatal(err)
		}
		fresh, err := New(Config{Clock: manualAt(t, cfg.Clock.Now()), Rand: rng.New(7), Seed: &saved, Webhooks: cfg.Webhooks, Feed: cfg.Feed})
		if err != nil {
			t.Fatal(err)
		}
		alike(t, name, copied, fresh)
		for _, tw := range []*Twin{copied, fresh} {
			if err := tw.Close(); err != nil {
				t.Error(err)
			}
		}
	}
}
