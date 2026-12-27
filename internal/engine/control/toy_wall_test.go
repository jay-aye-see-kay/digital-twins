package control_test

import (
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// TestToyBatchOnAWallClock: a request that is several events is all of them, in one second,
// whichever of the readings of a wall clock the second turns at, and though something is
// scheduled for the new one: that comes after.
func TestToyBatchOnAWallClock(t *testing.T) {
	t.Parallel()
	for turn := 0; ; turn++ {
		readings, turned, asked := 0, false, false
		start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		clk := clock.NewWallFrom(func() time.Time {
			if asked {
				readings++
			}
			if turned = readings > turn; turned {
				return start.Add(time.Second)
			}
			return start
		})
		_, held, err := engine.New(engine.Config{Clock: clk, Rand: rng.New(7), Domains: newDoorbells, Modules: []projection.Module{doors{}}})
		if err != nil {
			t.Fatal(err)
		}
		draft := func(door string) eventlog.Draft {
			return eventlog.Draft{Actor: "owner", Payload: doorAdded{Door: door}}
		}
		later := draft("later")
		later.At = start.Add(time.Second)
		if _, err := held.Append(later); err != nil {
			t.Fatal(err)
		}
		asked = true
		events, _, err := held.AppendAll([]eventlog.Draft{draft("one"), draft("two"), draft("three")})
		if err != nil || len(events) != 3 || !events[0].At.Equal(events[2].At) || events[2].Seq != events[0].Seq+2 {
			t.Errorf("the second turns at reading %d: %d events, %v", turn+1, len(events), err)
		}
		if !turned {
			return
		}
	}
}
