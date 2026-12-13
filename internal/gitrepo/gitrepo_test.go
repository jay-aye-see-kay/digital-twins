package gitrepo_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitrepo"
)

// The git binary is the oracle: it must read what Write wrote as a sound
// repository with the SHAs, refs and dates the snapshot says. The tests that
// need it skip when it isn't installed.

func needGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), "git", args...) //nolint:gosec // G204: a test running git with arguments it chose
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1"}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, errb.String())
	}
	return out.String()
}

func sig(name string, at time.Time) gitmodel.Signature {
	return gitmodel.Signature{Name: name, Email: strings.ToLower(name) + "@example.com", When: at}
}

// world is a store with main and a feature branch, a nested tree, an old
// author date in another zone, and a merge.
func world(t *testing.T) *gitmodel.Store {
	t.Helper()
	s := gitmodel.NewStore()
	push := func(branch, from string, specs ...gitmodel.CommitSpec) {
		cs, err := s.PlanPush(branch, from, false, specs)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cs {
			s.Add(c)
		}
		s.SetBranch(branch, cs[len(cs)-1].SHA)
	}
	t0 := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	old := time.Date(2019, 6, 1, 9, 0, 0, 0, time.FixedZone("", -7*3600))
	push("main", "", gitmodel.CommitSpec{Message: "Initial commit", Author: sig("Alice", t0), Committer: sig("Alice", t0),
		Changes: []gitmodel.Change{{Path: "README.md", Content: "# api\n"}, {Path: "src/pkg/a.go", Content: "package pkg\n"}}})
	push("feature", "main", gitmodel.CommitSpec{Message: "Old work\n\nwith a body", Author: sig("Bob", old), Committer: sig("Bob", t0.Add(time.Hour)),
		Changes: []gitmodel.Change{{Path: "src/pkg/b.go", Content: "package pkg // b\n"}}})
	push("main", "", gitmodel.CommitSpec{Message: "Main moves", Author: sig("Alice", t0.Add(2*time.Hour)), Committer: sig("Alice", t0.Add(2*time.Hour)),
		Changes: []gitmodel.Change{{Path: "README.md", Content: "# api\n\nmore\n"}}})
	main, _ := s.Tip("main")
	feature, _ := s.Tip("feature")
	merged, err := s.PlanMerge(gitmodel.MergeSpec{Method: gitmodel.MergeCommit, Base: main.SHA, Head: feature.SHA, Message: "Merge pull request #1 from acme/feature\n\nOld work",
		Author: sig("Carol", t0).Identity, Committer: sig("GitHub", t0).Identity, Merger: sig("Carol", t0.Add(3*time.Hour))})
	if err != nil {
		t.Fatal(err)
	}
	s.Add(merged[0])
	s.SetBranch("main", merged[0].SHA)
	return s
}

func snapshot(s *gitmodel.Store, extra ...gitrepo.Ref) gitrepo.Snapshot {
	snap := gitrepo.Snapshot{Head: "main", Refs: extra}
	for _, b := range s.Branches() {
		tip, _ := s.Tip(b)
		snap.Refs = append(snap.Refs, gitrepo.Ref{Name: "refs/heads/" + b, SHA: tip.SHA})
	}
	for _, sha := range s.Commits() {
		c, _ := s.Commit(sha)
		snap.Commits = append(snap.Commits, c)
	}
	return snap
}

func TestGitReadsWhatWasWritten(t *testing.T) {
	needGit(t)
	s := world(t)
	feature, _ := s.Tip("feature")
	dir := t.TempDir()
	if err := gitrepo.Write(dir, snapshot(s, gitrepo.Ref{Name: "refs/pull/1/head", SHA: feature.SHA})); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "fsck", "--full", "--strict", "--no-dangling")

	main, _ := s.Tip("main")
	want := "refs/heads/feature " + feature.SHA + "\nrefs/heads/main " + main.SHA + "\nrefs/pull/1/head " + feature.SHA + "\n"
	if got := git(t, dir, "for-each-ref", "--format=%(refname) %(objectname)"); got != want {
		t.Errorf("refs:\n%s\nwant:\n%s", got, want)
	}
	if got := strings.TrimSpace(git(t, dir, "symbolic-ref", "HEAD")); got != "refs/heads/main" {
		t.Errorf("HEAD = %s", got)
	}
	// Every commit's SHA, parents, identities and dates (with their zones) as
	// git reads them.
	for _, sha := range s.Commits() {
		c, _ := s.Commit(sha)
		got := git(t, dir, "log", "-1", "--date=raw", "--format=%H|%P|%an <%ae> %ad|%cn <%ce> %cd|%B", sha)
		parents := strings.Join(c.Parents, " ")
		want := c.SHA + "|" + parents + "|" + c.Author.Name + " <" + c.Author.Email + "> " + rawDate(c.Author.When) +
			"|" + c.Committer.Name + " <" + c.Committer.Email + "> " + rawDate(c.Committer.When) + "|" + c.Message + "\n\n"
		if got != want {
			t.Errorf("commit:\n%q\nwant:\n%q", got, want)
		}
		if tree := strings.TrimSpace(git(t, dir, "rev-parse", sha+"^{tree}")); tree != c.Tree {
			t.Errorf("tree of %s = %s, want %s", sha, tree, c.Tree)
		}
	}
	// And a clone of it checks out the files.
	work := t.TempDir()
	git(t, work, "clone", "--quiet", "file://"+dir, "w")
	data, err := os.ReadFile(filepath.Join(work, "w", "src", "pkg", "b.go")) //nolint:gosec // G304: a test reading the clone it made
	if err != nil || string(data) != "package pkg // b\n" {
		t.Errorf("checked out b.go = %q, %v", data, err)
	}
}

// TestRewriteFollowsRefs checks that a second write moves and deletes refs and
// adds only the new objects.
func TestRewriteFollowsRefs(t *testing.T) {
	needGit(t)
	s := world(t)
	dir := t.TempDir()
	if err := gitrepo.Write(dir, snapshot(s)); err != nil {
		t.Fatal(err)
	}
	before := files(t, dir)

	s.DeleteBranch("feature")
	main, _ := s.Tip("main")
	cs, err := s.PlanPush("next", "main", false, []gitmodel.CommitSpec{{Message: "next", Author: sig("Dan", main.Committer.When), Committer: sig("Dan", main.Committer.When),
		Changes: []gitmodel.Change{{Path: "README.md", Delete: true}}}})
	if err != nil {
		t.Fatal(err)
	}
	s.Add(cs[0])
	s.SetBranch("next", cs[0].SHA)
	snap := snapshot(s)
	snap.Head = "next"
	if err := gitrepo.Write(dir, snap); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "fsck", "--full", "--strict")
	if got, want := git(t, dir, "for-each-ref", "--format=%(refname) %(objectname)"), "refs/heads/main "+main.SHA+"\nrefs/heads/next "+cs[0].SHA+"\n"; got != want {
		t.Errorf("refs:\n%s\nwant:\n%s", got, want)
	}
	if got := strings.TrimSpace(git(t, dir, "symbolic-ref", "HEAD")); got != "refs/heads/next" {
		t.Errorf("HEAD = %s", got)
	}
	after := files(t, dir)
	for name, data := range before {
		if strings.HasPrefix(name, "objects/") && !bytes.Equal(after[name], data) {
			t.Errorf("object %s changed or went", name)
		}
	}
	added := 0
	for name := range after {
		if _, ok := before[name]; !ok && strings.HasPrefix(name, "objects/") {
			added++
		}
	}
	if added != 2 { // the new commit and its tree; its blobs are all known
		t.Errorf("%d objects added, want 2", added)
	}
}

// TestEmptyRepository checks a repository with no commits: HEAD names a
// branch that doesn't exist yet, as on GitHub, and git clones it as empty.
func TestEmptyRepository(t *testing.T) {
	needGit(t)
	dir := t.TempDir()
	if err := gitrepo.Write(dir, gitrepo.Snapshot{Head: "trunk"}); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "fsck", "--strict")
	work := t.TempDir()
	git(t, work, "clone", "--quiet", "file://"+dir, "w")
	if got := git(t, filepath.Join(work, "w"), "for-each-ref"); got != "" {
		t.Errorf("an empty clone has refs: %q", got)
	}
}

// TestWriteIsDeterministic checks that the same snapshot writes the same bytes.
func TestWriteIsDeterministic(t *testing.T) {
	s := world(t)
	a, b := t.TempDir(), t.TempDir()
	for _, d := range []string{a, b} {
		if err := gitrepo.Write(d, snapshot(s)); err != nil {
			t.Fatal(err)
		}
	}
	fa, fb := files(t, a), files(t, b)
	if len(fa) != len(fb) {
		t.Fatalf("%d files and %d", len(fa), len(fb))
	}
	for name, data := range fa {
		if !bytes.Equal(fb[name], data) {
			t.Errorf("%s differs", name)
		}
	}
}

func TestSnapshotIsChecked(t *testing.T) {
	s := world(t)
	main, _ := s.Tip("main")
	snap := snapshot(s)
	for name, bad := range map[string]gitrepo.Snapshot{
		"ref to an unknown commit": {Head: "main", Refs: []gitrepo.Ref{{Name: "refs/heads/main", SHA: strings.Repeat("a", 40)}}},
		"bad ref name":             {Head: "main", Refs: []gitrepo.Ref{{Name: "refs/heads/a..b", SHA: main.SHA}}, Commits: snap.Commits},
		"not under refs":           {Head: "main", Refs: []gitrepo.Ref{{Name: "HEADS/main", SHA: main.SHA}}, Commits: snap.Commits},
		"ref twice":                {Head: "main", Refs: []gitrepo.Ref{{Name: "refs/heads/x", SHA: main.SHA}, {Name: "refs/heads/x", SHA: main.SHA}}, Commits: snap.Commits},
		"bad head":                 {Head: "a b", Commits: snap.Commits},
	} {
		if err := gitrepo.Write(t.TempDir(), bad); !errors.Is(err, gitrepo.ErrSnapshot) {
			t.Errorf("%s: got %v, want ErrSnapshot", name, err)
		}
	}
}

// rawDate is a date as git's --date=raw writes it: Unix seconds and the zone
// as an offset, +0000 for UTC. Raw, unlike %aI, is the same in every git
// version (2.54 writes UTC as Z in %aI, older versions +00:00).
func rawDate(t time.Time) string { return strconv.FormatInt(t.Unix(), 10) + " " + t.Format("-0700") }

// files reads every file in a repository, by path relative to it.
func files(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path) //nolint:gosec // G304: a test reading the repository it wrote
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		rel, _ := filepath.Rel(dir, path)
		out[filepath.ToSlash(rel)] = data
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestModesAndObjectCommits checks that git reads back what the old model
// couldn't write: an executable, a symlink, a submodule, and a commit made
// from a client's objects, with a signature header, an exact message and an
// empty directory.
func TestModesAndObjectCommits(t *testing.T) {
	needGit(t)
	s := gitmodel.NewStore()
	t0 := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	pinned := strings.Repeat("1", 40)
	cs, err := s.PlanPush("main", "", false, []gitmodel.CommitSpec{{Message: "modes", Author: sig("Alice", t0), Committer: sig("Alice", t0),
		Changes: []gitmodel.Change{
			{Path: "run.sh", Content: "#!/bin/sh\n", Mode: gitmodel.ModeExec},
			{Path: "latest", Content: "run.sh", Mode: gitmodel.ModeSymlink},
			{Path: "vendor/lib", Content: pinned, Mode: gitmodel.ModeGitlink},
		}}})
	if err != nil {
		t.Fatal(err)
	}
	s.Add(cs[0])
	empty := gitmodel.NewObject(gitmodel.KindTree, nil)
	body, err := gitmodel.EncodeTree([]gitmodel.TreeEntry{{Mode: gitmodel.ModeTree, Name: "empty", SHA: empty.SHA}})
	if err != nil {
		t.Fatal(err)
	}
	root := gitmodel.NewObject(gitmodel.KindTree, body)
	for _, o := range []gitmodel.Object{empty, root} {
		if err := s.PutObject(o); err != nil {
			t.Fatal(err)
		}
	}
	co := gitmodel.CommitObject{Tree: root.SHA, Parents: []string{cs[0].SHA}, Author: sig("Bob", t0), Committer: sig("Bob", t0),
		Extra: []gitmodel.Header{{Key: "gpgsig", Value: "-----BEGIN PGP SIGNATURE-----\n\nabc\n-----END PGP SIGNATURE-----"}}, Message: "exact\n\n"}
	raw, err := s.CommitFromObject(co.Encode())
	if err != nil {
		t.Fatal(err)
	}
	s.Add(raw)
	s.SetBranch("main", raw.SHA)
	s.SetBranch("modes", cs[0].SHA)
	dir := t.TempDir()
	if err := gitrepo.Write(dir, snapshot(s)); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "fsck", "--full", "--strict", "--no-dangling")
	want := "120000 blob " + gitmodel.BlobSHA("run.sh") + "\tlatest\n100755 blob " + gitmodel.BlobSHA("#!/bin/sh\n") + "\trun.sh\n160000 commit " + pinned + "\tvendor/lib\n"
	if got := git(t, dir, "ls-tree", "-r", cs[0].SHA); got != want {
		t.Errorf("modes:\n%s\nwant:\n%s", got, want)
	}
	if got := git(t, dir, "cat-file", "commit", raw.SHA); got != string(co.Encode()) {
		t.Errorf("object commit:\n%q\nwant:\n%q", got, co.Encode())
	}
	if got := git(t, dir, "ls-tree", "-d", raw.SHA); got != "040000 tree "+empty.SHA+"\tempty\n" {
		t.Errorf("object commit's tree: %q", got)
	}
}
