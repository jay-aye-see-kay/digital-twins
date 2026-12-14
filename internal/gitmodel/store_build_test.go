package gitmodel_test

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// The trees GitHub made in the git-rest capture (2026-12-03, steps 93 to 97):
// their entries and the SHAs it answered.
const (
	ghReadme   = "ce836e496d0bc8d6ba541d8adb54c06bd1554e2e"
	ghBin      = "31e608648b097abeeae5708b175b2638af0a598f"
	ghDocs     = "3a664852f7a3c9d900fcfa5e0d3f7132fc26e628"
	ghLink     = "3d649635da1d4e8cc38cc34f8a86da7481e92140"
	ghWithLink = "6996ac6b9b017924bff2604a471f8d511cdba27a"
	ghNoLink   = "d5132c4410995212e1beaa31174ecf30bb154e1b"
	ghOnly     = "029e95124e8adcff9865ff8e133367d6b8f8d06d"
	ghZBin     = "b43761b27df02a0c6c305120d37445368d1ac5e1"
	ghNested   = "8c7cf75ef7e6abcd30d13e138b3b5c9ea14988d6"
)

// TestBuildTreeMatchesGitHub checks the trees BuildTree makes against the
// ones GitHub made from the same requests.
func TestBuildTreeMatchesGitHub(t *testing.T) {
	t.Parallel()
	s := gitmodel.NewStore()
	only, objs, err := s.BuildTree("", []gitmodel.TreeChange{{Path: "only.txt", Mode: gitmodel.ModeFile, Content: new("x\n")}})
	if err != nil || only != ghOnly {
		t.Fatalf("one inline file: %s, %v; GitHub made %s", only, err, ghOnly)
	}
	if len(objs) != 2 || objs[0].Kind != gitmodel.KindBlob || objs[1].SHA != ghOnly {
		t.Errorf("one inline file made %v, want its blob then its tree", objs)
	}
	nested, _, err := s.BuildTree("", []gitmodel.TreeChange{
		{Path: "d", Mode: gitmodel.ModeTree, SHA: ghOnly},
		{Path: "z.bin", Mode: gitmodel.ModeFile, SHA: ghZBin},
		{Path: "a b.txt", Mode: gitmodel.ModeFile, Content: new("space in name\n")},
	})
	if err != nil || nested != ghNested {
		t.Errorf("a tree, a blob and a file: %s, %v; GitHub made %s", nested, err, ghNested)
	}
	body, err := gitmodel.EncodeTree([]gitmodel.TreeEntry{
		{Mode: gitmodel.ModeFile, Name: "README.md", SHA: ghReadme},
		{Mode: gitmodel.ModeTree, Name: "bin", SHA: ghBin},
		{Mode: gitmodel.ModeTree, Name: "docs", SHA: ghDocs},
		{Mode: gitmodel.ModeSymlink, Name: "link", SHA: ghLink},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.PutObject(gitmodel.NewObject(gitmodel.KindTree, body)); err != nil {
		t.Fatal(err)
	}
	got, objs, err := s.BuildTree(ghWithLink, []gitmodel.TreeChange{{Path: "link", Mode: gitmodel.ModeFile, Delete: true}})
	if err != nil || got != ghNoLink {
		t.Errorf("deleting link from %s: %s, %v; GitHub made %s", ghWithLink, got, err, ghNoLink)
	}
	if len(objs) != 1 {
		t.Errorf("deleting one entry made %d objects, want the one tree", len(objs))
	}
}

// TestBuildTreeNests checks that a path makes its directories, keeps the
// rest of a base directory, and drops a directory its last file leaves.
func TestBuildTreeNests(t *testing.T) {
	t.Parallel()
	s := gitmodel.NewStore()
	base, objs, err := s.BuildTree("", []gitmodel.TreeChange{
		{Path: "a/b/c.txt", Mode: gitmodel.ModeFile, Content: new("c\n")},
		{Path: "a/keep.txt", Mode: gitmodel.ModeFile, Content: new("k\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range objs {
		if err := s.PutObject(o); err != nil {
			t.Fatal(err)
		}
	}
	want, _, err := s.BuildTree("", []gitmodel.TreeChange{{Path: "a/keep.txt", Mode: gitmodel.ModeFile, Content: new("k\n")}})
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := s.BuildTree(base, []gitmodel.TreeChange{{Path: "a/b/c.txt", Mode: gitmodel.ModeFile, Delete: true}})
	if err != nil || got != want {
		t.Errorf("deleting a/b's only file: %s, %v; want a/b gone (%s)", got, err, want)
	}
	empty, _, err := s.BuildTree(base, []gitmodel.TreeChange{
		{Path: "a/b/c.txt", Delete: true}, {Path: "a/keep.txt", Delete: true},
	})
	if err != nil || empty != gitmodel.EmptyTreeSHA {
		t.Errorf("deleting every file: %s, %v; want the empty tree", empty, err)
	}
	if _, _, err := s.BuildTree(ghOnly, nil); err == nil {
		t.Error("a base tree the store doesn't have was taken")
	}
	if _, _, err := s.BuildTree("", []gitmodel.TreeChange{{Path: "../x", Mode: gitmodel.ModeFile, Content: new("")}}); err == nil {
		t.Error("a path out of the tree was taken")
	}
}
