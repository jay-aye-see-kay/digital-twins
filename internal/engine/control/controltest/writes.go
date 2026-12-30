package controltest

import (
	"encoding/json"
	"fmt"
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
}

// Wrote is Writes that begins with some, of the image that its twin goes on from.
func Wrote(before []eventlog.Event) *Writes { return &Writes{all: slices.Clone(before)} }

// Around is the engine's Config.Around.
func (w *Writes) Around(_ projection.Tx, ev eventlog.Event) (after func() error, err error) {
	return func() error {
		w.mu.Lock()
		defer w.mu.Unlock()
		// A number is given again when the write that had it was rolled back.
		w.all = append(slices.DeleteFunc(w.all, func(was eventlog.Event) bool { return was.Seq >= ev.Seq }), ev)
		return nil
	}, nil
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
