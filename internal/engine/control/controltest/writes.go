package controltest

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Writes keeps what a twin wrote, what it made by itself too, for a test that asks what a
// request came to. Give its Around to the twin's engine.Config.
type Writes struct {
	mu  sync.Mutex
	all []eventlog.Event
	// failing is how many writes there are to the one that fails, 0 for none.
	failing int
}

// Wrote is Writes that begins with some, of the image that its twin goes on from.
func Wrote(before []eventlog.Event) *Writes { return &Writes{all: slices.Clone(before)} }

// Around is the engine's Config.Around.
func (w *Writes) Around(_ projection.Tx, ev eventlog.Event) (after func() error, err error) {
	return func() error {
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.failing > 0 {
			if w.failing--; w.failing == 0 {
				return errWrite
			}
		}
		// A number is given again when the write that had it was rolled back.
		w.all = append(slices.DeleteFunc(w.all, func(was eventlog.Event) bool { return was.Seq >= ev.Seq }), ev)
		return nil
	}, nil
}

var errWrite = errors.New("this write was to fail")

// LeavesNothing makes a request whose nth write fails, once all that the write changes is there,
// and wants the twin's own 500 and the twin as it was: everything is all that it has. Then the
// same request is taken.
func (w *Writes) LeavesNothing(t *testing.T, nth int, everything func() string, request func() (status int, body string)) {
	t.Helper()
	fail := func(nth int) (left int) {
		w.mu.Lock()
		defer w.mu.Unlock()
		left, w.failing = w.failing, nth
		return left
	}
	before := everything()
	fail(nth)
	status, body := request()
	if left := fail(0); left > 0 || status != http.StatusInternalServerError {
		t.Errorf("its write %d fails, with %d to go, and it is answered with %d %s", nth, left, status, body)
	}
	was, is := strings.Split(before, "\n"), strings.Split(everything(), "\n")
	left := slices.DeleteFunc(slices.Clone(is), func(line string) bool { return slices.Contains(was, line) })
	if !slices.Equal(is, was) {
		t.Errorf("its write %d fails, and it leaves %d lines for %d, with %q", nth, len(is), len(was), left)
	}
	if status, body := request(); status/100 != 2 || strings.Contains(body, `"errors"`) {
		t.Errorf("the same again: %d %s", status, body)
	}
}

// Between are the writes with a number above after, and up to the twin's last, which the ones
// that were rolled back are not.
func (w *Writes) Between(after, last int64) []eventlog.Event {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(w.all), func(ev eventlog.Event) bool { return ev.Seq <= after || ev.Seq > last })
}

// Lines are writes as text, one a line, to compare and to look into.
func Lines(writes ...eventlog.Event) string {
	var out strings.Builder
	for _, ev := range writes {
		payload, err := json.Marshal(ev.Payload)
		if err != nil {
			panic(err)
		}
		_, _ = fmt.Fprintf(&out, "%d %s %s %s %d %d %s\n", ev.Seq, ev.At.Format(time.RFC3339), ev.Actor, ev.Type(), ev.Installation, ev.Job, payload)
	}
	return out.String()
}

// Payload is what a write of a type says, given as JSON, for a test whose table has such.
func Payload(t *testing.T, modules []projection.Module, typ, text string) eventlog.Payload {
	t.Helper()
	for _, m := range modules {
		for _, p := range m.Payloads {
			if string(p.EventType()) != typ {
				continue
			}
			is := reflect.New(reflect.TypeOf(p))
			dec := json.NewDecoder(strings.NewReader(text))
			dec.DisallowUnknownFields()
			if err := dec.Decode(is.Interface()); err != nil {
				t.Fatalf("%s %s: %v", typ, text, err)
			}
			said, _ := reflect.TypeAssert[eventlog.Payload](is.Elem())
			return said
		}
	}
	t.Fatalf("no %s", typ)
	return nil
}
