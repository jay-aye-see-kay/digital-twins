package gitserve_test

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// merger is bob, who merges branches with git into the head of an open pull request
// of acme/ops, topic, whose test merge the twin has put on its disk.
type merger struct {
	g   *gitTwin
	w   string
	env []string
}

func (m merger) git(args ...string) string {
	m.g.t.Helper()
	return strings.TrimSpace(mustGitEnv(m.g.t, m.w, m.env, args...))
}

// commit adds or changes a file on a branch, made at the commit from if it isn't there.
func (m merger) commit(branch, from, path, content string) {
	m.g.t.Helper()
	if _, err := gitWith(m.g.t, m.w, m.env, "checkout", "--quiet", branch); err != nil {
		m.git("checkout", "--quiet", "-b", branch, from)
	}
	writeFile(m.g.t, filepath.Join(m.w, path), content, 0o644)
	m.git("add", "-A")
	m.git("commit", "--quiet", "-m", "Write "+path+" on "+branch)
}

// merge merges branches into topic, whatever git's configuration says of how.
func (m merger) merge(args ...string) {
	m.g.t.Helper()
	m.git("checkout", "--quiet", "topic")
	m.git(append([]string{"merge", "--quiet", "--no-ff", "-m", "Merge into topic"}, args...)...)
}

// newMerger opens the pull request, topic into main, with both a commit past where
// they part.
func newMerger(t *testing.T) merger {
	t.Helper()
	gittest.Require(t)
	g := newGitTwin(t)
	w := g.work("acme/ops", world.Token(world.Bob))
	m := merger{g, w, pushEnv(w)}
	m.commit("topic", "origin/main", "topic.txt", "topic\n")
	m.commit("main", "origin/main", "main.txt", "main\n")
	m.git("push", "--quiet", "origin", "topic", "main")
	body, err := json.Marshal(map[string]string{"title": "Topic", "head": "topic", "base": "main"})
	if err != nil {
		t.Fatal(err)
	}
	if status, answer := g.do(http.MethodPost, "/repos/acme/ops/pulls", world.Token(world.Bob), body); status != http.StatusCreated {
		t.Fatalf("open the pull request: %d %v", status, answer)
	}
	m.git("fetch", "--quiet") // the twin writes the test merge
	return m
}

// reads checks that a branch reads over REST, GraphQL and in a fresh clone as in git.
func (m merger) reads(branch string) {
	t := m.g.t
	t.Helper()
	bob := world.Token(world.Bob)
	sha := m.git("rev-parse", branch)
	wantParents := strings.Fields(m.git("log", "-1", "--format=%P", branch))
	wantTree := strings.Split(m.git("ls-tree", "-r", "-t", branch), "\n")
	for i, line := range wantTree {
		wantTree[i] = strings.Replace(line, "\t", " ", 1)
	}
	slices.Sort(wantTree)

	c := m.g.rest("/repos/acme/ops/git/commits/"+str(m.g.rest("/repos/acme/ops/branches/"+branch, bob), "commit", "sha"), bob)
	parents := each(list(c, "parents"), "sha")
	if str(c, "sha") != sha || !slices.Equal(parents, wantParents) {
		t.Errorf("REST has %s at %s of %v, git at %s of %v", branch, str(c, "sha"), parents, sha, wantParents)
	}
	tree := each(list(m.g.rest("/repos/acme/ops/git/trees/"+sha+"?recursive=1", bob), "tree"), "mode", "type", "sha", "path")
	slices.Sort(tree)
	if !slices.Equal(tree, wantTree) {
		t.Errorf("REST's tree of %s:\n%s\ngit's:\n%s", branch, strings.Join(tree, "\n"), strings.Join(wantTree, "\n"))
	}
	data := m.g.gql(`{ repository(owner: "acme", name: "ops") { ref(qualifiedName: "refs/heads/`+branch+`") { target { oid
		... on Commit { tree { oid } parents(first: 10) { nodes { oid } } } } } } }`, bob)
	parents = each(list(data, "repository", "ref", "target", "parents", "nodes"), "oid")
	if got := str(data, "repository", "ref", "target", "oid"); got != sha || !slices.Equal(parents, wantParents) ||
		str(data, "repository", "ref", "target", "tree", "oid") != m.git("rev-parse", branch+"^{tree}") {
		t.Errorf("GraphQL has %s as %v, git at %s of %v", branch, data, sha, wantParents)
	}
	dir := m.g.mirror("acme/ops", bob)
	mustGit(t, dir, "fsck", "--strict")
	if got := refs(t, dir)["refs/heads/"+branch]; got != sha {
		t.Errorf("a clone has %s at %s, git at %s", branch, got, sha)
	}
}

// each is some keys of each object of a list, side by side.
func each(objects []any, keys ...string) []string {
	out := make([]string, len(objects))
	for i, o := range objects {
		values := make([]string, len(keys))
		for j, k := range keys {
			values[j] = str(o, k)
		}
		out[i] = strings.Join(values, " ")
	}
	return out
}

// merges are the ways to make topic a merge, by name.
func merges() map[string]func(m merger) {
	return map[string]func(m merger){
		"two parents": func(m merger) { m.merge("main") },
		"after the base moved on": func(m merger) {
			m.commit("main", "", "later.txt", "later\n")
			m.git("push", "--quiet", "origin", "main")
			m.git("fetch", "--quiet")
			m.merge("main~1") // the first test merge's tree, which no ref has now
		},
		"the test merge itself": func(m merger) {
			m.git("fetch", "--quiet", "origin", "refs/pull/*/merge:refs/test/*")
			m.git("checkout", "--quiet", "topic")
			m.git("merge", "--quiet", "--ff-only", m.git("for-each-ref", "--contains", "topic", "--format=%(refname)", "refs/test"))
		},
		"a commit on the test merge": func(m merger) {
			m.git("fetch", "--quiet", "origin", "refs/pull/*/merge:refs/test/*")
			m.git("checkout", "--quiet", "topic")
			m.git("merge", "--quiet", "--ff-only", m.git("for-each-ref", "--contains", "topic", "--format=%(refname)", "refs/test"))
			m.commit("topic", "", "more.txt", "more\n")
		},
		"an octopus": func(m merger) {
			m.commit("left", "main", "left.txt", "left\n")
			m.commit("right", "main", "right.txt", "right\n")
			m.merge("left", "right")
		},
		"one that changes nothing": func(m merger) { m.merge("-s", "ours", "main") },
		"a submodule": func(m merger) {
			m.git("checkout", "--quiet", "main")
			writeFile(m.g.t, filepath.Join(m.w, ".gitmodules"), "[submodule \"lib\"]\n\tpath = lib\n\turl = https://example.test/lib.git\n", 0o644)
			m.git("add", ".gitmodules")
			m.git("update-index", "--add", "--cacheinfo", "160000,"+strings.Repeat("ab", 20)+",lib")
			m.git("commit", "--quiet", "-m", "Add lib")
			m.git("push", "--quiet", "origin", "main")
			m.merge("main")
		},
		"a mode": func(m merger) {
			m.git("checkout", "--quiet", "main")
			m.git("update-index", "--chmod=+x", "main.txt")
			m.git("commit", "--quiet", "-m", "Make it run")
			m.git("reset", "--quiet", "--hard")
			m.git("push", "--quiet", "origin", "main")
			m.merge("main")
		},
		"a criss-cross": func(m merger) {
			m.git("branch", "before", "topic")
			m.git("checkout", "--quiet", "main")
			m.git("merge", "--quiet", "--no-ff", "-m", "Merge topic", "topic")
			m.git("branch", "crossed", "main~1")
			m.merge("crossed") // each now has the other's tip, merged its own way
			m.commit("topic", "", "topic.txt", "topic, again\n")
			m.commit("main", "", "main.txt", "main, again\n")
			m.git("push", "--quiet", "origin", "main", "topic")
			m.merge("main")
			if n := len(strings.Fields(m.git("merge-base", "--all", "main~1", "topic~1"))); n != 2 {
				m.g.t.Errorf("%d merge bases, want the criss-cross's 2", n)
			}
		},
	}
}

// TestPushMerges (card 328): what git merges into an open pull request's head can be
// pushed, and reads the same everywhere. The first is the tree of the pull request's
// own test merge, which the repository on disk has and no write brought.
func TestPushMerges(t *testing.T) {
	t.Parallel()
	for name, does := range merges() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMerger(t)
			does(m)
			m.git("push", "--quiet", "origin", "topic")
			m.reads("topic")
			// And again: nothing of it was lost with the push's directory.
			m.commit("topic", "", "after.txt", "after\n")
			m.git("push", "--quiet", "origin", "topic")
			m.reads("topic")
		})
	}
}
