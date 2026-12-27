package prproj_test

import (
	"bytes"
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/consistdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/fidelity/lab"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/consistproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/faultproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj/prtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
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
// event of the stories, which have every type, and of random worlds. The merge queues'
// tests ask it of theirs.
func TestNarrowSystemsMissNothing(t *testing.T) {
	t.Parallel()
	labWorld, err := lab.Tell()
	if err != nil {
		t.Fatal(err)
	}
	for name, source := range map[string]func() ([]eventlog.Event, error){
		"story": prtest.Story(time.Second).Events, "same second": prtest.Story(0).Events, "lab": labWorld.Events, "base": world.Base().Events,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if testing.Short() && name != "story" {
				t.Skip("check compares the story, which has every event type, and random worlds")
			}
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
		made := map[eventlog.Type]int{}
		worlds := uint64(12)
		if testing.Short() {
			worlds = 6
		}
		for seed := range worlds {
			s := newSoup(t, 100+seed)
			compare := s.besideEverywhere("random")
			for range 120 {
				s.step()
			}
			compare()
			for typ, n := range s.made {
				made[typ] += n
			}
		}
		for _, typ := range []eventlog.Type{prdomain.TypePRMerged, prdomain.TypeStatusPosted, prdomain.TypeReviewSubmitted, prdomain.TypePREdited} {
			if made[typ] == 0 {
				t.Errorf("no random world had a %s, of %v", typ, made)
			}
		}
	})
}

// TestNarrowGateUnderAPush: two things that change a gate and that random worlds hardly
// reach: a report on the head that a pull request still shows while a push is on its way,
// and a base that takes a pull request's unsigned commits in.
func TestNarrowGateUnderAPush(t *testing.T) {
	t.Parallel()
	w := gateStory()
	api := w.Repo("acme/api").By("alice")
	api.Protect("main", prdomain.ProtectionRule{Signatures: true, Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "test"}}}})
	shown := api.RefSHA("feature")
	w.Do(orgdomain.HarnessActor, consistdomain.ConsistencySet{PushVisibilityDelay: new(60)})
	api.Branch("feature").By("bob").Push(story.Commit("Later").File("a.txt", "b\n"))
	api.Status(shown, "test").Success()
	w.Do(orgdomain.HarnessActor, consistdomain.ConsistencySet{PushVisibilityDelay: new(0)})
	w.Wait(time.Hour)
	api.MoveRef("refs/heads/main", "feature", false)
	tw := newTwin(t)
	compare := tw.besideEverywhere("gate")
	events := mustEvents(t, w)
	was := map[string]bool{}
	tw.replay(events, func(int, eventlog.Event) {
		for _, x := range tw.strings(`SELECT coalesce(before_checks_gate, '-') || ' ' || signatures FROM pulls WHERE number = 1`) {
			was[x] = true
		}
	})
	compare()
	for _, want := range []string{"blocked unsigned", "- unsigned", "- "} {
		if !was[want] {
			t.Errorf("the gate never was %q, but %v", want, was)
		}
	}
}

// TestSizeOfWhatGitPushes: a file that git brings with a ref, on a new branch or on one
// that moves, counts in its repository's size at once.
func TestSizeOfWhatGitPushes(t *testing.T) {
	t.Parallel()
	w, api, _ := askedWorld(prdomain.ProtectionRule{})
	by := gitmodel.Signature{Name: "Bob", Email: "bob@example.com", When: w.Now()}
	pushed := func(kb int, parent string) (sha string, objects []prdomain.PushedObject) {
		blob := gitmodel.NewObject("blob", bytes.Repeat([]byte("x"), kb<<10))
		id, err := hex.DecodeString(blob.SHA)
		if err != nil {
			t.Fatal(err)
		}
		tree := gitmodel.NewObject("tree", append([]byte("100644 big.txt\x00"), id...))
		c := gitmodel.NewObject("commit", gitmodel.CommitObject{Tree: tree.SHA, Parents: []string{parent}, Author: by, Committer: by, Message: "Big\n"}.Encode())
		return c.SHA, []prdomain.PushedObject{prdomain.NewPushedObject(blob), prdomain.NewPushedObject(tree), prdomain.NewPushedObject(c)}
	}
	first, objects := pushed(10, api.RefSHA("main"))
	w.Do("bob", prdomain.RefCreated{Repo: "acme/api", Ref: gitmodel.HeadsPrefix + "big", SHA: first, Objects: objects})
	second, objects := pushed(20, first)
	w.Do("bob", prdomain.RefUpdated{Repo: "acme/api", Ref: gitmodel.HeadsPrefix + "big", SHA: second, Objects: objects})
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	tw := newTwin(t)
	compare := tw.besideEverywhere("git's pushes")
	sizes := map[eventlog.Type]int{}
	tw.replay(events, func(_ int, ev eventlog.Event) {
		var size int
		if err := tw.db().QueryRowContext(t.Context(), `SELECT COALESCE(MAX(size), 0) FROM repos WHERE full_name_key = 'acme/api'`).Scan(&size); err != nil {
			t.Fatal(err)
		}
		sizes[ev.Type()] = size
	})
	compare()
	if made, moved := sizes[prdomain.TypeRefCreated], sizes[prdomain.TypeRefUpdated]; made < 10 || moved < made+20 {
		t.Errorf("%d KB with the branch, and %d once it moved", made, moved)
	}
}
