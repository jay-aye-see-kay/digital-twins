package prproj_test

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/fidelity/lab"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj/prtest"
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

// commitsOf are every repository's commits, by its name and ID, and whether each was made over
// the Git Data API.
func (w *twin) commitsOf(repo string) (id int64, commits map[string]bool) {
	w.t.Helper()
	rows, err := w.db().QueryContext(w.t.Context(), `SELECT c.repo_id, c.sha, EXISTS (SELECT 1 FROM git_object_events o WHERE o.repo_id = c.repo_id AND o.sha = c.sha)
		FROM git_commits c JOIN repos r ON r.id = c.repo_id WHERE r.full_name_key = ?`, repo)
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	commits = map[string]bool{}
	for rows.Next() {
		var sha string
		var made bool
		if err := rows.Scan(&id, &sha, &made); err != nil {
			w.t.Fatal(err)
		}
		commits[sha] = made
	}
	if err := rows.Err(); err != nil {
		w.t.Fatal(err)
	}
	return id, commits
}

// samePush is whether two latest pushes are one.
func samePush(got, want prproj.LatestPush) bool {
	return got.Seq == want.Seq && got.Type == want.Type && got.Actor == want.Actor && reflect.DeepEqual(got.Together, want.Together) &&
		maps.Equal(got.Was.Refs, want.Was.Refs) && got.Was.Seq == want.Was.Seq && got.Now.Seq == want.Now.Seq && maps.Equal(got.Now.Refs, want.Now.Refs) &&
		got.Was.Default() == want.Was.Default()
}

// latestPushCheck follows the refs of every repository, and what last moved them.
type latestPushCheck struct {
	t      *testing.T
	name   string
	w      *twin
	reader *prproj.Reader
	states map[string]prproj.PushState
	latest map[string]prproj.LatestPush
	moved  int
	// had are the commits each repository had after the last event.
	had map[string]map[string]bool
}

func (c *latestPushCheck) after(ev eventlog.Event) error {
	for repo := range c.w.refsByRepo() {
		was := c.states[repo]
		now, err := c.reader.PushState(c.t.Context(), repo)
		if err != nil {
			return err //nolint:wrapcheck // fails the test
		}
		c.states[repo] = now
		id, commits := c.w.commitsOf(repo)
		for sha := range commits {
			wantMade, wantHad := c.had[repo][sha]
			if had, made, err := c.reader.HadCommit(c.t.Context(), id, sha, ev.Seq-1); err != nil || had != wantHad || made != wantMade {
				c.t.Errorf("%s: before event %d (%s) %s had %s: %v, made %v, %v; want %v, %v", c.name, ev.Seq, ev.Type(), repo, sha, had, made, err, wantHad, wantMade)
			}
		}
		c.had[repo] = commits
		if !maps.Equal(was.Refs, now.Refs) {
			was.Seq = ev.Seq - 1 // whenever it was last looked at
			c.latest[repo] = prproj.LatestPush{Seq: ev.Seq, Type: ev.Type(), Actor: ev.Actor, Together: prdomain.WrittenTogether(ev.Payload), Was: was, Now: now}
			c.moved++
		}
		got, ok, err := c.reader.LatestPush(c.t.Context(), repo)
		if err != nil {
			return err //nolint:wrapcheck // fails the test
		}
		if want := c.latest[repo]; !ok || !samePush(got, want) {
			c.t.Errorf("%s: after event %d (%s) the latest push of %s is %+v, want %+v", c.name, ev.Seq, ev.Type(), repo, got, want)
		}
	}
	return nil
}

// TestLatestPush holds LatestPush to PushState: after every event that moves a
// ref, it is that event, and its states are those before the event and after, and
// so it stays until the next.
func TestLatestPush(t *testing.T) {
	t.Parallel()
	labWorld, err := lab.Tell()
	if err != nil {
		t.Fatal(err)
	}
	for name, source := range map[string]func() ([]eventlog.Event, error){"story": prtest.Story(time.Second).Events, "lab": labWorld.Events} {
		events, err := source()
		if err != nil {
			t.Fatal(err)
		}
		w := newTwin(t)
		c := &latestPushCheck{t: t, name: name, w: w, reader: prproj.NewReader(w.proj, nil), states: map[string]prproj.PushState{}, latest: map[string]prproj.LatestPush{}, had: map[string]map[string]bool{}}
		w.log.Subscribe(observer(func(ev eventlog.Event) {
			if err := w.proj.Pinned(ev.At, func() error { return c.after(ev) }); err != nil {
				t.Error(err)
			}
		}))
		w.replay(events, nil)
		if c.moved == 0 {
			t.Errorf("%s: no event moved a ref", name)
		}
	}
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
	for name, source := range map[string]func() ([]eventlog.Event, error){"story": prtest.Story(time.Second).Events, "lab": labWorld.Events} {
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
