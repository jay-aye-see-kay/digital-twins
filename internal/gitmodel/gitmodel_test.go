package gitmodel_test

import (
	"errors"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

func sig(name string, at time.Time) gitmodel.Signature {
	return gitmodel.Signature{Name: name, Email: strings.ToLower(name) + "@example.com", When: at}
}

func day(d int) time.Time { return time.Date(2025, 5, d, 12, 0, 0, 0, time.UTC) }

// spec is a commit by name at a day, writing files given as path, content pairs.
func spec(name string, at time.Time, msg string, files ...string) gitmodel.CommitSpec {
	s := gitmodel.CommitSpec{Message: msg, Author: sig(name, at), Committer: sig(name, at)}
	for i := 0; i+1 < len(files); i += 2 {
		s.Changes = append(s.Changes, gitmodel.Change{Path: files[i], Content: files[i+1]})
	}
	return s
}

// record plans a push and records it, as the callers do.
func record(t *testing.T, s *gitmodel.Store, branch, from string, force bool, specs ...gitmodel.CommitSpec) []*gitmodel.Commit {
	t.Helper()
	cs, err := s.PlanPush(branch, from, force, specs)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cs {
		s.Add(c)
	}
	if len(cs) > 0 {
		s.SetBranch(branch, cs[len(cs)-1].SHA)
	}
	return cs
}

func TestKnownSHAs(t *testing.T) {
	t.Parallel()
	// Git's own constants: the empty blob and the empty tree.
	if got := gitmodel.BlobSHA(""); got != "e69de29bb2d1d6434b8b29ae775ad8c2e48c5391" {
		t.Errorf("empty blob = %s", got)
	}
	if got := gitmodel.TreeSHA(nil); got != "4b825dc642cb6eb9a060e54bf8d69288fbee4904" {
		t.Errorf("empty tree = %s", got)
	}
	// "hello\n" is a well-known blob.
	if got := gitmodel.BlobSHA("hello\n"); got != "ce013625030ba8dba906f756967f9e9ca394464a" {
		t.Errorf("blob = %s", got)
	}
}

func TestPushRules(t *testing.T) {
	t.Parallel()

	s := gitmodel.NewStore()
	root := record(t, s, "main", "", false, spec("alice", day(1), "first", "a.txt", "one\n"))
	if len(root) != 1 || len(root[0].Parents) != 0 {
		t.Fatalf("first push to an empty store: %+v", root)
	}
	for name, c := range map[string]struct {
		branch, from string
		force        bool
	}{
		"new branch with no from":       {"topic", "", false},
		"fast-forward with a from":      {"main", "main", false},
		"force without a from":          {"main", "", true},
		"force of a missing branch":     {"topic", "main", true},
		"from a branch that is missing": {"topic", "nope", false},
	} {
		if _, err := s.PlanPush(c.branch, c.from, c.force, []gitmodel.CommitSpec{spec("alice", day(2), "x", "b", "b")}); !errors.Is(err, gitmodel.ErrBranch) {
			t.Errorf("%s: %v, want ErrBranch", name, err)
		}
	}
	topic := record(t, s, "topic", "main", false, spec("bob", day(2), "two", "b.txt", "two\n"), spec("bob", day(3), "three", "c.txt", "three\n"))
	if topic[0].Parents[0] != root[0].SHA || topic[1].Parents[0] != topic[0].SHA {
		t.Error("a push is a chain starting at the from branch's tip")
	}
	if _, ok := topic[1].Files["a.txt"]; !ok || topic[1].Files["c.txt"] != "three\n" {
		t.Errorf("a commit's tree is its parent's with its changes: %v", topic[1].Files)
	}
	before := len(s.Commits())
	if _, err := s.PlanPush("topic", "", false, []gitmodel.CommitSpec{spec("bob", day(4), "four", "d", "d")}); err != nil {
		t.Fatal(err)
	}
	if len(s.Commits()) != before {
		t.Error("planning a push changed the store")
	}
	// A force push resets the branch; the old commits stay in the store.
	reset := record(t, s, "topic", "main", true, spec("bob", day(5), "again", "e.txt", "e\n"))
	if tip, _ := s.Tip("topic"); tip.SHA != reset[0].SHA || len(s.Between(root[0].SHA, tip.SHA)) != 1 {
		t.Error("force did not reset the branch")
	}
}

func TestChangesAreValidated(t *testing.T) {
	t.Parallel()

	s := gitmodel.NewStore()
	record(t, s, "main", "", false, spec("alice", day(1), "first", "a.txt", "one\n"))
	for name, ch := range map[string][]gitmodel.Change{
		"absolute path":   {{Path: "/a", Content: "x"}},
		"parent segment":  {{Path: "a/../b", Content: "x"}},
		"empty segment":   {{Path: "a//b", Content: "x"}},
		"git directory":   {{Path: ".git/config", Content: "x"}},
		"twice":           {{Path: "b", Content: "x"}, {Path: "b", Content: "y"}},
		"delete missing":  {{Path: "nope", Delete: true}},
		"empty path":      {{Path: "", Content: "x"}},
		"trailing slash":  {{Path: "a/", Content: "x"}},
		"delete and make": {{Path: "a.txt", Delete: true}, {Path: "a.txt", Content: "x"}},
	} {
		bad := gitmodel.CommitSpec{Message: "m", Author: sig("a", day(2)), Committer: sig("a", day(2)), Changes: ch}
		if _, err := s.PlanPush("main", "", false, []gitmodel.CommitSpec{bad}); !errors.Is(err, gitmodel.ErrChange) {
			t.Errorf("%s: %v, want ErrChange", name, err)
		}
	}
	noName := gitmodel.CommitSpec{Message: "m", Author: gitmodel.Signature{When: day(2)}, Committer: sig("a", day(2))}
	if _, err := s.PlanPush("main", "", false, []gitmodel.CommitSpec{noName}); !errors.Is(err, gitmodel.ErrIdentity) {
		t.Errorf("no author name: %v", err)
	}
}

func TestAncestryAndOrder(t *testing.T) {
	t.Parallel()

	s := gitmodel.NewStore()
	root := record(t, s, "main", "", false, spec("alice", day(1), "root", "a", "a\n"))[0]
	// topic is two commits, the second dated before the first (client clocks
	// are wrong): topology wins, then date.
	topic := record(t, s, "topic", "main", false, spec("bob", day(9), "t1", "b", "b\n"), spec("bob", day(2), "t2", "c", "c\n"))
	mainMore := record(t, s, "main", "", false, spec("alice", day(3), "m1", "m", "m\n"))[0]

	if mb, ok := s.MergeBase(mainMore.SHA, topic[1].SHA); !ok || mb != root.SHA {
		t.Errorf("merge base = %s, %t; want the root", mb, ok)
	}
	if got := s.Between(mainMore.SHA, topic[1].SHA); len(got) != 2 || got[0] != topic[0].SHA || got[1] != topic[1].SHA {
		t.Errorf("between = %v, want the topic's commits parent first", got)
	}
	if !s.IsAncestor(root.SHA, topic[1].SHA) || s.IsAncestor(mainMore.SHA, topic[1].SHA) {
		t.Error("ancestry is wrong")
	}
	if got := s.Between(topic[1].SHA, mainMore.SHA); len(got) != 1 || got[0] != mainMore.SHA {
		t.Errorf("main's own commit is ahead of the topic: %v", got)
	}
	if _, ok := s.MergeBase(root.SHA, "0000"); ok {
		t.Error("a merge base with an unknown commit")
	}
}

func TestDiffTreesCountsAndPatch(t *testing.T) {
	t.Parallel()

	oldFiles := map[string]string{"keep": "k\n", "gone": "1\n2\n", "edit.go": "a\nb\nc\nd\ne\nf\ng\nh\ni\nj\n"}
	newFiles := map[string]string{"keep": "k\n", "new/file": "x\ny\n", "edit.go": "a\nb\nC\nd\ne\nf\ng\nh\ni\nj\nk"}
	got := gitmodel.DiffTrees(oldFiles, newFiles)
	if len(got) != 3 || got[0].Path != "edit.go" || got[1].Path != "gone" || got[2].Path != "new/file" {
		t.Fatalf("diffs = %+v", got)
	}
	edit, gone, added := got[0], got[1], got[2]
	if edit.Status != gitmodel.Modified || edit.Additions != 2 || edit.Deletions != 1 {
		t.Errorf("edit.go: %+v", edit)
	}
	if gone.Status != gitmodel.Removed || gone.Deletions != 2 || gone.Patch() != "@@ -1,2 +0,0 @@\n-1\n-2" {
		t.Errorf("gone: %+v\n%s", gone, gone.Patch())
	}
	if added.Status != gitmodel.Added || added.Additions != 2 || added.Patch() != "@@ -0,0 +1,2 @@\n+x\n+y" {
		t.Errorf("new/file: %+v\n%s", added, added.Patch())
	}
	// j keeps its newline and k has none, so only k is added, with git's marker.
	wantPatch := "@@ -1,10 +1,11 @@\n a\n b\n-c\n+C\n d\n e\n f\n g\n h\n i\n j\n+k\n\\ No newline at end of file"
	if edit.Patch() != wantPatch {
		t.Errorf("patch:\n%s\nwant:\n%s", edit.Patch(), wantPatch)
	}
	if !edit.Covers(3, true) || !edit.Covers(3, false) || edit.Covers(50, true) || !edit.Covers(11, true) || edit.Covers(11, false) {
		t.Error("Covers disagrees with the hunks")
	}
	if len(gitmodel.DiffTrees(oldFiles, oldFiles)) != 0 {
		t.Error("identical trees differ")
	}
}

func TestMapLine(t *testing.T) {
	t.Parallel()

	oldC := "a\nb\nc\nd\n"
	newC := "x\na\nb\nd\n"
	for line, want := range map[int]int{1: 2, 2: 3, 4: 4} {
		if got, ok := gitmodel.MapLine(oldC, newC, line); !ok || got != want {
			t.Errorf("line %d -> %d, %t; want %d", line, got, ok, want)
		}
	}
	if _, ok := gitmodel.MapLine(oldC, newC, 3); ok {
		t.Error("a removed line mapped")
	}
	if _, ok := gitmodel.MapLine(oldC, newC, 9); ok {
		t.Error("a line past the end mapped")
	}
}

// mergeWorld is a main that moved on after a topic branched from it: the
// topic adds c, edits a and deletes b over two commits; main adds m.
type mergeWorld struct {
	s              *gitmodel.Store
	root, mainMore *gitmodel.Commit
	topic          []*gitmodel.Commit
	base           gitmodel.MergeSpec
	wantFiles      map[string]string
	merger         gitmodel.Signature
}

func newMergeWorld(t *testing.T) mergeWorld {
	t.Helper()
	s := gitmodel.NewStore()
	root := record(t, s, "main", "", false, spec("alice", day(1), "root", "a", "a\n", "b", "b\n"))[0]
	topic := record(t, s, "topic", "main", false,
		spec("bob", day(2), "t1", "c", "c\n", "a", "A\n"),
		gitmodel.CommitSpec{Message: "t2", Author: sig("bob", day(3)), Committer: sig("bob", day(3)), Changes: []gitmodel.Change{{Path: "b", Delete: true}}})
	mainMore := record(t, s, "main", "", false, spec("alice", day(4), "m1", "m", "m\n"))[0]
	merger := sig("carol", day(10))
	return mergeWorld{
		s: s, root: root, mainMore: mainMore, topic: topic, merger: merger,
		base: gitmodel.MergeSpec{
			Base: mainMore.SHA, Head: topic[1].SHA, Message: "Merge pull request #7 from acme/topic\n\nAdd c",
			Author: gitmodel.Identity{Name: "Bob", Email: "bob@example.com"}, Committer: gitmodel.Identity{Name: "GitHub", Email: "noreply@github.com"},
			Merger: merger,
		},
		wantFiles: map[string]string{"a": "A\n", "c": "c\n", "m": "m\n"},
	}
}

// plan plans a merge by method and checks what every method makes: the tree,
// and that the committer (the merger for a rebase) committed it then.
func (m mergeWorld) plan(t *testing.T, method gitmodel.MergeMethod) []*gitmodel.Commit {
	t.Helper()
	spec := m.base
	spec.Method = method
	cs, err := m.s.PlanMerge(spec)
	if err != nil {
		t.Fatal(err)
	}
	tip := cs[len(cs)-1]
	if fmt.Sprint(tip.Files) != fmt.Sprint(m.wantFiles) {
		t.Errorf("%s: files %v, want %v", method, tip.Files, m.wantFiles)
	}
	committer := "GitHub"
	if method == gitmodel.Rebase {
		committer = "carol"
	}
	if tip.Committer.Name != committer || !tip.Committer.When.Equal(day(10)) {
		t.Errorf("%s: committer %+v", method, tip.Committer)
	}
	return cs
}

func TestMergeCommit(t *testing.T) {
	t.Parallel()

	m := newMergeWorld(t)
	cs := m.plan(t, gitmodel.MergeCommit)
	c := cs[0]
	if len(cs) != 1 || len(c.Parents) != 2 || c.Parents[0] != m.mainMore.SHA || c.Parents[1] != m.topic[1].SHA ||
		c.Message != "Merge pull request #7 from acme/topic\n\nAdd c" {
		t.Errorf("merge commit: %+v", c)
	}
}

func TestSquash(t *testing.T) {
	t.Parallel()

	m := newMergeWorld(t)
	cs := m.plan(t, gitmodel.Squash)
	c := cs[0]
	if len(c.Parents) != 1 || c.Parents[0] != m.mainMore.SHA || c.Author.Name != "Bob" || !c.Author.When.Equal(day(10)) {
		t.Errorf("squash commit: %+v", c)
	}
}

func TestRebase(t *testing.T) {
	t.Parallel()

	m := newMergeWorld(t)
	cs := m.plan(t, gitmodel.Rebase)
	if len(cs) != 2 || cs[0].Parents[0] != m.mainMore.SHA || cs[1].Parents[0] != cs[0].SHA || cs[0].Author.Name != "bob" ||
		!cs[0].Author.When.Equal(day(2)) || cs[0].Message != "t1" {
		t.Errorf("rebased commits: %+v", cs)
	}
	for _, c := range cs {
		m.s.Add(c)
	}
	if got := m.s.Between(m.mainMore.SHA, cs[1].SHA); len(got) != 2 {
		t.Errorf("the rebased commits are ahead of the old base by %d", len(got))
	}
}

func TestMergeRefusals(t *testing.T) {
	t.Parallel()

	m := newMergeWorld(t)
	if _, err := m.s.PlanMerge(gitmodel.MergeSpec{Method: "fast-forward", Base: m.mainMore.SHA, Head: m.topic[0].SHA, Merger: m.merger}); !errors.Is(err, gitmodel.ErrBranch) {
		t.Errorf("a bad method: %v", err)
	}
	if _, err := m.s.PlanMerge(gitmodel.MergeSpec{Method: gitmodel.Squash, Base: "nope", Head: m.root.SHA, Merger: m.merger}); !errors.Is(err, gitmodel.ErrCommit) {
		t.Errorf("a missing base: %v", err)
	}
}

// TestMergeConflicts: a merge whose sides changed one file differently is
// refused by every method, and the test merge says which path.
func TestMergeConflicts(t *testing.T) {
	t.Parallel()

	s := gitmodel.NewStore()
	record(t, s, "main", "", false, spec("alice", day(1), "root", "a", "one\ntwo\nthree\n"))
	topic := record(t, s, "topic", "main", false, spec("bob", day(2), "t", "a", "one\nTWO\nthree\n"))[0]
	main := record(t, s, "main", "", false, spec("alice", day(3), "m", "a", "one\n2\nthree\n"))[0]
	for _, method := range []gitmodel.MergeMethod{gitmodel.MergeCommit, gitmodel.Squash, gitmodel.Rebase} {
		_, err := s.PlanMerge(gitmodel.MergeSpec{Method: method, Base: main.SHA, Head: topic.SHA, Message: "m",
			Author: sig("bob", day(4)).Identity, Committer: sig("GitHub", day(4)).Identity, Merger: sig("carol", day(4))})
		if !errors.Is(err, gitmodel.ErrConflict) {
			t.Errorf("%s: %v, want a conflict", method, err)
		}
	}
	c, conflicts, err := s.TestMergeCommit(main.SHA, topic.SHA, sig("bob", day(4)).Identity, sig("GitHub", day(4)).Identity, day(4))
	if err != nil || c != nil || len(conflicts) != 1 || conflicts[0] != "a" {
		t.Errorf("test merge: %v, %v, %v", c, conflicts, err)
	}
}

// TestMergesFollowRenames: every kind of merge, and a revert, takes a change
// on one side to the name the other side gave the file.
func TestMergesFollowRenames(t *testing.T) {
	t.Parallel()

	const old, edited = "one\ntwo\nthree\nfour\n", "one\ntwo\n3\nfour\n"
	s := gitmodel.NewStore()
	who := func(d int) gitmodel.Signature { return sig("alice", day(d)) }
	root := gitmodel.NewTestCommit(nil, map[string]string{"a": old}, nil, who(1), who(1), "root")
	renamed := gitmodel.NewTestCommit([]string{root.SHA}, map[string]string{"b": old}, nil, who(2), who(2), "rename")
	main := gitmodel.NewTestCommit([]string{root.SHA}, map[string]string{"a": edited}, nil, who(3), who(3), "edit")
	for _, c := range []*gitmodel.Commit{root, renamed, main} {
		s.Add(c)
	}
	for _, method := range []gitmodel.MergeMethod{gitmodel.MergeCommit, gitmodel.Squash, gitmodel.Rebase} {
		cs, err := s.PlanMerge(gitmodel.MergeSpec{
			Method: method, Base: main.SHA, Head: renamed.SHA, Message: "m",
			Author: who(4).Identity, Committer: who(4).Identity, Merger: who(4),
		})
		if err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		if files := cs[len(cs)-1].Files; !maps.Equal(files, map[string]string{"b": edited}) {
			t.Errorf("%s: %q", method, files)
		}
	}
	if ok, err := s.TestRebase(main.SHA, renamed.SHA); err != nil || !ok {
		t.Errorf("rebaseable: %v, %v", ok, err)
	}
	// Reverting the edit where the file has its new name.
	onto := gitmodel.NewTestCommit([]string{main.SHA}, map[string]string{"b": edited}, nil, who(5), who(5), "rename")
	s.Add(onto)
	back, err := s.PlanRevert(gitmodel.RevertSpec{Commit: main.SHA, Onto: onto.SHA, Message: "r", Author: who(6), Committer: who(6)})
	if err != nil || !maps.Equal(back.Files, map[string]string{"b": old}) {
		t.Errorf("revert: %v, %v", back, err)
	}
}

// TestTestMergeCommit: a clean test merge is a merge commit of base and head
// with the merged tree, and the same inputs give the same SHA.
func TestTestMergeCommit(t *testing.T) {
	t.Parallel()

	m := newMergeWorld(t)
	who := gitmodel.Identity{Name: "Bob", Email: "bob@example.com"}
	gh := gitmodel.Identity{Name: "GitHub", Email: "noreply@github.com"}
	c, conflicts, err := m.s.TestMergeCommit(m.mainMore.SHA, m.topic[1].SHA, who, gh, day(9))
	if err != nil || len(conflicts) != 0 {
		t.Fatal(conflicts, err)
	}
	if fmt.Sprint(c.Files) != fmt.Sprint(m.wantFiles) || len(c.Parents) != 2 || c.Parents[0] != m.mainMore.SHA ||
		c.Message != "Merge "+m.topic[1].SHA+" into "+m.mainMore.SHA {
		t.Errorf("test merge: %+v", c)
	}
	again, _, _ := m.s.TestMergeCommit(m.mainMore.SHA, m.topic[1].SHA, who, gh, day(9))
	if again.SHA != c.SHA {
		t.Error("the same test merge hashed twice differently")
	}
}

func TestRootCommit(t *testing.T) {
	t.Parallel()

	who := sig("alice", day(1))
	a := gitmodel.RootCommit("api", "The public API", who)
	b := gitmodel.RootCommit("api", "The public API", who)
	if a.SHA != b.SHA || a.Files["README.md"] != "# api\nThe public API\n" || len(a.Parents) != 0 || a.Message != "Initial commit" {
		t.Errorf("root commit: %+v", a)
	}
	if gitmodel.RootCommit("api", "", who).SHA == a.SHA {
		t.Error("the description is part of the README")
	}
	if got := gitmodel.RootCommit("api", "", who).Files["README.md"]; got != "# api" {
		t.Errorf("README %q", got)
	}
}

// TestTestRebase: a pull request rebases when its commits replay cleanly onto
// the base and make the test merge's tree, and not when one conflicts though
// the merge doesn't, when the replay makes another tree ("unsafe"), when
// the merge conflicts, or with nothing to rebase.
func TestTestRebase(t *testing.T) {
	t.Parallel()

	m := newMergeWorld(t)
	if ok, err := m.s.TestRebase(m.mainMore.SHA, m.topic[1].SHA); err != nil || !ok {
		t.Errorf("a clean rebase: %t, %v", ok, err)
	}
	if ok, err := m.s.TestRebase(m.mainMore.SHA, m.mainMore.SHA); err != nil || ok {
		t.Errorf("nothing to rebase: %t, %v", ok, err)
	}
	if _, err := m.s.TestRebase("nope", m.mainMore.SHA); !errors.Is(err, gitmodel.ErrCommit) {
		t.Errorf("a missing base: %v", err)
	}

	s := gitmodel.NewStore()
	record(t, s, "main", "", false, spec("alice", day(1), "root", "a", "one\ntwo\nthree\n", "b", "x\n"))
	// The topic changes a and changes it back: the merge takes main's a, but
	// replaying the first commit onto main's a conflicts.
	back := record(t, s, "topic", "main", false,
		spec("bob", day(2), "t1", "a", "one\nTWO\nthree\n"), spec("bob", day(3), "t2", "a", "one\ntwo\nthree\n"))[1]
	// The other topic makes main's change to b, then undoes it: the merge
	// keeps main's b, the replay ends with the topic's.
	undo := record(t, s, "undo", "main", false, spec("bob", day(2), "u1", "b", "y\n"), spec("bob", day(3), "u2", "b", "x\n"))[1]
	topic := record(t, s, "clash", "main", false, spec("bob", day(3), "c", "b", "z\n"))[0]
	main := record(t, s, "main", "", false, spec("alice", day(4), "m", "a", "one\n2\nthree\n", "b", "y\n"))[0]
	if _, conflicts, err := s.TestMerge(main.SHA, back.SHA); err != nil || len(conflicts) != 0 {
		t.Fatalf("the merge conflicts: %v %v", conflicts, err)
	}
	if ok, err := s.TestRebase(main.SHA, back.SHA); err != nil || ok {
		t.Errorf("a rebase that conflicts where the merge doesn't: %t, %v", ok, err)
	}
	if ok, err := s.TestRebase(main.SHA, undo.SHA); err != nil || ok {
		t.Errorf("an unsafe rebase: %t, %v", ok, err)
	}
	if ok, err := s.TestRebase(main.SHA, topic.SHA); err != nil || ok {
		t.Errorf("a merge that conflicts: %t, %v", ok, err)
	}
}
