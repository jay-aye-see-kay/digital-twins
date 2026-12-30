package controltest

import (
	"slices"
	"sync"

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
