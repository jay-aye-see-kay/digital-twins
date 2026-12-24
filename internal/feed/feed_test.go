package feed_test

import (
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/feed"
)

// TestOutside: events are outside a feed's window when every one is from more
// than thirty days before it was made, and an event at the window's start is in
// it.
func TestOutside(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	at := func(ago ...time.Duration) []eventlog.Event {
		out := make([]eventlog.Event, len(ago))
		for i, d := range ago {
			out[i] = eventlog.Event{Seq: int64(i + 1), At: now.Add(-d)}
		}
		return out
	}
	for name, tc := range map[string]struct {
		events []eventlog.Event
		want   bool
	}{
		"none":                   {nil, true},
		"a year and a month ago": {at(365*24*time.Hour, feed.Window+time.Second), true},
		"thirty days ago":        {at(365*24*time.Hour, feed.Window), false},
		"now":                    {at(feed.Window+time.Second, 0), false},
	} {
		if got := feed.Outside(tc.events, now); got != tc.want {
			t.Errorf("%s: outside %v, want %v", name, got, tc.want)
		}
	}
}
