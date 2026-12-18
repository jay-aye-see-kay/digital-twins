package gitmodel_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// A revert of a merge commit and of an ordinary commit, against git revert
// itself: the same commit, byte for byte (tree, parent, message, dates).
func TestRevertMatchesGit(t *testing.T) {
	t.Parallel()
	g := newGitRepo(t)
	m := newMergeWorld(t)
	ms := m.base
	ms.Method = gitmodel.MergeCommit
	cs, err := m.s.PlanMerge(ms)
	if err != nil {
		t.Fatal(err)
	}
	merge := cs[0]
	m.s.Add(merge)
	m.s.SetBranch("main", merge.SHA)
	later := record(t, m.s, "main", "", false, spec("dan", day(11), "later", "m", "m\nmore\n"))[0]

	shas := map[string]string{}
	for _, c := range []*gitmodel.Commit{m.root, m.topic[0], m.topic[1], m.mainMore, merge, later} {
		parents := make([]string, len(c.Parents))
		for i, p := range c.Parents {
			parents[i] = shas[p]
		}
		shas[c.SHA] = g.commit(c, parents)
		if shas[c.SHA] != c.SHA {
			t.Fatalf("%s: git %s, twin %s", c.Message, shas[c.SHA], c.SHA)
		}
	}

	who, gh := sig("erin", day(12)), sig("GitHub", day(12))
	for _, target := range []*gitmodel.Commit{merge, m.topic[0]} {
		rev, err := m.s.PlanRevert(gitmodel.RevertSpec{
			Commit: target.SHA, Onto: later.SHA, Message: gitmodel.RevertMessage(target), Author: who, Committer: gh,
		})
		if err != nil {
			t.Fatal(err)
		}
		g.run(nil, "reset", "--quiet", "--hard", later.SHA)
		args := []string{"revert", "--no-edit"}
		if len(target.Parents) > 1 {
			args = append(args, "-m", "1")
		}
		g.run([]string{
			"GIT_AUTHOR_NAME=" + who.Name, "GIT_AUTHOR_EMAIL=" + who.Email, "GIT_AUTHOR_DATE=" + gitDate(who.When),
			"GIT_COMMITTER_NAME=" + gh.Name, "GIT_COMMITTER_EMAIL=" + gh.Email, "GIT_COMMITTER_DATE=" + gitDate(gh.When),
		}, append(args, target.SHA)...)
		if got := strings.TrimSpace(g.run(nil, "rev-parse", "HEAD")); got != rev.SHA {
			t.Errorf("revert of %q: git %s, twin %s\n%s", target.Message, got, rev.SHA, g.run(nil, "cat-file", "-p", got))
		}
	}
}

func TestRevertRefusals(t *testing.T) {
	t.Parallel()
	m := newMergeWorld(t)
	who := sig("erin", day(12))
	revert := func(c, onto *gitmodel.Commit) error {
		if _, err := m.s.PlanRevert(gitmodel.RevertSpec{Commit: c.SHA, Onto: onto.SHA, Message: gitmodel.RevertMessage(c), Author: who, Committer: who}); err != nil {
			return fmt.Errorf("revert %s: %w", c.SHA, err)
		}
		return nil
	}
	// t1 changed a; reverting it on main, which never had it, changes nothing.
	if err := revert(m.topic[0], m.mainMore); !errors.Is(err, gitmodel.ErrNothingToRevert) {
		t.Errorf("nothing to revert: %v", err)
	}
	if err := revert(m.root, m.mainMore); !errors.Is(err, gitmodel.ErrBranch) {
		t.Errorf("root commit: %v", err)
	}
	// m1 added m; a later edit to m conflicts with taking it away.
	edited := record(t, m.s, "main", "", false, spec("dan", day(11), "edit", "m", "changed\n"))[0]
	if err := revert(m.mainMore, edited); !errors.Is(err, gitmodel.ErrConflict) {
		t.Errorf("conflict: %v", err)
	}
}
