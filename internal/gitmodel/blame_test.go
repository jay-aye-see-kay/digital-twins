package gitmodel_test

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// TestBlameMatchesGit checks Blame against `git blame --porcelain` on random
// histories: edits on two branches, merges of them, renames with and
// without edits, and dates out of order.
func TestBlameMatchesGit(t *testing.T) {
	t.Parallel()
	for seed := range uint64(40) {
		t.Run(strconv.FormatUint(seed, 10), func(t *testing.T) {
			t.Parallel()
			blameHistory(t, rng.New(seed))
		})
	}
}

// blameHistory makes a random history in the twin and in git, and compares
// the blame of each file at each commit.
func blameHistory(t *testing.T, r *rng.Source) {
	t.Helper()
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
	when := time.Date(2025, 5, 1, 12, 0, 0, 0, time.UTC)
	tick := func() time.Time {
		// Mostly forward, sometimes back or a tie.
		when = when.Add(time.Duration(r.IntN(5)-1) * time.Hour)
		return when
	}
	add(record(t, s, "main", "", false, spec("a", tick(), "root", "f", randomFile(r), "k", randomFile(r)))[0])
	add(record(t, s, "topic", "main", false, spec("a", tick(), "t0", "k", editFile(r, randomFile(r))))[0])
	for i := range 12 {
		if c := blameStep(t, s, r, fmt.Sprintf("c%d", i), tick()); c != nil {
			add(c)
		}
	}
	for _, sha := range s.Commits() {
		c, _ := s.Commit(sha)
		for path := range c.Files {
			want := gitBlame(g, gitOf[sha], path)
			got := s.Blame(sha, path)
			for i := range got {
				got[i].Commit = gitOf[got[i].Commit]
			}
			if !slices.Equal(got, want) {
				t.Errorf("blame %s -- %s:\ntwin %v\ngit  %v", c.Message, path, got, want)
			}
		}
	}
}

// blameStep makes one random commit on a random branch: a merge of the
// other branch, a rename, or edits. It is nil if it made none.
func blameStep(t *testing.T, s *gitmodel.Store, r *rng.Source, msg string, at time.Time) *gitmodel.Commit {
	t.Helper()
	branch := []string{"main", "topic"}[r.IntN(2)]
	tip, _ := s.Tip(branch)
	sp := spec("a", at, msg)
	switch r.IntN(5) {
	case 0:
		return blameMerge(t, s, branch, at)
	case 1:
		sp.Changes = renameOne(r, tip.Files)
	default:
		for _, path := range slices.Sorted(maps.Keys(tip.Files)) {
			if r.IntN(2) == 0 {
				sp.Changes = append(sp.Changes, gitmodel.Change{Path: path, Content: editFile(r, tip.Files[path])})
			}
		}
	}
	if len(sp.Changes) == 0 {
		return nil
	}
	return record(t, s, branch, "", false, sp)[0]
}

// blameMerge merges the other branch into branch, if it merges cleanly.
func blameMerge(t *testing.T, s *gitmodel.Store, branch string, at time.Time) *gitmodel.Commit {
	t.Helper()
	other := map[string]string{"main": "topic", "topic": "main"}[branch]
	a, _ := s.Tip(branch)
	b, _ := s.Tip(other)
	if s.IsAncestor(b.SHA, a.SHA) {
		return nil
	}
	who := sig("m", at).Identity
	merged, conflicts, err := s.TestMergeCommit(a.SHA, b.SHA, who, who, at)
	if err != nil {
		t.Fatal(err)
	}
	if len(conflicts) > 0 {
		return nil
	}
	s.Add(merged)
	s.SetBranch(branch, merged.SHA)
	return merged
}

// renameOne renames one of the files, sometimes editing it too.
func renameOne(r *rng.Source, files map[string]string) []gitmodel.Change {
	paths := slices.Sorted(maps.Keys(files))
	from := paths[r.IntN(len(paths))]
	content := files[from]
	if r.IntN(2) == 0 {
		content = editFile(r, content)
	}
	to := from + "r"
	if _, ok := files[to]; ok || gitmodel.Lines(content) == nil {
		return nil
	}
	return []gitmodel.Change{{Path: from, Delete: true}, {Path: to, Content: content}}
}

// gitBlame is `git blame --porcelain`'s groups: each header with a line
// count starts one.
func gitBlame(g *gitRepo, sha, path string) []gitmodel.BlameRange {
	var out []gitmodel.BlameRange
	for line := range strings.SplitSeq(g.run(nil, "blame", "--porcelain", sha, "--", path), "\n") {
		f := strings.Fields(line)
		if len(f) != 4 || len(f[0]) != 40 {
			continue
		}
		start, _ := strconv.Atoi(f[2])
		n, _ := strconv.Atoi(f[3])
		out = append(out, gitmodel.BlameRange{Commit: f[0], StartingLine: start, EndingLine: start + n - 1})
	}
	return out
}
