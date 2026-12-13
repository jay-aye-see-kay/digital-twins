package gitmodel_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// hashObject asks git for the ID of an object of kind with body, writing it
// into the repository (git checks a tree's and a tag's form as it does).
func (g *gitRepo) hashObject(kind string, body []byte) string {
	g.t.Helper()
	cmd := exec.CommandContext(context.Background(), "git", "hash-object", "-w", "--stdin", "-t", kind) //nolint:gosec // G204: a test running git with arguments it chose
	cmd.Dir = g.dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + g.dir, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1"}
	cmd.Stdin = bytes.NewReader(body)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		g.t.Fatalf("git hash-object -t %s: %v\n%s", kind, err, errb.String())
	}
	return strings.TrimSpace(out.String())
}

// TestRawObjectsMatchGit checks that the twin's tree, commit and tag bodies
// hash to the IDs git gives them, for what the old model couldn't hold:
// binary blobs, every mode, extra commit headers, exact messages and
// annotated tags.
func TestRawObjectsMatchGit(t *testing.T) {
	t.Parallel()
	g := newGitRepo(t)
	blob := gitmodel.NewObject(gitmodel.KindBlob, []byte("\x00\x01\x02binary\xff"))
	if got := g.hashObject("blob", blob.Body); got != blob.SHA {
		t.Fatalf("binary blob: git says %s, twin %s", got, blob.SHA)
	}
	link := gitmodel.NewObject(gitmodel.KindBlob, []byte("../target"))
	g.hashObject("blob", link.Body)
	sub := gitmodel.NewObject(gitmodel.KindTree, nil) // the empty tree
	g.hashObject("tree", sub.Body)
	subBody, err := gitmodel.EncodeTree([]gitmodel.TreeEntry{{Mode: gitmodel.ModeFile, Name: "x", SHA: blob.SHA}})
	if err != nil {
		t.Fatal(err)
	}
	dir := gitmodel.NewObject(gitmodel.KindTree, subBody)
	if got := g.hashObject("tree", dir.Body); got != dir.SHA {
		t.Fatalf("subtree: git says %s, twin %s", got, dir.SHA)
	}
	entries := []gitmodel.TreeEntry{
		{Mode: gitmodel.ModeExec, Name: "run.sh", SHA: blob.SHA},
		{Mode: gitmodel.ModeSymlink, Name: "link", SHA: link.SHA},
		{Mode: gitmodel.ModeGitlink, Name: "vendor", SHA: "1111111111111111111111111111111111111111"},
		{Mode: gitmodel.ModeTree, Name: "a", SHA: dir.SHA},
		{Mode: gitmodel.ModeFile, Name: "a.txt", SHA: blob.SHA}, // sorts before the directory "a"
		{Mode: gitmodel.ModeFile, Name: "a-b", SHA: blob.SHA},
	}
	treeBody, err := gitmodel.EncodeTree(entries)
	if err != nil {
		t.Fatal(err)
	}
	tree := gitmodel.NewObject(gitmodel.KindTree, treeBody)
	if got := g.hashObject("tree", tree.Body); got != tree.SHA {
		t.Fatalf("tree: git says %s, twin %s", got, tree.SHA)
	}
	if ls := g.run(nil, "ls-tree", tree.SHA); !strings.Contains(ls, "160000 commit 1111111111111111111111111111111111111111\tvendor") {
		t.Errorf("git reads the tree as\n%s", ls)
	}
	parsed, err := gitmodel.ParseTree(tree.Body)
	if err != nil {
		t.Fatal(err)
	}
	if names := entryNames(parsed); names != "a-b a.txt a link run.sh vendor" {
		t.Errorf("parsed order %q, want git's", names)
	}
	checkCommitAndTag(t, g, tree.SHA)
}

// checkCommitAndTag checks a commit of tree with extra headers and an exact
// message, and an annotated tag of it, against git.
func checkCommitAndTag(t *testing.T, g *gitRepo, tree string) {
	t.Helper()
	when := time.Date(2001, 2, 3, 4, 5, 6, 0, time.FixedZone("", -(9*3600+30*60)))
	who := gitmodel.Signature{Name: "Ann", Email: "ann@example.com", When: when}
	commit := gitmodel.CommitObject{
		Tree: tree, Author: who, Committer: who,
		Extra:   []gitmodel.Header{{Key: "encoding", Value: "ISO-8859-1"}, {Key: "gpgsig", Value: "-----BEGIN PGP SIGNATURE-----\n\nabc\n-----END PGP SIGNATURE-----"}},
		Message: "subject\n\n\nbody with trailing blank lines\n\n\n",
	}
	co := gitmodel.NewObject(gitmodel.KindCommit, commit.Encode())
	if got := g.hashObject("commit", co.Body); got != co.SHA {
		t.Fatalf("commit: git says %s, twin %s", got, co.SHA)
	}
	if cat := g.run(nil, "cat-file", "commit", co.SHA); cat != string(co.Body) {
		t.Errorf("git's commit bytes differ:\n%q\n%q", cat, co.Body)
	}
	back, err := gitmodel.ParseCommit(co.Body)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(back.Encode(), co.Body) {
		t.Errorf("commit doesn't round-trip:\n%q\n%q", back.Encode(), co.Body)
	}

	tag := gitmodel.TagObject{Object: co.SHA, Type: "commit", Tag: "v1.0", Tagger: &who, Message: "release\n"}
	to := gitmodel.NewObject(gitmodel.KindTag, tag.Encode())
	if got := g.hashObject("tag", to.Body); got != to.SHA {
		t.Fatalf("tag: git says %s, twin %s", got, to.SHA)
	}
	tagBack, err := gitmodel.ParseTag(to.Body)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(tagBack.Encode(), to.Body) || tagBack.Tagger == nil || !tagBack.Tagger.When.Equal(when) {
		t.Errorf("tag doesn't round-trip: %+v", tagBack)
	}
}

func entryNames(es []gitmodel.TreeEntry) string {
	names := make([]string, len(es))
	for i, e := range es {
		names[i] = e.Name
	}
	return strings.Join(names, " ")
}

// TestRawObjectRefusals checks what can't be made into an object.
func TestRawObjectRefusals(t *testing.T) {
	t.Parallel()
	sha := strings.Repeat("a", 40)
	for _, es := range [][]gitmodel.TreeEntry{
		{{Mode: "100664", Name: "x", SHA: sha}},
		{{Mode: gitmodel.ModeFile, Name: "a/b", SHA: sha}},
		{{Mode: gitmodel.ModeFile, Name: "..", SHA: sha}},
		{{Mode: gitmodel.ModeFile, Name: "x", SHA: "abc"}},
		{{Mode: gitmodel.ModeFile, Name: "x", SHA: strings.Repeat("A", 40)}},
		{{Mode: gitmodel.ModeFile, Name: "x", SHA: sha}, {Mode: gitmodel.ModeExec, Name: "x", SHA: sha}},
		// sorted "a", "a-b", "a/": the two named "a" aren't neighbours
		{{Mode: gitmodel.ModeFile, Name: "a", SHA: sha}, {Mode: gitmodel.ModeFile, Name: "a-b", SHA: sha}, {Mode: gitmodel.ModeTree, Name: "a", SHA: sha}},
	} {
		if _, err := gitmodel.EncodeTree(es); !errors.Is(err, gitmodel.ErrObject) {
			t.Errorf("EncodeTree(%v) = %v, want ErrObject", es, err)
		}
	}
	for _, body := range []string{
		"",
		"parent " + sha + "\n",
		"tree " + sha + "\nauthor A <a> 1 +0000\n\nno committer",
		"tree " + sha + "\nauthor A <a> 1 +0000\ncommitter A <a> x +0000\n\n",
	} {
		if _, err := gitmodel.ParseCommit([]byte(body)); !errors.Is(err, gitmodel.ErrObject) {
			t.Errorf("ParseCommit(%q) = %v, want ErrObject", body, err)
		}
	}
	if _, err := gitmodel.ParseTag([]byte("type commit\ntag v\n\n")); !errors.Is(err, gitmodel.ErrObject) {
		t.Errorf("a tag without an object parsed: %v", err)
	}
	if m, ok := gitmodel.ParseMode("040000"); !ok || m != gitmodel.ModeTree || m.Padded() != "040000" {
		t.Errorf("040000 reads as %q", m)
	}
}
