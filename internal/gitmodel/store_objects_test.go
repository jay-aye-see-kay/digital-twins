package gitmodel_test

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

const pinned = "1111111111111111111111111111111111111111"

// TestModesMatchGit checks that a commit with executables, symlinks and a
// submodule has the tree git writes for the same index, and that the next
// commit keeps the modes of the paths it doesn't touch.
func TestModesMatchGit(t *testing.T) {
	t.Parallel()
	s := gitmodel.NewStore()
	first := spec("Alice", day(1), "first", "README.md", "# hi\n")
	first.Changes = append(first.Changes,
		gitmodel.Change{Path: "bin/run.sh", Content: "#!/bin/sh\n", Mode: gitmodel.ModeExec},
		gitmodel.Change{Path: "latest", Content: "bin/run.sh", Mode: gitmodel.ModeSymlink},
		gitmodel.Change{Path: "vendor/lib", Content: pinned, Mode: gitmodel.ModeGitlink})
	second := spec("Alice", day(2), "second", "bin/run.sh", "#!/bin/sh\necho\n")
	cs := record(t, s, "main", "", false, first, second)
	g := newGitRepo(t)
	for _, c := range cs {
		g.run(nil, "read-tree", "--empty")
		for _, p := range slices.Sorted(maps.Keys(c.Files)) {
			sha := c.Files[p]
			if c.ModeOf(p) != gitmodel.ModeGitlink {
				sha = g.hashObject("blob", []byte(c.Files[p]))
			}
			g.run(nil, "update-index", "--add", "--cacheinfo", string(c.ModeOf(p))+","+sha+","+p)
		}
		if got := strings.TrimSpace(g.run(nil, "write-tree")); got != c.Tree {
			t.Errorf("%s: git's tree %s, twin's %s", c.Message, got, c.Tree)
		}
	}
	if got := cs[1].ModeOf("bin/run.sh"); got != gitmodel.ModeExec {
		t.Errorf("an edit without a mode made bin/run.sh %s, want it kept as %s", got, gitmodel.ModeExec)
	}
	for o := range cs[0].Objects {
		if o.SHA == pinned {
			t.Errorf("a submodule's commit was yielded as a %s", o.Kind)
		}
	}
}

// TestModeRefusals checks the modes a change can't have.
func TestModeRefusals(t *testing.T) {
	t.Parallel()
	for _, ch := range []gitmodel.Change{
		{Path: "a", Content: "x", Mode: gitmodel.ModeTree},
		{Path: "a", Content: "x", Mode: "100664"},
		{Path: "a", Content: "not a sha", Mode: gitmodel.ModeGitlink},
	} {
		s := gitmodel.NewStore()
		sp := spec("Alice", day(1), "first")
		sp.Changes = []gitmodel.Change{ch}
		if _, err := s.PlanPush("main", "", false, []gitmodel.CommitSpec{sp}); !errors.Is(err, gitmodel.ErrChange) {
			t.Errorf("mode %q: got %v, want ErrChange", ch.Mode, err)
		}
	}
}

// putTree stores, in s and in git, a tree of README.md, an executable
// bin/run.sh and an empty directory, checking each ID against git's.
func putTree(t *testing.T, s *gitmodel.Store, g *gitRepo) (root, bin, empty, script, readme string) {
	t.Helper()
	put := func(kind string, body []byte) string {
		o := gitmodel.NewObject(kind, body)
		if err := s.PutObject(o); err != nil {
			t.Fatal(err)
		}
		if got := g.hashObject(kind, body); got != o.SHA {
			t.Fatalf("%s: git says %s, twin %s", kind, got, o.SHA)
		}
		return o.SHA
	}
	encode := func(entries ...gitmodel.TreeEntry) []byte {
		body, err := gitmodel.EncodeTree(entries)
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	readme = put(gitmodel.KindBlob, []byte("# hi\n"))
	script = put(gitmodel.KindBlob, []byte("#!/bin/sh\n"))
	empty = put(gitmodel.KindTree, nil)
	bin = put(gitmodel.KindTree, encode(gitmodel.TreeEntry{Mode: gitmodel.ModeExec, Name: "run.sh", SHA: script}))
	root = put(gitmodel.KindTree, encode(
		gitmodel.TreeEntry{Mode: gitmodel.ModeFile, Name: "README.md", SHA: readme},
		gitmodel.TreeEntry{Mode: gitmodel.ModeTree, Name: "bin", SHA: bin},
		gitmodel.TreeEntry{Mode: gitmodel.ModeTree, Name: "empty", SHA: empty}, // git keeps an empty tree an API client sends
	))
	return root, bin, empty, script, readme
}

// TestCommitFromObject checks that a commit made from objects a client sent
// keeps their exact bytes and SHA, reads its files and modes from its tree,
// serves every object it names, and that history built on it keeps going.
func TestCommitFromObject(t *testing.T) {
	t.Parallel()
	s := gitmodel.NewStore()
	base := record(t, s, "main", "", false, spec("Alice", day(1), "first", "README.md", "# hi\n"))[0]
	g := newGitRepo(t)
	root, bin, empty, script, readme := putTree(t, s, g)
	co := gitmodel.CommitObject{
		Tree: root, Parents: []string{base.SHA},
		Author: sig("Bob", day(2)), Committer: sig("Bob", day(2)),
		Extra:   []gitmodel.Header{{Key: "gpgsig", Value: "-----BEGIN PGP SIGNATURE-----\n\nabc\n-----END PGP SIGNATURE-----"}},
		Message: "signed\n\n\n",
	}
	body := co.Encode()
	c, err := s.CommitFromObject(body)
	if err != nil {
		t.Fatal(err)
	}
	if want := g.hashObject("commit", body); c.SHA != want {
		t.Fatalf("commit: git says %s, twin %s", want, c.SHA)
	}
	if c.Files["bin/run.sh"] != "#!/bin/sh\n" || c.ModeOf("bin/run.sh") != gitmodel.ModeExec || c.ModeOf("README.md") != gitmodel.ModeFile || len(c.Files) != 2 {
		t.Errorf("files %v modes %v", c.Files, c.Modes)
	}
	if !c.HasSignature() || base.HasSignature() {
		t.Errorf("signed: %t, and its parent: %t", c.HasSignature(), base.HasSignature())
	}
	if c.Message != "signed" || c.Tree != root {
		t.Errorf("message %q tree %s", c.Message, c.Tree)
	}
	s.Add(c)
	s.SetBranch("main", c.SHA)
	got := map[string]bool{}
	for o := range c.Objects {
		got[o.SHA] = true
	}
	for _, sha := range []string{c.SHA, root, bin, empty, script, readme} {
		if _, ok := s.Object(sha); !ok || !got[sha] {
			t.Errorf("object %s: in the store %v, yielded by the commit %v", sha, ok, got[sha])
		}
	}
	next := record(t, s, "main", "", false, spec("Alice", day(3), "next", "README.md", "# hi again\n"))[0]
	if next.ModeOf("bin/run.sh") != gitmodel.ModeExec || next.Parents[0] != c.SHA {
		t.Errorf("next commit lost the mode or parent: %v %v", next.Modes, next.Parents)
	}
	if diffs := s.DiffRange(base.SHA, c.SHA); len(diffs) != 1 || diffs[0].Path != "bin/run.sh" {
		t.Errorf("diff %v", diffs)
	}
}

// TestObjectRefusalsInStore checks the objects a store won't take.
func TestObjectRefusalsInStore(t *testing.T) {
	t.Parallel()
	s := gitmodel.NewStore()
	o := gitmodel.NewObject(gitmodel.KindBlob, []byte("x"))
	o.Body = []byte("y")
	if err := s.PutObject(o); !errors.Is(err, gitmodel.ErrObject) {
		t.Errorf("a blob that doesn't hash to its ID: %v", err)
	}
	missingTree := gitmodel.CommitObject{Tree: pinned, Author: sig("A", day(1)), Committer: sig("A", day(1)), Message: "m\n"}
	if _, err := s.CommitFromObject(missingTree.Encode()); !errors.Is(err, gitmodel.ErrObject) {
		t.Errorf("a commit of a missing tree: %v", err)
	}
	missingParent := gitmodel.CommitObject{Tree: gitmodel.NewObject(gitmodel.KindTree, nil).SHA, Parents: []string{pinned}, Author: sig("A", day(1)), Committer: sig("A", day(1)), Message: "m\n"}
	if _, err := s.CommitFromObject(missingParent.Encode()); !errors.Is(err, gitmodel.ErrCommit) {
		t.Errorf("a commit of a missing parent: %v", err)
	}
}
