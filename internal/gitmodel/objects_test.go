package gitmodel_test

import (
	"crypto/sha1"
	"encoding/hex"
	"strconv"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// TestObjectsAreTheHashedBytes checks that Objects yields bytes that hash to
// the IDs the commit reports, that the commit comes last, and that every
// object a tree or commit names was yielded before it.
func TestObjectsAreTheHashedBytes(t *testing.T) {
	t.Parallel()
	s := gitmodel.NewStore()
	cs := record(t, s, "main", "", false,
		spec("Alice", day(1), "first", "README.md", "# hi\n", "src/a/b.go", "package b\n", "src/c.go", "package c\n", "same.txt", "package c\n"),
		spec("Alice", day(2), "second", "src/a/b.go", "package b // 2\n"))
	for _, c := range cs {
		seen := map[string]bool{}
		var last gitmodel.Object
		for o := range c.Objects {
			h := sha1.New()
			h.Write([]byte(o.Kind + " " + strconv.Itoa(len(o.Body)) + "\x00"))
			h.Write(o.Body)
			if got := hex.EncodeToString(h.Sum(nil)); got != o.SHA {
				t.Errorf("%s %s hashes to %s", o.Kind, o.SHA, got)
			}
			if o.Kind == "tree" {
				for _, sha := range treeEntries(t, o.Body) {
					if !seen[sha] {
						t.Errorf("tree %s names %s before it was yielded", o.SHA, sha)
					}
				}
			}
			seen[o.SHA] = true
			last = o
		}
		if last.Kind != "commit" || last.SHA != c.SHA {
			t.Errorf("last object is %s %s, want the commit %s", last.Kind, last.SHA, c.SHA)
		}
		if !seen[c.Tree] {
			t.Errorf("commit %s's tree %s wasn't yielded", c.SHA, c.Tree)
		}
	}
}

// TestObjectsStops checks that Objects stops when told to.
func TestObjectsStops(t *testing.T) {
	t.Parallel()
	s := gitmodel.NewStore()
	cs := record(t, s, "main", "", false, spec("Alice", day(1), "first", "a", "1", "b/c", "2"))
	n := 0
	for range cs[0].Objects {
		n++
		if n == 2 {
			break
		}
	}
	if n != 2 {
		t.Fatalf("got %d objects, want to stop at 2", n)
	}
}

// treeEntries is the IDs a tree's body names.
func treeEntries(t *testing.T, body []byte) []string {
	t.Helper()
	var out []string
	for len(body) > 0 {
		nul := -1
		for i, b := range body {
			if b == 0 {
				nul = i
				break
			}
		}
		if nul < 0 || len(body) < nul+21 {
			t.Fatalf("malformed tree")
		}
		out = append(out, hex.EncodeToString(body[nul+1:nul+21]))
		body = body[nul+21:]
	}
	return out
}
