package prproj_test

import (
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/fidelity/lab"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/consistproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/faultproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// narrowed are the tables that the systems which skip something write.
func narrowed() []string {
	return []string{
		"pulls", "issues", "repos", "effective_rules", "branch_layers", "ref_moves", "latest_pushes", "touched_refs", "pull_commits", "pull_files", "pull_moves",
	}
}

// besideEverywhere has a second projection follow the twin's log, whose systems skip
// nothing, and compares what they write after every event. compare compares all there is.
func (w *twin) besideEverywhere(what string) (compare func()) {
	w.t.Helper()
	all, err := projection.New(orgproj.New(), consistproj.New(), prproj.Everywhere(), faultproj.New())
	if err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(func() {
		if err := all.Close(); err != nil {
			w.t.Error(err)
		}
	})
	if err := all.Rebuild(w.log.Events()); err != nil {
		w.t.Fatal(err)
	}
	w.log.Subscribe(all)
	w.log.Subscribe(observer(func(ev eventlog.Event) {
		if got, want := w.dumped(w.proj, narrowed()...), w.dumped(all, narrowed()...); got != want {
			w.t.Fatalf("%s: event %d (%s): what the systems skipped has changed:\n%s", what, ev.Seq, ev.Type(), firstDifference(got, want))
		}
	}))
	return func() {
		w.t.Helper()
		if got, want := w.dumped(w.proj), w.dumped(all); got != want {
			w.t.Fatalf("%s: what the systems skipped has changed:\n%s", what, firstDifference(got, want))
		}
	}
}

func (w *twin) dumped(p *projection.Projection, tables ...string) string {
	w.t.Helper()
	s, err := p.Dump(w.t.Context(), tables...)
	if err != nil {
		w.t.Fatal(err)
	}
	return s
}

func firstDifference(got, want string) string {
	a, b := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			return "is   " + a[i] + "\nwant " + b[i]
		}
	}
	return "one has more rows"
}

// TestNarrowSystemsMissNothing: a system that looks only where an event can have changed
// something (scope.go) leaves the database that one looking everywhere leaves, after each
// event of the stories, which have every type, and of random worlds.
func TestNarrowSystemsMissNothing(t *testing.T) {
	t.Parallel()
	labWorld, err := lab.Tell()
	if err != nil {
		t.Fatal(err)
	}
	for name, source := range map[string]func() ([]eventlog.Event, error){
		"story": tellStory(time.Second).Events, "same second": tellStory(0).Events, "lab": labWorld.Events, "base": world.Base().Events,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			events, err := source()
			if err != nil {
				t.Fatal(err)
			}
			w := newTwin(t)
			compare := w.besideEverywhere(name)
			w.replay(events, nil)
			compare()
		})
	}
	t.Run("random", func(t *testing.T) {
		t.Parallel()
		for seed := range uint64(12) {
			s := newSoup(t, 100+seed)
			compare := s.besideEverywhere("random")
			for range 120 {
				s.step()
			}
			compare()
		}
	})
}
