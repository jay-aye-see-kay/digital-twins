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

	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Writes keeps what a twin wrote, what it made by itself too, for a test that asks what a
// request came to. Give its Around to the twin's engine.Config.
type Writes struct {
	mu  sync.Mutex
	all []write.Write
}

// Wrote is Writes that begins with some, of the image that its twin goes on from.
func Wrote(before []write.Write) *Writes { return &Writes{all: slices.Clone(before)} }

// Around is the engine's Config.Around.
func (w *Writes) Around(_ statedb.Tx, wr write.Write) (after func() error, err error) {
	return func() error {
		w.mu.Lock()
		defer w.mu.Unlock()
		// A number is given again when the write that had it was rolled back.
		w.all = append(slices.DeleteFunc(w.all, func(was write.Write) bool { return was.Seq >= wr.Seq }), wr)
		return nil
	}, nil
}

// Between are the writes with a number above after, and up to the twin's last, which the ones
// that were rolled back are not.
func (w *Writes) Between(after, last int64) []write.Write {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(w.all), func(wr write.Write) bool { return wr.Seq <= after || wr.Seq > last })
}

// Lines are writes as text, one a line, to compare and to look into.
func Lines(writes ...write.Write) string {
	var out strings.Builder
	for _, w := range writes {
		payload, err := json.Marshal(w.Payload)
		if err != nil {
			panic(err)
		}
		_, _ = fmt.Fprintf(&out, "%d %s %s %s %d %d %s\n", w.Seq, w.At.Format(time.RFC3339), w.Actor, w.Type(), w.Installation, w.Job, payload)
	}
	return out.String()
}

// Payload is what a write of a type says, given as JSON, for a test whose table has such.
func Payload(t *testing.T, modules []statedb.Module, typ, text string) write.Payload {
	t.Helper()
	for _, m := range modules {
		for _, p := range m.Payloads {
			if string(p.WriteType()) != typ {
				continue
			}
			is := reflect.New(reflect.TypeOf(p))
			dec := json.NewDecoder(strings.NewReader(text))
			dec.DisallowUnknownFields()
			if err := dec.Decode(is.Interface()); err != nil {
				t.Fatalf("%s %s: %v", typ, text, err)
			}
			said, _ := reflect.TypeAssert[write.Payload](is.Elem())
			return said
		}
	}
	t.Fatalf("no %s", typ)
	return nil
}
