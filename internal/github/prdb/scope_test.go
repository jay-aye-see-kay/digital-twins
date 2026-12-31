package prdb_test

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/fidelity/lab"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/consistency"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/faults"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb/prtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/writetypes"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// narrowed are the tables that the systems which skip something write.
func narrowed() []string {
	return []string{
		"pulls", "issues", "repos", "effective_rules", "branch_layers", "ref_moves", "latest_pushes", "touched_refs", "pull_commits", "pull_files", "pull_moves", "merge_queue_entries",
		"repo_permissions",
	}
}

// besideEverywhere has a second twin make the twin's writes, whose systems skip
// nothing, and compares what they write after every write. compare compares all there is.
func (w *twin) besideEverywhere(what string) (compare func()) {
	w.t.Helper()
	return w.beside(what, prdb.Everywhere())
}

func (w *twin) beside(what string, everywhere prdb.Narrowed) (compare func()) {
	w.t.Helper()
	other := prtest.NewOf(w.t, everywhere.Orgs, consistency.Module(), everywhere.Pulls, faults.Module(), prdb.RunnerRules())
	all := other.Rows
	other.Redo(w.Writes(), nil)
	w.After = func(wr write.Write) {
		w.t.Helper()
		other.Redo([]write.Write{wr}, nil)
		if got, want := w.dumped(w.state, narrowed()...), w.dumped(all, narrowed()...); got != want {
			w.t.Fatalf("%s: write %d (%s): what the systems skipped has changed:\n%s", what, wr.Seq, wr.Type(), firstDifference(got, want))
		}
	}
	return func() {
		w.t.Helper()
		tables := w.strings(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name <> 'meta' ORDER BY name`)
		if got, want := w.dumped(w.state, tables...), w.dumped(all, tables...); got != want {
			w.t.Fatalf("%s: what the systems skipped has changed:\n%s", what, firstDifference(got, want))
		}
	}
}

func (w *twin) dumped(p *statedb.State, tables ...string) string {
	w.t.Helper()
	return dumped(w.t, p, tables...)
}

func dumped(t *testing.T, p *statedb.State, tables ...string) string {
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

// quiet are the cells of the write type table that say no although their writes change
// something that the systems read, and why none of them changes what the systems write. They
// are what a wrong no would look like: each other no is of writes that touch nothing there.
func quiet() map[prdb.Cell]string {
	const (
		nobodys = "the branch is no open pull request's base: a base that goes closes or moves its pull requests"
		pending = "a pending review's threads hold nothing until it is submitted"
		all     = "what is said of it goes with it"
		bare    = "nobody can have made a rule, a ruleset or a pull request in a new repository"
		nobody  = "somebody new may write nowhere"
		planned = "what a repository has of rules, its plan has: a change that would take them away is refused"
		itself  = "a token's rows are written with it, and dropped"
		asked   = "who is only asked to be a member may do nothing yet"
	)
	return map[prdb.Cell]string{
		{Type: prdomain.TypeCommitReverted, Column: "gate"}:            nobodys,
		{Type: prdomain.TypeRefCreated, Column: "gate"}:                nobodys,
		{Type: prdomain.TypeRefDeleted, Column: "gate"}:                nobodys,
		{Type: prdomain.TypePRClosed, Column: "gate"}:                  "a closed pull request keeps its gate",
		{Type: prdomain.TypeReviewStarted, Column: "gate"}:             pending,
		{Type: prdomain.TypeReviewCommentDrafted, Column: "gate"}:      pending,
		{Type: prdomain.TypeReviewDeleted, Column: "gate"}:             pending,
		{Type: orgdomain.TypeRepoDeleted, Column: "gate"}:              all,
		{Type: orgdomain.TypeRepoDeleted, Column: "rules"}:             all,
		{Type: orgdomain.TypeRepoDeleted, Column: "size"}:              "each repository of a network has its own files",
		{Type: prdomain.TypeFileDeleted, Column: "size"}:               "it makes no version of a file, and those there were stay",
		{Type: orgdomain.TypeRepoCreated, Column: "rules"}:             bare,
		{Type: orgdomain.TypeRepoForked, Column: "rules"}:              bare,
		{Type: orgdomain.TypeRepoGenerated, Column: "rules"}:           bare,
		{Type: orgdomain.TypeUserCreated, Column: "rules"}:             nobody,
		{Type: orgdomain.TypeOrgCreated, Column: "rules"}:              nobody,
		{Type: orgdomain.TypeAppRegistered, Column: "rules"}:           nobody,
		{Type: orgdomain.TypeOrgPlanSet, Column: "rules"}:              planned,
		{Type: orgdomain.TypeRepoVisibilityChanged, Column: "rules"}:   planned,
		{Type: orgdomain.TypeOrgCreated, Column: "access"}:             "a new organisation has no repository",
		{Type: orgdomain.TypeMemberInvited, Column: "access"}:          asked,
		{Type: orgdomain.TypeOrgInvitationCancelled, Column: "access"}: asked,
		{Type: orgdomain.TypeTokenIssued, Column: "access"}:            itself,
		{Type: orgdomain.TypeTokenRevoked, Column: "access"}:           itself,
		{Type: prdomain.TypeJobTokenIssued, Column: "access"}:          itself,
		{Type: prdomain.TypeCheckRunUpdated, Column: "access"}:         itself,
	}
}

// TestNarrowSystemsMissNothing: a system that looks only where a write can have changed
// something (scope.go) leaves the database that one looking everywhere leaves, after each
// write of the stories, which have every type, and of random worlds. The merge queues'
// tests ask it of theirs.
//
// That finds a cell of the write type table that wrongly says no only where a story shows it.
// So each cell must have been seen: one that says yes, by a write after which its systems
// changed something, and one that says no, by writes that touched nothing its systems read
// (watch_test.go says what that is), or by its reason in quiet.
func TestNarrowSystemsMissNothing(t *testing.T) { //nolint:tparallel // each subtest needs what those before it saw
	t.Parallel()
	seen, told := prdb.NewSeen(), map[string][]write.Write{}
	complete := t.Run("worlds", func(t *testing.T) { narrowInWorlds(t, seen, told) }) && told["random"] != nil && len(told) == len(tellingStories())+len(everyType())+1
	if !complete || testing.Short() {
		return // a failure, or some were left out: by -run, or for verify
	}
	t.Run("every cell is seen", func(t *testing.T) { everyCellIsSeen(t, seen) })
	t.Run("a cell turned to no is found", func(t *testing.T) { turnedCellsAreFound(t, seen, told) })
}

// everyType are the stories that have every write type of the pull requests' between them,
// and as much else as there is.
func everyType() map[string]func() ([]write.Write, error) {
	out := map[string]func() ([]write.Write, error){"story": prtest.Story(time.Second).Writes}
	if testing.Short() { // check compares the story, the telling ones and random worlds
		return out
	}
	out["same second"] = prtest.Story(0).Writes
	out["base"] = world.Base().Writes
	out["lab"] = func() ([]write.Write, error) {
		w, err := lab.Tell()
		if err != nil {
			return nil, err
		}
		return w.Writes()
	}
	return out
}

func narrowInWorlds(t *testing.T, seen *prdb.Seen, told map[string][]write.Write) {
	t.Helper()
	worlds := everyType()
	for name, tell := range tellingStories() {
		worlds[name] = tell().Writes
	}
	for _, name := range slices.Sorted(maps.Keys(worlds)) {
		t.Run(name, func(t *testing.T) {
			writes, err := worlds[name]()
			if err != nil {
				t.Fatal(err)
			}
			w := newTwin(t)
			compare := w.beside(name, prdb.EverywhereSeen(seen, name))
			w.redo(writes, nil)
			compare()
			told[name] = writes
		})
	}
	t.Run("random", func(t *testing.T) {
		made := map[write.Type]int{}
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
		for _, typ := range []write.Type{prdomain.TypePRMerged, prdomain.TypeStatusPosted, prdomain.TypeReviewSubmitted, prdomain.TypePREdited} {
			if made[typ] == 0 {
				t.Errorf("no random world had a %s, of %v", typ, made)
			}
		}
		told["random"] = []write.Write{}
	})
}

func everyCellIsSeen(t *testing.T, seen *prdb.Seen) {
	t.Helper()
	table, reasons := writetypes.Must(), quiet()
	here := map[write.Type]bool{} // the types whose writes reach the tables that the systems read
	for _, m := range []statedb.Module{orgdb.Module(), consistency.Module(), prdb.Module(), faults.Module()} {
		for _, p := range m.Payloads() {
			typ := p.WriteType()
			here[typ] = true
			if !seen.Met[typ] {
				t.Errorf("no story has a %s: tell one in scope_stories_test.go", typ)
			}
		}
	}
	for _, typ := range slices.Sorted(maps.Keys(table)) {
		for column, says := range prdb.Columns() {
			cell := prdb.Cell{Type: typ, Column: column}
			changed, matters := seen.Changed[cell]
			moved, touches := seen.Moved[cell]
			reason := reasons[cell]
			delete(reasons, cell)
			switch yes := says(table[typ]); {
			case yes && !here[typ]:
				t.Errorf("%s | %s: another module's write, which changes nothing that the systems read", typ, column)
			case yes && !matters && cell == prdb.Cell{Type: orgdomain.TypeRepoDeleted, Column: "access"}:
				// It matters to a package that had its access from there, as pkgdb's tests have it.
			case yes && !matters:
				t.Errorf("%s | %s: the systems changed nothing after any, so nothing would find a wrong no: tell a story in scope_stories_test.go where they do, or say no", typ, column)
			case !yes && matters:
				t.Errorf("%s | no %s: the systems changed %s after write %d of %q", typ, column, changed.Tables, changed.Seq, changed.World)
			case !yes && touches && reason == "":
				t.Errorf("%s | no %s: write %d of %q touched what the systems read (%s): say %s, or why it changes nothing in quiet", typ, column, moved.Seq, moved.World, moved.Tables, column)
			case reason != "" && (yes || !touches):
				t.Errorf("%s | %s: a reason in quiet that nothing needs", typ, column)
			}
		}
	}
	for cell := range reasons {
		t.Errorf("a reason in quiet for %v, which is no cell", cell)
	}
}

// turnedCellsAreFound turns each yes of the write type table to a no, one at a time, and has
// what narrowInWorlds compares differ after the write that the cell was seen to matter to.
func turnedCellsAreFound(t *testing.T, seen *prdb.Seen, told map[string][]write.Write) {
	t.Helper()
	at := map[prdb.Sight][]prdb.Cell{}
	for cell, sight := range seen.Changed {
		sight.Tables = ""
		at[sight] = append(at[sight], cell)
	}
	tried := 0
	for name, writes := range told {
		plain := prtest.New(t)
		for i := range writes {
			// After the write itself, which the twin may have made: what follows it can hide the no.
			plain.RedoEach(writes[i:i+1], func(w write.Write) {
				for _, cell := range at[prdb.Sight{World: name, Seq: w.Seq}] {
					want, got := dumped(t, plain.Rows, narrowed()...), ""
					turned := prdb.Turned(cell)
					p := prtest.NewOf(t, turned.Orgs, consistency.Module(), turned.Pulls, faults.Module(), prdb.RunnerRules())
					p.RedoEach(writes[:i+1], func(now write.Write) {
						if now.Seq == w.Seq {
							got = dumped(t, p.Rows, narrowed()...)
						}
					})
					if got == want {
						t.Errorf("%s | no %s passes write %d of %q", cell.Type, cell.Column, w.Seq, name)
					}
					tried++
				}
			})
		}
	}
	if tried != len(seen.Changed) {
		t.Errorf("turned %d cells of %d", tried, len(seen.Changed))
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
	w.Do(orgdomain.HarnessActor, consistency.ConsistencySet{PushVisibilityDelay: new(60)})
	api.Branch("feature").By("bob").Push(story.Commit("Later").File("a.txt", "b\n"))
	api.Status(shown, "test").Success()
	w.Do(orgdomain.HarnessActor, consistency.ConsistencySet{PushVisibilityDelay: new(0)})
	w.Wait(time.Hour)
	api.MoveRef("refs/heads/main", "feature", false)
	tw := newTwin(t)
	compare := tw.besideEverywhere("gate")
	writes := mustWrites(t, w)
	was := map[string]bool{}
	tw.redo(writes, func(int, write.Write) {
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
	writes, err := gitsPushes().Writes()
	if err != nil {
		t.Fatal(err)
	}
	tw := newTwin(t)
	compare := tw.besideEverywhere("git's pushes")
	sizes := map[write.Type]int{}
	tw.redo(writes, func(_ int, w write.Write) {
		var size int
		if err := tw.db().QueryRowContext(t.Context(), `SELECT COALESCE(MAX(size), 0) FROM repos WHERE full_name_key = 'acme/api'`).Scan(&size); err != nil {
			t.Fatal(err)
		}
		sizes[w.Type()] = size
	})
	compare()
	if made, moved := sizes[prdomain.TypeRefCreated], sizes[prdomain.TypeRefUpdated]; made < 10 || moved < made+20 {
		t.Errorf("%d KB with the branch, and %d once it moved", made, moved)
	}
}
