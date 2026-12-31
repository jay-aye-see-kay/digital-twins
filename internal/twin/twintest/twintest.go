// Package twintest is the twin as tests have it, which knows what it wrote, and the helpers
// for its write handlers (card 072): "this write made exactly these writes", and "this
// refused one made nothing and didn't move the clock" (docs/writes.md#writes).
package twintest

import (
	"io"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/blob/blobtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Twin is a twin that keeps what it writes.
type Twin struct {
	*twin.Twin

	wrote *controltest.Writes
}

// New is twin.New.
func New(cfg twin.Config) (*Twin, error) { return keeping(cfg, nil) }

// keeping is a twin that goes on from what before wrote.
func keeping(cfg twin.Config, before []write.Write) (*Twin, error) {
	t := &Twin{wrote: controltest.Wrote(before)}
	cfg.Around = t.wrote.Around
	var err error
	if t.Twin, err = twin.New(cfg); err != nil {
		return nil, err
	}
	return t, nil
}

// Tell does writes one after another, each now, as somebody who makes each in a request of its
// own. A test that wants one refused asks Do.
func (t *Twin) Tell(tb testing.TB, drafts ...write.Draft) []write.Write {
	tb.Helper()
	var all []write.Write
	for i, d := range drafts {
		done, _, err := t.Do(d)
		if err != nil {
			tb.Fatalf("write %d (%s by %s): %v", i+1, d.Payload.WriteType(), d.Actor, err)
		}
		all = append(all, done...)
	}
	return all
}

// WritesAfter are the writes with a number above seq.
func (t *Twin) WritesAfter(seq int64) []write.Write { return t.wrote.Between(seq, t.Status().Seq) }

// LeavesNothing is controltest.Writes.LeavesNothing.
func (tw *Twin) LeavesNothing(t *testing.T, nth int, request func() (status int, body string)) {
	t.Helper()
	tw.wrote.LeavesNothing(t, nth, func() string { t.Helper(); return tw.dump(t) }, request)
}

// Without expects a request to be a fault of the twin's, and to leave nothing, while the state has
// no such table, so that a query of it fails.
func (tw *Twin) Without(t *testing.T, table string, request func() (status int, body string)) {
	t.Helper()
	// A registry counts a request first, by itself.
	rows := func() string {
		return regexp.MustCompile(`(?m)^# requests .*\n(\d.*\n)*`).ReplaceAllString(tw.dump(t), "")
	}
	before := rows()
	tw.rename(t, table, "gone")
	status, body := request()
	tw.rename(t, "gone", table)
	if status != http.StatusInternalServerError || !strings.Contains(body, "the twin is at fault: ") || !strings.Contains(body, "no such table: "+table) {
		t.Errorf("without %s: %d %s", table, status, body)
	}
	if after := rows(); after != before {
		t.Errorf("without %s, something is left:\n%s", table, after)
	}
}

func (tw *Twin) rename(t *testing.T, table, to string) {
	t.Helper()
	if err := tw.Exclusive(func() error {
		return tw.UseUp(func(tx statedb.Tx) error {
			tx.ExecAll(`ALTER TABLE "` + table + `" RENAME TO "` + to + `"`)
			return nil
		})
	}); err != nil {
		t.Fatal(err)
	}
}

func (tw *Twin) dump(t *testing.T) string {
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
}

// Written is every write as a line, to compare.
func (t *Twin) Written() string { return controltest.Lines(t.WritesAfter(0)...) }

// Status is the twin's, which only fails for a fault of the twin's.
func (t *Twin) Status() twin.Status {
	s, err := t.Twin.Status()
	if err != nil {
		panic(err)
	}
	return s
}

// Wrote runs write and returns the writes it made, in order.
func Wrote(tb testing.TB, tw *Twin, write func()) []write.Write {
	tb.Helper()
	before := tw.Status().Seq
	write()
	return tw.WritesAfter(before)
}

// Want is a write that a request must make: its actor and payload. Its time
// is the clock's now, which WantWrites checks separately.
type Want struct {
	Actor   string
	Payload write.Payload
}

// WantWrites runs write and fails unless it made exactly want, in
// order, each stamped with the clock's now as it was when the write began.
// It returns the writes, for a test that goes on to read what they made.
func WantWrites(tb testing.TB, tw *Twin, write func(), want ...Want) []write.Write {
	tb.Helper()
	now := tw.Status().Clock.Now
	got := Wrote(tb, tw, write)
	if len(got) != len(want) {
		tb.Fatalf("it made %d writes, want %d: %v", len(got), len(want), describe(got))
	}
	for i, w := range got {
		if w.Actor != want[i].Actor || !reflect.DeepEqual(w.Payload, want[i].Payload) {
			tb.Errorf("write %d: %s by %q %+v, want %s by %q %+v", i+1, w.Type(), w.Actor, w.Payload,
				want[i].Payload.WriteType(), want[i].Actor, want[i].Payload)
		}
		if !w.At.Equal(now) {
			tb.Errorf("write %d (%s) is stamped %s, want the clock's now %s", i+1, w.Type(), w.At.Format(time.RFC3339), now.Format(time.RFC3339))
		}
	}
	return got
}

// WantNoWrite runs write and fails if it made a write or moved
// the clock: what a refused write must do.
func WantNoWrite(tb testing.TB, tw *Twin, write func()) {
	tb.Helper()
	before := tw.Status().Clock.Now
	if got := Wrote(tb, tw, write); len(got) > 0 {
		tb.Errorf("a refused write made %v", describe(got))
	}
	if after := tw.Status().Clock.Now; !after.Equal(before) {
		tb.Errorf("a refused write moved the clock from %s to %s", before.Format(time.RFC3339), after.Format(time.RFC3339))
	}
}

func describe(writes []write.Write) []string {
	out := make([]string, len(writes))
	for i, w := range writes {
		out[i] = string(w.Type()) + " by " + w.Actor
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
			return t.UseUp(func(tx statedb.Tx) error { return blob.Keep(tx, u.Ref()) })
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
	if err := t.Blobs().Source(func(db statedb.DB) error { n = blobtest.Count(db); return nil }); err != nil {
		tb.Fatal(err)
	}
	return n
}
