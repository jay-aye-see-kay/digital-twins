package prproj_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/fidelity/lab"
)

// refsByRepo are every repository's refs, from the tables PushState reads.
func (w *twin) refsByRepo() map[string]map[string]string {
	w.t.Helper()
	rows, err := w.db().QueryContext(w.t.Context(), `SELECT r.full_name_key, 'refs/heads/' || b.name, b.tip_sha FROM git_branches b JOIN repos r ON r.id = b.repo_id
			WHERE b.name NOT LIKE 'gh-readonly-queue/%' -- a merge queue's own, which MovesRefs leaves out
		UNION ALL SELECT r.full_name_key, g.name, g.sha FROM git_refs g JOIN repos r ON r.id = g.repo_id`)
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]map[string]string{}
	for rows.Next() {
		var repo, ref, sha string
		if err := rows.Scan(&repo, &ref, &sha); err != nil {
			w.t.Fatal(err)
		}
		if out[repo] == nil {
			out[repo] = map[string]string{}
		}
		out[repo][ref] = sha
	}
	if err := rows.Err(); err != nil {
		w.t.Fatal(err)
	}
	return out
}

// observer sees each event once the projection has applied it, those the log makes
// itself one by one too.
type observer func(ev eventlog.Event)

// Observe implements eventlog.Observer.
func (o observer) Observe(ev eventlog.Event) error {
	o(ev)
	return nil
}

// TestMovesRefs holds prdomain.MovesRefs, on which the push webhook depends, to
// what happens: an event of any other type leaves every ref where it was, and
// one of these moves only refs of the repository it names.
func TestMovesRefs(t *testing.T) {
	t.Parallel()
	labWorld, err := lab.Tell()
	if err != nil {
		t.Fatal(err)
	}
	for name, source := range map[string]func() ([]eventlog.Event, error){"story": tellStory(time.Second).Events, "lab": labWorld.Events} {
		events, err := source()
		if err != nil {
			t.Fatal(err)
		}
		w := newTwin(t)
		was, moved := w.refsByRepo(), 0
		w.log.Subscribe(observer(func(ev eventlog.Event) {
			now := w.refsByRepo()
			for _, repo := range slices.Sorted(maps.Keys(now)) {
				if maps.Equal(was[repo], now[repo]) {
					continue
				}
				moved++
				if !prdomain.MovesRefs(ev.Payload) {
					t.Errorf("%s: event %d (%s) moved a ref of %s, and MovesRefs says it can't", name, ev.Seq, ev.Type(), repo)
				}
				if said := fmt.Sprintf("%+v", ev.Payload); !strings.Contains(strings.ToLower(said), repo) && !strings.Contains(strings.ToLower(said), repo[strings.Index(repo, "/")+1:]) {
					t.Errorf("%s: event %d (%s) moved a ref of %s, which it doesn't name", name, ev.Seq, ev.Type(), repo)
				}
			}
			was = now
		}))
		w.replay(events, nil)
		if moved == 0 {
			t.Errorf("%s: no event moved a ref", name)
		}
	}
}
