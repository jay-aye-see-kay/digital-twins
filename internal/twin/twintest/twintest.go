// Package twintest is the twin as tests have it, which knows what it wrote, and the helpers
// for its write handlers (card 072): "this write appended exactly these events", and "this
// refused write appended nothing and didn't move the clock" (docs/event-log.md#writes).
package twintest

import (
	"io"
	"reflect"
	"testing"
	"time"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/blob/blobtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
)

// Twin is a twin that keeps what it writes.
type Twin struct {
	*twin.Twin

	wrote *controltest.Writes
}

// New is twin.New.
func New(cfg twin.Config) (*Twin, error) { return keeping(cfg, nil) }

// keeping is a twin that goes on from what before wrote.
func keeping(cfg twin.Config, before []eventlog.Event) (*Twin, error) {
	t := &Twin{wrote: controltest.Wrote(before)}
	cfg.Around = t.wrote.Around
	var err error
	if t.Twin, err = twin.New(cfg); err != nil {
		return nil, err //nolint:wrapcheck // it is twin.New
	}
	return t, nil
}

// Tell does writes one after another, each now, as somebody who makes each in a request of its
// own. A test that wants one refused asks Do.
func (t *Twin) Tell(tb testing.TB, drafts ...eventlog.Draft) []eventlog.Event {
	tb.Helper()
	var all []eventlog.Event
	for i, d := range drafts {
		done, _, err := t.Do(d)
		if err != nil {
			tb.Fatalf("write %d (%s by %s): %v", i+1, d.Payload.EventType(), d.Actor, err)
		}
		all = append(all, done...)
	}
	return all
}

// EventsAfter are the writes with a number above seq.
func (t *Twin) EventsAfter(seq int64) []eventlog.Event { return t.wrote.Between(seq, t.Status().Seq) }

// LeavesNothing is controltest.Writes.LeavesNothing.
func (tw *Twin) LeavesNothing(t *testing.T, nth int, request func() (status int, body string)) {
	t.Helper()
	tw.wrote.LeavesNothing(t, nth, func() string {
		t.Helper()
		img, err := tw.Image()
		if err != nil {
			t.Fatal(err)
		}
		state, err := engine.NewState(img, domains.Modules()...)
		if err != nil {
			t.Fatal(err)
		}
		defer state.Close() //nolint:errcheck // a test's
		all, err := state.Dump(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return all
	}, request)
}

// Written is every write as a line, to compare.
func (t *Twin) Written() string { return controltest.Lines(t.EventsAfter(0)...) }

// Status is the twin's, which only fails for a fault of the twin's.
func (t *Twin) Status() twin.Status {
	s, err := t.Twin.Status()
	if err != nil {
		panic(err)
	}
	return s
}

// Appended runs write and returns the events it appended, in order.
func Appended(tb testing.TB, tw *Twin, write func()) []eventlog.Event {
	tb.Helper()
	before := tw.Status().Seq
	write()
	return tw.EventsAfter(before)
}

// Want is an event a write must append: its actor and payload. Its time is
// the clock's now, which WantAppended checks separately.
type Want struct {
	Actor   string
	Payload eventlog.Payload
}

// WantAppended runs write and fails unless it appended exactly want, in
// order, each stamped with the clock's now as it was when the write began.
// It returns the events, for a test that goes on to read what they made.
func WantAppended(tb testing.TB, tw *Twin, write func(), want ...Want) []eventlog.Event {
	tb.Helper()
	now := tw.Status().Clock.Now
	got := Appended(tb, tw, write)
	if len(got) != len(want) {
		tb.Fatalf("the write appended %d events, want %d: %v", len(got), len(want), describe(got))
	}
	for i, ev := range got {
		if ev.Actor != want[i].Actor || !reflect.DeepEqual(ev.Payload, want[i].Payload) {
			tb.Errorf("event %d: %s by %q %+v, want %s by %q %+v", i+1, ev.Type(), ev.Actor, ev.Payload,
				want[i].Payload.EventType(), want[i].Actor, want[i].Payload)
		}
		if !ev.At.Equal(now) {
			tb.Errorf("event %d (%s) is stamped %s, want the clock's now %s", i+1, ev.Type(), ev.At.Format(time.RFC3339), now.Format(time.RFC3339))
		}
	}
	return got
}

// WantNothingAppended runs write and fails if it appended an event or moved
// the clock: what a refused write must do.
func WantNothingAppended(tb testing.TB, tw *Twin, write func()) {
	tb.Helper()
	before := tw.Status().Clock.Now
	if got := Appended(tb, tw, write); len(got) > 0 {
		tb.Errorf("a refused write appended %v", describe(got))
	}
	if after := tw.Status().Clock.Now; !after.Equal(before) {
		tb.Errorf("a refused write moved the clock from %s to %s", before.Format(time.RFC3339), after.Format(time.RFC3339))
	}
}

func describe(evs []eventlog.Event) []string {
	out := make([]string, len(evs))
	for i, ev := range evs {
		out[i] = string(ev.Type()) + " by " + ev.Actor
	}
	return out
}

// Store has the twin have a blob that no write names.
func (t *Twin) Store(tb testing.TB, data io.Reader) digest.Digest {
	tb.Helper()
	u, err := t.Blobs().Upload()
	if err != nil {
		tb.Fatal(err)
	}
	if _, err = io.Copy(u, data); err == nil {
		err = u.Flush()
	}
	if err == nil {
		err = t.Exclusive(func() error {
			return t.UseUp(func(tx projection.Tx) error { return blob.Keep(tx, u.Ref()) })
		})
	}
	if err != nil {
		tb.Fatal(err)
	}
	return u.Ref().Digest
}

// Stored is how many blobs the twin has, whole or not.
func (t *Twin) Stored(tb testing.TB) (n int) {
	tb.Helper()
	if err := t.Blobs().Source(func(db projection.DB) error { n = blobtest.Count(db); return nil }); err != nil {
		tb.Fatal(err)
	}
	return n
}
