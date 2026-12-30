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
func (w *Writes) Around(tx projection.Tx, ev eventlog.Event) (after func() error, err error) {
	return func() error {
		tx.OnCommit(func() {
			w.mu.Lock()
			defer w.mu.Unlock()
			w.all = append(w.all, ev)
		})
		return nil
	}, nil
}

// After are the writes with a number above seq.
func (w *Writes) After(seq int64) []eventlog.Event {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(w.all), func(ev eventlog.Event) bool { return ev.Seq <= seq })
}
