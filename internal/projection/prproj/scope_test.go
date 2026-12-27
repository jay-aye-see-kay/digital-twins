package prproj_test

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/consistdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/typetable"
	"github.com/jay-aye-see-kay/digital-twins/internal/fidelity/lab"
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
	return w.beside(what, prproj.Everywhere())
}

func (w *twin) beside(what string, everywhere projection.Module) (compare func()) {
	w.t.Helper()
	all, err := projection.New(orgproj.New(), consistproj.New(), everywhere, faultproj.New())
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
		tables := w.strings(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
		if got, want := w.dumped(w.proj, tables...), w.dumped(all, tables...); got != want {
			w.t.Fatalf("%s: what the systems skipped has changed:\n%s", what, firstDifference(got, want))
		}
	}
}

func (w *twin) dumped(p *projection.Projection, tables ...string) string {
	w.t.Helper()
	return dumped(w.t, p, tables...)
}

func dumped(t *testing.T, p *projection.Projection, tables ...string) string {
	t.Helper()
	s, err := p.Dump(t.Context(), tables...)
	if err != nil {
		t.Fatal(err)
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

// quiet are the cells of the event type table that say no although their events change
// something that the systems read, and why none of them changes what the systems write. They
// are what a wrong no would look like: each other no is of events that touch nothing there.
func quiet() map[prproj.Cell]string {
	const (
		nobodys = "the branch is no open pull request's base: a base that goes closes or moves its pull requests"
		pending = "a pending review's threads hold nothing until it is submitted"
		all     = "what is said of it goes with it"
		bare    = "nobody can have made a rule, a ruleset or a pull request in a new repository"
		nobody  = "somebody new may write nowhere"
		planned = "what a repository has of rules, its plan has: a change that would take them away is refused"
	)
	return map[prproj.Cell]string{
		{Type: prdomain.TypeCommitReverted, Column: "gate"}:          nobodys,
		{Type: prdomain.TypeRefCreated, Column: "gate"}:              nobodys,
		{Type: prdomain.TypeRefDeleted, Column: "gate"}:              nobodys,
		{Type: prdomain.TypePRClosed, Column: "gate"}:                "a closed pull request keeps its gate",
		{Type: prdomain.TypeReviewStarted, Column: "gate"}:           pending,
		{Type: prdomain.TypeReviewCommentDrafted, Column: "gate"}:    pending,
		{Type: prdomain.TypeReviewDeleted, Column: "gate"}:           pending,
		{Type: orgdomain.TypeRepoDeleted, Column: "gate"}:            all,
		{Type: orgdomain.TypeRepoDeleted, Column: "rules"}:           all,
		{Type: orgdomain.TypeRepoDeleted, Column: "size"}:            "each repository of a network has its own files",
		{Type: prdomain.TypeFileDeleted, Column: "size"}:             "it makes no version of a file, and those there were stay",
		{Type: orgdomain.TypeRepoCreated, Column: "rules"}:           bare,
		{Type: orgdomain.TypeRepoForked, Column: "rules"}:            bare,
		{Type: orgdomain.TypeRepoGenerated, Column: "rules"}:         bare,
		{Type: orgdomain.TypeUserCreated, Column: "rules"}:           nobody,
		{Type: orgdomain.TypeOrgCreated, Column: "rules"}:            nobody,
		{Type: orgdomain.TypeAppRegistered, Column: "rules"}:         nobody,
		{Type: orgdomain.TypeOrgPlanSet, Column: "rules"}:            planned,
		{Type: orgdomain.TypeRepoVisibilityChanged, Column: "rules"}: planned,
	}
}

// TestNarrowSystemsMissNothing: a system that looks only where an event can have changed
// something (scope.go) leaves the database that one looking everywhere leaves, after each
// event of the stories, which have every type, and of random worlds. The merge queues'
// tests ask it of theirs.
//
// That finds a cell of the event type table that wrongly says no only where a story shows it.
// So each cell must have been seen: one that says yes, by an event after which its systems
// changed something, and one that says no, by events that touched nothing its systems read
// (watch_test.go says what that is), or by its reason in quiet.
func TestNarrowSystemsMissNothing(t *testing.T) { //nolint:tparallel // each subtest needs what those before it saw
	t.Parallel()
	seen, told := prproj.NewSeen(), map[string][]eventlog.Event{}
	complete := t.Run("worlds", func(t *testing.T) { narrowInWorlds(t, seen, told) }) && told["random"] != nil && len(told) == len(tellingStories())+len(everyType())+1
	if !complete || testing.Short() {
		return // a failure, or some were left out: by -run, or for verify
	}
	t.Run("every cell is seen", func(t *testing.T) { everyCellIsSeen(t, seen) })
	t.Run("a cell turned to no is found", func(t *testing.T) { turnedCellsAreFound(t, seen, told) })
}

// everyType are the stories that have every event type of the pull requests' between them,
// and as much else as there is.
func everyType() map[string]func() ([]eventlog.Event, error) {
	out := map[string]func() ([]eventlog.Event, error){"story": prtest.Story(time.Second).Events}
	if testing.Short() { // check compares the story, the telling ones and random worlds
		return out
	}
	out["same second"] = prtest.Story(0).Events
	out["base"] = world.Base().Events
	out["lab"] = func() ([]eventlog.Event, error) {
		w, err := lab.Tell()
		if err != nil {
			return nil, err //nolint:wrapcheck // a test
		}
		return w.Events()
	}
	return out
}

func narrowInWorlds(t *testing.T, seen *prproj.Seen, told map[string][]eventlog.Event) {
	t.Helper()
	worlds := everyType()
	for name, tell := range tellingStories() {
		worlds[name] = tell().Events
	}
	for _, name := range slices.Sorted(maps.Keys(worlds)) {
		t.Run(name, func(t *testing.T) {
			events, err := worlds[name]()
			if err != nil {
				t.Fatal(err)
			}
			w := newTwin(t)
			compare := w.beside(name, prproj.EverywhereSeen(seen, name))
			w.replay(events, nil)
			compare()
			told[name] = events
		})
	}
	t.Run("random", func(t *testing.T) {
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
		told["random"] = []eventlog.Event{}
	})
}

func everyCellIsSeen(t *testing.T, seen *prproj.Seen) {
	t.Helper()
	table, reasons := typetable.Must(), quiet()
	here := map[eventlog.Type]bool{} // the types whose events reach the tables that the systems read
	for _, m := range []projection.Module{orgproj.New(), consistproj.New(), prproj.New(), faultproj.New()} {
		for _, typ := range m.Types() {
			here[typ] = true
			if !seen.Met[typ] {
				t.Errorf("no story has a %s: tell one in scope_stories_test.go", typ)
			}
		}
	}
	for _, typ := range slices.Sorted(maps.Keys(table)) {
		for column, says := range prproj.Columns() {
			cell := prproj.Cell{Type: typ, Column: column}
			changed, matters := seen.Changed[cell]
			moved, touches := seen.Moved[cell]
			reason := reasons[cell]
			delete(reasons, cell)
			switch yes := says(table[typ]); {
			case yes && !here[typ]:
				t.Errorf("%s | %s: another module's event, which changes nothing that the systems read", typ, column)
			case yes && !matters:
				t.Errorf("%s | %s: the systems changed nothing after any, so nothing would find a wrong no: tell a story in scope_stories_test.go where they do, or say no", typ, column)
			case !yes && matters:
				t.Errorf("%s | no %s: the systems changed %s after event %d of %q", typ, column, changed.Tables, changed.Seq, changed.World)
			case !yes && touches && reason == "":
				t.Errorf("%s | no %s: event %d of %q touched what the systems read (%s): say %s, or why it changes nothing in quiet", typ, column, moved.Seq, moved.World, moved.Tables, column)
			case reason != "" && (yes || !touches):
				t.Errorf("%s | %s: a reason in quiet that nothing needs", typ, column)
			}
		}
	}
	for cell := range reasons {
		t.Errorf("a reason in quiet for %v, which is no cell", cell)
	}
}

// turnedCellsAreFound turns each yes of the event type table to a no, one at a time, and has
// what narrowInWorlds compares differ after the event that the cell was seen to matter to.
func turnedCellsAreFound(t *testing.T, seen *prproj.Seen, told map[string][]eventlog.Event) {
	t.Helper()
	modules := func(pr projection.Module) *projection.Projection {
		p, err := projection.New(orgproj.New(), consistproj.New(), pr, faultproj.New())
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	at := map[prproj.Sight][]prproj.Cell{}
	for cell, sight := range seen.Changed {
		sight.Tables = ""
		at[sight] = append(at[sight], cell)
	}
	turned := 0
	for name, events := range told {
		plain := modules(prproj.New())
		for i, ev := range events {
			if err := plain.Observe(ev); err != nil {
				t.Fatal(err)
			}
			for _, cell := range at[prproj.Sight{World: name, Seq: ev.Seq}] {
				p := modules(prproj.Turned(cell))
				if err := p.Rebuild(events[:i+1]); err != nil {
					t.Fatal(err)
				}
				if dumped(t, p, narrowed()...) == dumped(t, plain, narrowed()...) {
					t.Errorf("%s | no %s passes event %d of %q", cell.Type, cell.Column, ev.Seq, name)
				}
				turned++
				if err := p.Close(); err != nil {
					t.Error(err)
				}
			}
		}
		if err := plain.Close(); err != nil {
			t.Error(err)
		}
	}
	if turned != len(seen.Changed) {
		t.Errorf("turned %d cells of %d", turned, len(seen.Changed))
	}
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
	events, err := gitsPushes().Events()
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
