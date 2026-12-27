package prtest

import (
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// IncrementalAndRebuildAgree is the key test: after every event of the story the database built
// tick by tick is identical to one rebuilt from the log. step is how far the clock moves for
// each event. By far the longest of them all, it has a package for each step.
func IncrementalAndRebuildAgree(t *testing.T, step time.Duration) {
	t.Helper()
	t.Run(step.String(), func(t *testing.T) {
		events, err := Story(step).Events()
		if err != nil {
			t.Fatal(err)
		}
		w := New(t)
		w.Replay(events, func(i int, ev eventlog.Event) {
			if got, want := w.Dump(), w.Rebuilt(); got != want {
				t.Fatalf("event %d (%s, step %v): incremental and rebuilt databases differ\nincremental:\n%s\nrebuilt:\n%s", i+1, ev.Type(), step, got, want)
			}
		})
		before := w.Dump()
		if err := w.Proj.Rebuild(w.Log.Events()); err != nil {
			t.Fatal(err)
		}
		if after := w.Dump(); after != before {
			t.Error("Rebuild in place changed the database")
		}
	})
}
