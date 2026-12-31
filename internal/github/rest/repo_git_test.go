package rest

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Tags, contributors, the hash algorithm and forks over REST (card 112), on
// the base world's acme/api: bob has write, dana the base read, and erin is
// outside acme.

// TestTagsListed: tags in version order (v1.10 before v1.9), peeled to their
// commits, with archive URLs by ref and legacy node IDs.
func TestTagsListed(t *testing.T) {
	f := newBase(t)
	main := f.get(world.Dana, "/repos/acme/api/git/ref/heads/main")
	wantStatus(t, main, http.StatusOK, "")
	sha := str(t, sub(t, main.object(t), "object"), "sha")
	for _, tag := range []string{"v1.9", "v1.10", "v1.2"} {
		wantStatus(t, f.send(http.MethodPost, world.Bob, "/repos/acme/api/git/refs", `{"ref":"refs/tags/`+tag+`","sha":"`+sha+`"}`), http.StatusCreated, "")
	}
	tags := f.get(world.Dana, "/repos/acme/api/tags")
	wantStatus(t, tags, http.StatusOK, "")
	listed := tags.list(t)
	names := make([]string, 0, len(listed))
	for _, o := range listed {
		names = append(names, str(t, o, "name"))
		if str(t, sub(t, o, "commit"), "sha") != sha || !strings.HasSuffix(str(t, o, "zipball_url"), "/repos/acme/api/zipball/refs/tags/"+str(t, o, "name")) {
			t.Errorf("tag: %v", o)
		}
	}
	if want := []string{"v1.10", "v1.9", "v1.2"}; !slices.Equal(names, want) {
		t.Errorf("tags %v, want %v", names, want)
	}
	page := f.get(world.Dana, "/repos/acme/api/tags?per_page=1")
	if len(page.list(t)) != 1 || page.Header.Get("Link") == "" {
		t.Errorf("a page of one: %s %v", page.Raw, page.Header)
	}
	wantStatus(t, f.get(world.Erin, "/repos/acme/ops/tags"), http.StatusNotFound, "Not Found")
}

func TestVersionCompare(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"v1.10", "v1.9", 1}, {"v2.99.0", "v2.100.0", -1}, {"v1.0", "v1.0", 0}, {"v1.0", "v1.0.1", -1},
		{"a", "b", -1}, {"v01", "v1", 0}, {"v1a", "v1b", -1},
	} {
		if got := versionCompare(c.a, c.b); got != c.want {
			t.Errorf("versionCompare(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

// TestHashAlgorithm: sha1 to a reader, 404 to one who can't see it.
func TestHashAlgorithm(t *testing.T) {
	f := readBase(t)
	r := f.get(world.Dana, "/repos/acme/api/hash-algorithm")
	wantStatus(t, r, http.StatusOK, "")
	if r.object(t)["hash_algorithm"] != "sha1" {
		t.Errorf("hash algorithm: %s", r.Raw)
	}
	wantStatus(t, f.get(world.Erin, "/repos/acme/ops/hash-algorithm"), http.StatusNotFound, "Not Found")
}

// TestContributors: the default branch's authors by commits, the anonymous
// ones only with anon=1, and an empty repository's 204.
func TestContributors(t *testing.T) {
	f := newBase(t)
	r := f.get(world.Dana, "/repos/acme/api/contributors")
	wantStatus(t, r, http.StatusOK, "")
	list := r.list(t)
	if len(list) == 0 {
		t.Fatalf("no contributors: %s", r.Raw)
	}
	last := -1
	for i, o := range list {
		n := num(t, o, "contributions")
		if o["type"] == "Anonymous" || (i > 0 && n > last) {
			t.Errorf("contributor %d: %v", i, o)
		}
		last = n
	}
	anon := f.get(world.Dana, "/repos/acme/api/contributors?anon=1")
	wantStatus(t, anon, http.StatusOK, "")
	if len(anon.list(t)) < len(list) {
		t.Errorf("anon=1 lists fewer: %s", anon.Raw)
	}
	wantStatus(t, f.send(http.MethodPost, world.Owner, "/orgs/acme/repos", `{"name":"empty"}`), http.StatusCreated, "")
	wantStatus(t, f.get(world.Owner, "/repos/acme/empty/contributors"), http.StatusNoContent, "")
}

// TestCreateFork: dana forks acme/api into her account (202, network_count
// 0 and no merge settings), the fork is readable with its parent, and a
// second fork of the same name is "not implemented". Someone who may not create
// in acme is told so whether or not acme has the name.
func TestCreateFork(t *testing.T) {
	f := newBase(t)
	wantStatus(t, f.send(http.MethodPost, world.Erin, "/repos/acme/ops/forks", ``), http.StatusNotFound, "Not Found")
	r := f.send(http.MethodPost, world.Dana, "/repos/acme/api/forks", `{"default_branch_only":true}`)
	wantStatus(t, r, http.StatusAccepted, "")
	o := r.object(t)
	if o["full_name"] != "dana/api" || o["fork"] != true || num(t, o, "network_count") != 0 || o["allow_merge_commit"] != nil || o["temp_clone_token"] != nil {
		t.Errorf("the 202: %s", r.Raw)
	}
	if str(t, sub(t, o, "parent"), "full_name") != "acme/api" {
		t.Errorf("the 202's parent: %s", r.Raw)
	}
	fork := f.get(world.Dana, "/repos/dana/api")
	wantStatus(t, fork, http.StatusOK, "")
	if fork.object(t)["allow_merge_commit"] == nil {
		t.Errorf("the fork read: %s", fork.Raw)
	}
	wantStatus(t, f.get(world.Dana, "/repos/dana/api/branches/main"), http.StatusOK, "")
	wantStatus(t, f.send(http.MethodPost, world.Dana, "/repos/acme/api/forks", ``), http.StatusNotImplemented, "")
	for _, name := range []string{"dotfiles", "api"} {
		into := f.send(http.MethodPost, world.Frank, "/repos/frank/dotfiles/forks", `{"organization":"acme","name":"`+name+`"}`)
		wantStatus(t, into, http.StatusForbidden, msgForkNeedsOrg)
	}
	named := f.send(http.MethodPost, world.Dana, "/repos/acme/api/forks", `{"name":"api-two"}`)
	wantStatus(t, named, http.StatusAccepted, "")
}

func TestCreateUsingTemplate(t *testing.T) {
	f := newBase(t)
	wantStatus(t, f.send(http.MethodPost, world.Dana, "/repos/acme/api/generate", `{"name":"kit"}`), http.StatusNotImplemented, "")
	wantStatus(t, f.send(http.MethodPatch, world.Owner, "/repos/acme/api", `{"is_template":true}`), http.StatusOK, "")
	wantStatus(t, f.send(http.MethodPost, world.Erin, "/repos/acme/ops/generate", `{"name":"kit"}`), http.StatusNotFound, "Not Found")
	r := f.send(http.MethodPost, world.Dana, "/repos/acme/api/generate", `{"name":"kit","description":"from api","private":true,"include_all_branches":true}`)
	wantStatus(t, r, http.StatusCreated, "")
	o := r.object(t)
	if o["full_name"] != "dana/kit" || o["private"] != true || o["fork"] != false || o["description"] != "from api" || o["is_template"] != false {
		t.Errorf("the 201: %s", r.Raw)
	}
	if loc := r.Header.Get("Location"); !strings.HasSuffix(loc, "/repos/dana/kit") {
		t.Errorf("Location %q", loc)
	}
	main := f.get(world.Dana, "/repos/dana/kit/commits/main")
	wantStatus(t, main, http.StatusOK, "")
	m := main.object(t)
	if parents, _ := m["parents"].([]any); len(parents) != 0 || str(t, sub(t, m, "commit"), "message") != "Initial commit" {
		t.Errorf("the generated main: %s", main.Raw)
	}
	wantStatus(t, f.send(http.MethodPost, world.Dana, "/repos/acme/api/generate", `{"name":"kit"}`), http.StatusNotImplemented, "")
	wantStatus(t, f.send(http.MethodPost, world.Dana, "/repos/acme/api/generate", `{"name":"kit2","owner":"acme"}`), http.StatusForbidden, "")

	// Of a template with no commits comes an empty repository, pushed as it was made, as any new one.
	wantStatus(t, f.send(http.MethodPost, world.Dana, "/user/repos", `{"name":"blank","is_template":true}`), http.StatusCreated, "")
	r = f.send(http.MethodPost, world.Dana, "/repos/dana/blank/generate", `{"name":"blank2"}`)
	wantStatus(t, r, http.StatusCreated, "")
	if o := r.object(t); o["pushed_at"] != o["created_at"] || o["pushed_at"] == nil {
		t.Errorf("made of nothing: %s", r.Raw)
	}
}
