package gitmodel_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// TestWalksMatchWholeHistories asks a store what is reachable from what in random
// histories, and compares with the sets of everything behind each commit. A clone made on
// the way is asked too, after the store went on without it.
func TestWalksMatchWholeHistories(t *testing.T) {
	t.Parallel()
	r := rng.New(333)
	for world := range 90 {
		s := gitmodel.NewStore()
		behind := map[string]map[string]bool{}
		commits := 5 + r.IntN(40)*(1+world%3)
		shas := make([]string, 0, commits)
		check := func(s *gitmodel.Store, shas []string, asked int) {
			for range asked {
				a, b, c := shas[r.IntN(len(shas))], shas[r.IntN(len(shas))], shas[r.IntN(len(shas))]
				checkWalks(t, s, behind, a, b, c)
			}
		}
		var clone *gitmodel.Store
		var had []string
		for n := range commits {
			who := gitmodel.Signature{Name: "a", Email: "a", When: time.Date(2025, 1, 1, 0, 0, r.IntN(30), 0, time.UTC)}
			var parents []string
			of := r.IntN(4) // none, one or several, anywhere behind
			if world%3 > 0 && r.IntN(12) > 0 {
				of = 1 // long lines, that part and seldom meet
			}
			for range min(n, of) {
				if p := shas[max(0, len(shas)-1-r.IntN(2+6*r.IntN(2)))]; !slices.Contains(parents, p) {
					parents = append(parents, p)
				}
			}
			c := commitOn(t, s, parents, who, fmt.Sprint("commit ", n))
			s.Add(c)
			shas = append(shas, c.SHA)
			behind[c.SHA] = map[string]bool{c.SHA: true}
			for _, p := range parents {
				maps.Copy(behind[c.SHA], behind[p])
			}
			if n == 3 {
				clone, had = s.Clone(), slices.Clone(shas)
			}
			check(s, shas, 3)
		}
		check(s, shas, 40)
		if clone != nil {
			check(clone, had, 10)
			if got := clone.Commits(); !slices.Equal(got, slices.Sorted(slices.Values(had))) {
				t.Fatalf("a clone has %v, want what the store had: %v", got, had)
			}
		}
	}
}

// commitOn is a commit with these parents, made from its bytes: no push makes one of
// several.
func commitOn(t *testing.T, s *gitmodel.Store, parents []string, who gitmodel.Signature, message string) *gitmodel.Commit {
	t.Helper()
	blob := gitmodel.NewObject(gitmodel.KindBlob, []byte(message))
	if err := s.PutObject(blob); err != nil {
		t.Fatal(err)
	}
	tree, objs, err := s.BuildTree("", []gitmodel.TreeChange{{Path: "a", Mode: gitmodel.ModeFile, SHA: blob.SHA}})
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range objs {
		if err := s.PutObject(o); err != nil {
			t.Fatal(err)
		}
	}
	c, err := s.CommitFromObject(gitmodel.CommitObject{Tree: tree, Parents: parents, Author: who, Committer: who, Message: message}.Encode())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func checkWalks(t *testing.T, s *gitmodel.Store, behind map[string]map[string]bool, a, b, c string) {
	t.Helper()
	if got, want := s.IsAncestor(a, b), behind[b][a]; got != want {
		t.Fatalf("IsAncestor(%s, %s) = %t, want %t", a, b, got, want)
	}
	only := maps.Clone(behind[a])
	for _, not := range []string{b, c} {
		maps.DeleteFunc(only, func(sha string, _ bool) bool { return behind[not][sha] })
	}
	if got := s.Missing(a, []string{b, c}); !maps.Equal(got, only) {
		t.Fatalf("Missing(%s, %s, %s) = %v, want %v", a, b, c, got, only)
	}
	between := maps.Clone(behind[a])
	maps.DeleteFunc(between, func(sha string, _ bool) bool { return behind[b][sha] })
	if got := s.Between(b, a); len(got) != len(between) || slices.ContainsFunc(got, func(sha string) bool { return !between[sha] }) {
		t.Fatalf("Between(%s, %s) = %v, want %v", b, a, got, between)
	}
	var best []string // of the common ancestors, those behind no other
	for sha := range behind[a] {
		if behind[b][sha] {
			best = append(best, sha)
		}
	}
	best = slices.DeleteFunc(slices.Clone(best), func(sha string) bool {
		return slices.ContainsFunc(best, func(other string) bool { return other != sha && behind[other][sha] })
	})
	at := func(sha string) time.Time { c, _ := s.Commit(sha); return c.Committer.When }
	want := ""
	if len(best) > 0 {
		want = slices.MinFunc(best, func(x, y string) int {
			if c := at(y).Compare(at(x)); c != 0 {
				return c
			}
			return strings.Compare(x, y)
		})
	}
	if got, ok := s.MergeBase(a, b); got != want || ok != (want != "") {
		t.Fatalf("MergeBase(%s, %s) = %q, want %q of %v", a, b, got, want, best)
	}
}
