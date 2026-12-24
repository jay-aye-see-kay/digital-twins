package rest

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Refs over REST (card 107), on the base world's acme/api: bob has write,
// dana read. The messages are git-rest's (captured).

// twoCommits are a pull request's first and last commits in acme/api: the
// first an ancestor of the last.
func (f *fixture) twoCommits(t *testing.T) (first, last string) {
	t.Helper()
	for n := 1; n < 30; n++ {
		r := f.get(world.Alice, fmt.Sprintf("/repos/acme/api/pulls/%d/commits", n))
		if r.Status != http.StatusOK {
			continue
		}
		if cs := r.list(t); len(cs) >= 2 {
			return str(t, cs[0], "sha"), str(t, cs[len(cs)-1], "sha")
		}
	}
	t.Fatal("no pull request in acme/api has two commits")
	return "", ""
}

// refsPath is acme/api's refs, where a ref is made and under which one is
// moved and deleted.
const refsPath = "/repos/acme/api/git/refs"

// TestGitRefReads: a ref, the 404s, and the lists of every ref.
func TestGitRefReads(t *testing.T) {
	f := readBase(t)
	main := f.get(world.Dana, "/repos/acme/api/git/ref/heads/main")
	wantStatus(t, main, http.StatusOK, "")
	m := main.object(t)
	if m["ref"] != "refs/heads/main" || !strings.HasSuffix(str(t, m, "url"), "/repos/acme/api/git/refs/heads/main") ||
		!strings.HasPrefix(str(t, m, "node_id"), "REF_") || sub(t, m, "object")["type"] != "commit" {
		t.Errorf("main: %s", main.Raw)
	}
	// Captured: git-rest 007 to 056, ties 002.
	if main.Header.Get("X-Poll-Interval") != "300" || main.Header.Get("Last-Modified") == "" {
		t.Errorf("main's headers: %v", main.Header)
	}
	for _, p := range []string{"heads/nope", "heads", "refs/heads/main"} {
		r := f.get(world.Dana, "/repos/acme/api/git/ref/"+p)
		wantStatus(t, r, http.StatusNotFound, "Not Found")
		if r.Header.Get("X-Poll-Interval") != "300" {
			t.Errorf("%s: no X-Poll-Interval", p)
		}
	}

	// Every ref: an empty prefix, and GET /git/refs (captured: git-rest 051
	// and 056, a repository with no pull requests), the pull requests' refs
	// among them (card 137: TestPullMergeRefs).
	for _, p := range []string{"/repos/acme/api/git/matching-refs/", refsPath} {
		r := f.get(world.Dana, p)
		wantStatus(t, r, http.StatusOK, "")
		if !strings.Contains(r.Raw, `"refs/pull/1/head"`) {
			t.Errorf("%s lists no refs/pull/1/head: %s", p, r.Raw)
		}
	}
}

// TestGitRefWrites: refs made, listed, moved and deleted, with every
// refusal.
func TestGitRefWrites(t *testing.T) {
	f := newBase(t)
	first, last := f.twoCommits(t)
	f.gitRefsMade(t, first)
	f.gitRefsListed(t)
	f.gitRefsMoved(t, first, last)
}

// gitRefsMade makes a nested branch, a tag and a note at first, and checks
// create-ref's refusals.
func (f *fixture) gitRefsMade(t *testing.T, first string) {
	t.Helper()
	const refs = refsPath
	// Made: a branch (nested), a tag, a note; 201 with its Location.
	r := f.send(http.MethodPost, world.Bob, refs, `{"ref":"refs/heads/rel/one","sha":"`+first+`"}`)
	wantStatus(t, r, http.StatusCreated, "")
	if o := r.object(t); r.Header.Get("Location") != o["url"] || !strings.HasSuffix(str(t, o, "url"), "/git/refs/heads/rel/one") {
		t.Errorf("created %s, Location %q", r.Raw, r.Header.Get("Location"))
	}
	wantStatus(t, f.send(http.MethodPost, world.Bob, refs, `{"ref":"refs/tags/v9","sha":"`+first+`"}`), http.StatusCreated, "")
	wantStatus(t, f.send(http.MethodPost, world.Bob, refs, `{"ref":"refs/notes/n","sha":"`+first+`"}`), http.StatusCreated, "")
	got := f.get(world.Dana, "/repos/acme/api/git/ref/heads/rel/one").object(t)
	if sub(t, got, "object")["sha"] != first {
		t.Errorf("read back %v", got)
	}

	for _, c := range []struct{ body, message string }{
		{`{"ref":"refs/heads/rel/one","sha":"` + first + `"}`, "Reference already exists"},
		{`{"ref":"refs/heads/rel","sha":"` + first + `"}`, "Reference update failed"},
		{`{"ref":"heads/x","sha":"` + first + `"}`, "Reference name must start with 'refs/'."},
		{`{"ref":"refs/heads/bad name","sha":"` + first + `"}`, "refs/heads/bad name is not a valid ref name."},
		{`{"ref":"refs/heads/x","sha":"0123456789abcdef0123456789abcdef01234567"}`, "Object does not exist"},
		{`{"ref":"refs/heads/x","sha":"abc"}`, "Invalid request.\n\nAt least 40 characters are required; only 3 were supplied.\nabc does not match /^([0-9a-f]{40}(?:[0-9a-f]{24})?)$/."},
		{`{"ref":"refs/heads/x"}`, "Invalid request.\n\n\"sha\" wasn't supplied."},
	} {
		wantStatus(t, f.refused(t, http.MethodPost, world.Bob, refs, c.body, http.StatusUnprocessableEntity), http.StatusUnprocessableEntity, c.message)
	}
	f.refused(t, http.MethodPost, world.Dana, refs, `{"ref":"refs/heads/y","sha":"`+first+`"}`, http.StatusNotFound)
}

// gitRefsListed lists what gitRefsMade made, by prefix.
func (f *fixture) gitRefsListed(t *testing.T) {
	t.Helper()
	// Listed by prefix, sorted, in one page; GET /git/refs and an empty
	// prefix list them all.
	names := func(path string) []string {
		t.Helper()
		l := f.get(world.Dana, path).list(t)
		out := make([]string, 0, len(l))
		for _, g := range l {
			out = append(out, str(t, g, "ref"))
		}
		return out
	}
	if got := names("/repos/acme/api/git/matching-refs/heads/rel/?per_page=1"); strings.Join(got, ",") != "refs/heads/rel/one" {
		t.Errorf("heads/rel/: %v", got)
	}
	if got := names("/repos/acme/api/git/matching-refs/tags/v"); strings.Join(got, ",") != "refs/tags/v9" {
		t.Errorf("tags/v: %v", got)
	}
	if got := names("/repos/acme/api/git/matching-refs/nope"); len(got) != 0 {
		t.Errorf("nope: %v", got)
	}
}

// gitRefsMoved moves and deletes gitRefsMade's branch, with update-ref's
// and delete-ref's refusals.
func (f *fixture) gitRefsMoved(t *testing.T, first, last string) {
	t.Helper()
	const refs = refsPath
	// Moved: a fast-forward, the same SHA again (nothing appended), a
	// rewind refused without force and made with it.
	path := refs + "/heads/rel/one"
	wantStatus(t, f.send(http.MethodPatch, world.Bob, path, `{"sha":"`+last+`"}`), http.StatusOK, "")
	f.refused(t, http.MethodPatch, world.Bob, path, `{"sha":"`+last+`"}`, http.StatusOK)
	wantStatus(t, f.refused(t, http.MethodPatch, world.Bob, path, `{"sha":"`+first+`","force":false}`, http.StatusUnprocessableEntity),
		http.StatusUnprocessableEntity, "Update is not a fast forward")
	wantStatus(t, f.send(http.MethodPatch, world.Bob, path, `{"sha":"`+first+`","force":true}`), http.StatusOK, "")
	wantStatus(t, f.refused(t, http.MethodPatch, world.Bob, refs+"/heads/none", `{"sha":"`+first+`"}`, http.StatusUnprocessableEntity),
		http.StatusUnprocessableEntity, "Reference does not exist")
	f.refused(t, http.MethodPatch, world.Dana, path, `{"sha":"`+last+`"}`, http.StatusNotFound)

	// Deleted, then gone.
	wantStatus(t, f.send(http.MethodDelete, world.Bob, path, ""), http.StatusNoContent, "")
	wantStatus(t, f.refused(t, http.MethodDelete, world.Bob, path, "", http.StatusUnprocessableEntity), http.StatusUnprocessableEntity, "Reference does not exist")
	f.refused(t, http.MethodDelete, world.Dana, refs+"/tags/v9", "", http.StatusNotFound)
	wantStatus(t, f.get(world.Dana, "/repos/acme/api/git/ref/heads/rel/one"), http.StatusNotFound, "Not Found")
	// The default branch, and a pull request's refs, aren't modelled.
	f.refused(t, http.MethodDelete, world.Bob, refs+"/heads/main", "", http.StatusNotImplemented)
	f.refused(t, http.MethodDelete, world.Bob, refs+"/pull/1/merge", "", http.StatusNotImplemented)
}
