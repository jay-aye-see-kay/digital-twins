// Package npmtest has npm's modules on the engine, for the tests of each.
package npmtest

import (
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/countdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// Start is when a World begins.
func Start() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

// World is npm with nobody in it yet.
type World struct {
	*engine.Shell

	State *projection.Projection
	held  engine.Held
}

// New is one whose clock stands still at Start.
func New(t *testing.T) *World {
	t.Helper()
	clk, err := clock.NewManual(Start())
	if err != nil {
		t.Fatal(err)
	}
	w := &World{}
	if w.State, err = projection.New(orgdomain.New(), pkgdomain.New(pkgdomain.NewTarballs(blob.InlineOnly{})), countdomain.New()); err != nil {
		t.Fatal(err)
	}
	if w.Shell, w.held, err = engine.New(engine.Config{Clock: clk, Rand: rng.New(1), State: w.State}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	return w
}

// Tell has somebody do something now.
func (w *World) Tell(actor string, p eventlog.Payload) error {
	_, _, err := w.Do(eventlog.Draft{Actor: actor, Payload: p})
	return err //nolint:wrapcheck // for the test to see
}

// Judge is what Tell would say, and does nothing.
func (w *World) Judge(actor string, p eventlog.Payload) error {
	return w.Exclusive(func() error { return w.held.Judge(eventlog.Draft{Actor: actor, Payload: p}) }) //nolint:wrapcheck // for the test to see
}

// PackageMade has a package be there, whoever made it, for a test of who has access to it.
func (w *World) PackageMade(t *testing.T, id int64, name string) {
	t.Helper()
	if err := w.State.Atomically(func(tx projection.Tx) error {
		tx.Exec(`INSERT INTO packages (id, name, scope, access, created_at, modified_at, rev, changes, changed) VALUES (?, ?, '', 'public', '', '', '', 1, 1)`, id, name)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
