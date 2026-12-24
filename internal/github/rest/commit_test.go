package rest

import (
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// A repository's commits over REST (card 109), on the base world's
// acme/api, whose fix-typo branch changes README.md. The rules are
// git-rest's (captured 303 to 323).

// TestCommitReads: the history and its filters, one commit, the branches a
// commit heads, and comparisons with their 404s.
func TestCommitReads(t *testing.T) {
	f := readBase(t)
	all := f.get(world.Dana, "/repos/acme/api/commits?per_page=100")
	wantStatus(t, all, http.StatusOK, "")
	commits := all.list(t)
	if len(commits) < 3 {
		t.Fatalf("acme/api's history: %d commits", len(commits))
	}
	tip := str(t, commits[0], "sha")

	// The path filter keeps only commits that change it, in order.
	readme := f.get(world.Dana, "/repos/acme/api/commits?per_page=100&path=README.md").list(t)
	if len(readme) == 0 || len(readme) >= len(commits) {
		t.Errorf("README.md's history: %d of %d commits", len(readme), len(commits))
	}
	// A since that isn't a time is GitHub's to say; the twin says it can't.
	wantStatus(t, f.get(world.Dana, "/repos/acme/api/commits?since=yesterday"), http.StatusNotImplemented,
		"not implemented: GitHub's answer to a since or until that isn't an RFC 3339 time")

	// One commit, by branch or SHA, with its files and stats.
	one := f.get(world.Dana, "/repos/acme/api/commits/main")
	wantStatus(t, one, http.StatusOK, "")
	if c := one.object(t); c["sha"] != tip || c["files"] == nil || sub(t, c, "stats")["total"] == nil {
		t.Errorf("main's commit: %s", one.Raw)
	}
	wantStatus(t, f.get(world.Dana, "/repos/acme/api/commits/no-such-branch"), http.StatusUnprocessableEntity,
		"No commit found for SHA: no-such-branch")
	// The SHA alone, as text.
	if r := f.get(world.Dana, "/repos/acme/api/commits/main", "Accept", "application/vnd.github.sha"); r.Status != http.StatusOK || r.Raw != tip {
		t.Errorf("main's SHA: %d %q", r.Status, r.Raw)
	}

	// The branches a commit heads: main's tip heads main.
	heads := f.get(world.Dana, "/repos/acme/api/commits/"+tip+"/branches-where-head")
	wantStatus(t, heads, http.StatusOK, "")
	found := false
	for _, b := range heads.list(t) {
		found = found || b["name"] == "main"
	}
	if !found {
		t.Errorf("the branches %s heads: %s", tip, heads.Raw)
	}

	// Comparisons: a branch with itself, a branch and its pull request's
	// branch, and an end that isn't there, which is a 404.
	same := f.get(world.Dana, "/repos/acme/api/compare/main...main").object(t)
	if same["status"] != "identical" || same["ahead_by"] != 0.0 || same["behind_by"] != 0.0 {
		t.Errorf("main...main: %v", same)
	}
	cmp := f.get(world.Dana, "/repos/acme/api/compare/main...fix-typo")
	wantStatus(t, cmp, http.StatusOK, "")
	c := cmp.object(t)
	listed, _ := c["commits"].([]any)
	if ahead, _ := c["ahead_by"].(float64); c["status"] == "identical" || len(listed) != int(ahead) {
		t.Errorf("main...fix-typo: status %v, ahead_by %v, %d commits", c["status"], c["ahead_by"], len(listed))
	}
	diff := f.get(world.Dana, "/repos/acme/api/compare/main...fix-typo", "Accept", "application/vnd.github.diff")
	if diff.Status != http.StatusOK || (c["ahead_by"] != 0.0 && !strings.HasPrefix(diff.Raw, "diff --git ")) {
		t.Errorf("main...fix-typo's diff: %d %.200s", diff.Status, diff.Raw)
	}
	wantStatus(t, f.get(world.Dana, "/repos/acme/api/compare/main...no-such-branch"), http.StatusNotFound, "Not Found")
	// A revision expression is refused by name, not answered as an end that
	// isn't there: GitHub is believed to resolve it.
	for _, basehead := range []string{"main~1...main", "main...fix-typo%5E"} {
		wantStatus(t, f.get(world.Dana, "/repos/acme/api/compare/"+basehead), http.StatusNotImplemented,
			"not implemented: a comparison of a revision expression (~, ^)")
	}
}
