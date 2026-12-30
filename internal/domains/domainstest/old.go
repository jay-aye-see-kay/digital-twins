package domainstest

import (
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// Old is a State of all of the twin's modules, and beside it the domains as they were, in Go
// maps, which are told what it writes and decide nothing: for the domains' tests, whose
// questions of what is there are to the maps still. An area that puts one's answer in SQL has
// its tests ask that, and this goes with the last (tasks/ready/408-delete-the-log.md).
type Old struct {
	*State

	Org *orgdomain.Domain
	PR  *prdomain.Domain
	Pkg *pkgdomain.Domain

	told   int
	broken bool
}

// NewOld is one that has written the events, a story's, whose clock stands at the last.
func NewOld(tb testing.TB, blobs blob.Source, events []eventlog.Event) *Old {
	tb.Helper()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if len(events) > 0 {
		start = events[0].At
	}
	clk, err := clock.NewManual(start)
	if err != nil {
		tb.Fatal(err)
	}
	o := old(blobs)
	o.State = New(tb, clk, domains.Modules(blobs)...)
	o.Replay(events, nil)
	o.tell()
	return o
}

// OldDomains are the domains alone, which were told of the events.
func OldDomains(tb testing.TB, events []eventlog.Event) *Old {
	tb.Helper()
	o := old(blob.InlineOnly{})
	for _, ev := range events {
		o.apply(ev)
	}
	return o
}

func old(blobs blob.Source) *Old {
	o := &Old{Org: orgdomain.New()}
	o.PR = prdomain.New(o.Org).WithBlobs(blobs)
	o.Pkg = pkgdomain.New(o.Org, blobs).OnPublished(o.PR.Published)
	return o
}

// apply has the domain whose event it is have it.
func (o *Old) apply(ev eventlog.Event) {
	for _, d := range []eventlog.Domain{o.Org, o.PR, o.Pkg} {
		for _, p := range d.Payloads() {
			if p.EventType() == ev.Type() {
				d.Apply(ev)
			}
		}
	}
}

// tell has the old domains catch up. One that panics, of a write that nothing refused yet, is
// told no more.
func (o *Old) tell() {
	o.tb.Helper()
	defer func() {
		if thrown := recover(); thrown != nil {
			o.broken = true
			o.tb.Errorf("the old domains can't have a write that their checks would have refused: %v", thrown)
		}
	}()
	events := o.Events()
	for ; o.told < len(events) && !o.broken; o.told++ {
		o.apply(events[o.told])
	}
}

// Append is Tell.
func (o *Old) Append(d eventlog.Draft) (eventlog.Event, error) {
	o.tb.Helper()
	defer o.tell()
	return o.Tell(d)
}

// SetClock is the state's.
func (o *Old) SetClock(at time.Time) (engine.ClockState, error) {
	o.tb.Helper()
	defer o.tell()
	return o.State.SetClock(at) //nolint:wrapcheck // for the test to see
}

// AdvanceClock is the state's.
func (o *Old) AdvanceClock(by time.Duration) (engine.ClockState, error) {
	o.tb.Helper()
	defer o.tell()
	return o.State.AdvanceClock(by) //nolint:wrapcheck // for the test to see
}
