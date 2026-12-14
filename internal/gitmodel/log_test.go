package gitmodel_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// TestLogMatchesGit checks Log against `git log` on the same history: a
// merge, dates out of order (a tip older than its parent), same-second ties,
// and paths a merge leaves alone.
func TestLogMatchesGit(t *testing.T) {
	t.Parallel()
	g := newGitRepo(t)
	s := gitmodel.NewStore()
	gitOf := map[string]string{}
	add := func(c *gitmodel.Commit) {
		parents := make([]string, 0, len(c.Parents))
		for _, p := range c.Parents {
			parents = append(parents, gitOf[p])
		}
		gitOf[c.SHA] = g.commit(c, parents)
	}
	push := func(branch, from string, sp gitmodel.CommitSpec) {
		add(record(t, s, branch, from, false, sp)[0])
	}
	tie := time.Date(2025, 5, 9, 12, 0, 0, 0, time.UTC)
	push("main", "", spec("a", day(1), "root", "f", "1\n", "dir/x", "1\n"))
	push("topic", "main", spec("a", day(3), "t1", "g", "1\n"))
	push("main", "", spec("a", day(2), "m1", "dir/x", "2\n"))
	push("topic", "", spec("a", tie, "t2", "g", "2\n"))
	push("main", "", spec("a", tie, "m2", "h", "1\n"))
	main, _ := s.Tip("main")
	topic, _ := s.Tip("topic")
	merged, _, err := s.TestMergeCommit(main.SHA, topic.SHA, sig("m", day(10)).Identity, sig("m", day(10)).Identity, day(10))
	if err != nil {
		t.Fatal(err)
	}
	s.Add(merged)
	add(merged)
	s.SetBranch("main", merged.SHA)
	// A tip committed before its parent.
	push("main", "", spec("a", day(1).Add(-time.Hour), "old", "f", "3\n"))
	tip, _ := s.Tip("main")
	for _, path := range []string{"", "f", "g", "h", "dir", "dir/x", "missing"} {
		args := []string{"log", "--format=%H", gitOf[tip.SHA]}
		if path != "" {
			args = append(args, "--", path)
		}
		want := strings.Fields(g.run(nil, args...))
		log := s.Log(tip.SHA, path)
		got := make([]string, 0, len(log))
		for _, sha := range log {
			got = append(got, gitOf[sha])
		}
		if !slices.Equal(got, want) {
			t.Errorf("log -- %q: twin %v, git %v", path, got, want)
		}
	}
}

func TestAbbreviated(t *testing.T) {
	t.Parallel()
	s := gitmodel.NewStore()
	c := record(t, s, "main", "", false, spec("a", day(1), "root", "f", "1\n"))[0]
	if got, ok := s.Abbreviated(c.SHA[:7]); !ok || got.SHA != c.SHA {
		t.Errorf("abbreviated %s: %v %v", c.SHA[:7], got, ok)
	}
	if got, ok := s.Abbreviated(strings.ToUpper(c.SHA[:7])); !ok || got.SHA != c.SHA {
		t.Errorf("upper case: %v %v", got, ok)
	}
	for _, bad := range []string{c.SHA[:3], c.SHA, "zzzzzzz", "main"} {
		if _, ok := s.Abbreviated(bad); ok {
			t.Errorf("%q named a commit", bad)
		}
	}
}
