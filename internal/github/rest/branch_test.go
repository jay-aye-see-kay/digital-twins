package rest

import (
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Branches over REST (card 110), on the base world's acme/api: owen is an
// owner, so an admin; bob has write and dana read; main has review rules.
// The messages are git-rest's (captured 298 to 337).

// TestBranchReads: the list with its protected filter, a branch, and the
// protection only an admin sees.
func TestBranchReads(t *testing.T) {
	f := newBase(t)
	all := f.get(world.Dana, "/repos/acme/api/branches?per_page=100")
	wantStatus(t, all, http.StatusOK, "")
	byName := map[string]map[string]any{}
	for _, b := range all.list(t) {
		byName[str(t, b, "name")] = b
	}
	if m := byName["main"]; m == nil || m["protected"] != true || m["protection"] != nil {
		t.Errorf("main as dana lists it: %v", m)
	}
	protected := f.get(world.Dana, "/repos/acme/api/branches?protected=true").list(t)
	if len(protected) != 1 || protected[0]["name"] != "main" {
		t.Errorf("protected=true: %v", protected)
	}
	if l := f.get(world.Dana, "/repos/acme/api/branches?protected=false&per_page=100").list(t); len(l) != len(byName)-1 {
		t.Errorf("protected=false: %d of %d", len(l), len(byName))
	}
	// An admin sees each branch's protection, on a public repository.
	owned := f.get(world.Owner, "/repos/acme/api/branches?protected=true").list(t)
	if len(owned) != 1 || sub(t, owned[0], "protection")["enabled"] != true ||
		!strings.HasSuffix(str(t, owned[0], "protection_url"), "/branches/main/protection") {
		t.Errorf("main as owen lists it: %v", owned)
	}

	one := f.get(world.Dana, "/repos/acme/api/branches/main")
	wantStatus(t, one, http.StatusOK, "")
	o := one.object(t)
	if sub(t, o, "commit")["sha"] == nil || !strings.HasSuffix(str(t, sub(t, o, "_links"), "html"), "/acme/api/tree/main") || o["protected"] != true {
		t.Errorf("main: %s", one.Raw)
	}
	wantStatus(t, f.get(world.Dana, "/repos/acme/api/branches/no-such-branch"), http.StatusNotFound, "Branch not found")
}

// TestBranchWrites: a rename, the old name's 301, a merge and its
// refusals.
func TestBranchWrites(t *testing.T) {
	f := newBase(t)
	tip := str(t, sub(t, f.get(world.Dana, "/repos/acme/api/git/ref/heads/main").object(t), "object"), "sha")
	wantStatus(t, f.send(http.MethodPost, world.Bob, refsPath, `{"ref":"refs/heads/side","sha":"`+tip+`"}`), http.StatusCreated, "")

	// Renamed by a writer; a reader may not.
	wantStatus(t, f.refused(t, http.MethodPost, world.Dana, "/repos/acme/api/branches/side/rename", `{"new_name":"x"}`, http.StatusForbidden),
		http.StatusForbidden, "Must have push access to rename git branch.")
	ren := f.send(http.MethodPost, world.Bob, "/repos/acme/api/branches/side/rename", `{"new_name":"side-two"}`)
	wantStatus(t, ren, http.StatusCreated, "")
	if ren.object(t)["name"] != "side-two" {
		t.Errorf("renamed: %s", ren.Raw)
	}
	wantStatus(t, f.refused(t, http.MethodPost, world.Bob, "/repos/acme/api/branches/no-such/rename", `{"new_name":"y"}`, http.StatusNotFound),
		http.StatusNotFound, "Branch not found")
	// The old name redirects to the new one (captured: git-rest 657).
	old := f.get(world.Dana, "/repos/acme/api/branches/side")
	wantStatus(t, old, http.StatusMovedPermanently, "Moved Permanently")
	if !strings.HasSuffix(old.Header.Get("Location"), "/repos/acme/api/branches/side-two") {
		t.Errorf("the old name's Location: %q", old.Header.Get("Location"))
	}

	// Merged: main into side-two is nothing to merge, a 204; fix-typo into
	// side-two is a merge commit, a 201 with its Location.
	const merges = "/repos/acme/api/merges"
	wantStatus(t, f.send(http.MethodPost, world.Bob, merges, `{"base":"side-two","head":"main"}`), http.StatusNoContent, "")
	m := f.send(http.MethodPost, world.Bob, merges, `{"base":"side-two","head":"fix-typo","commit_message":"Take the fix"}`)
	wantStatus(t, m, http.StatusCreated, "")
	c := m.object(t)
	if parents, _ := c["parents"].([]any); len(parents) != 2 || sub(t, c, "commit")["message"] != "Take the fix" || m.Header.Get("Location") != c["url"] {
		t.Errorf("merged: %s, Location %q", m.Raw, m.Header.Get("Location"))
	}
	if got := f.get(world.Dana, "/repos/acme/api/branches/side-two").object(t); sub(t, got, "commit")["sha"] != c["sha"] {
		t.Errorf("side-two after the merge: %v", got)
	}
	wantStatus(t, f.refused(t, http.MethodPost, world.Bob, merges, `{"base":"side-two","head":"no-such"}`, http.StatusNotFound),
		http.StatusNotFound, "Head does not exist")
	wantStatus(t, f.refused(t, http.MethodPost, world.Bob, merges, `{"base":"no-such","head":"main"}`, http.StatusNotFound),
		http.StatusNotFound, "Base does not exist")
	wantStatus(t, f.refused(t, http.MethodPost, world.Dana, merges, `{"base":"side-two","head":"main"}`, http.StatusForbidden),
		http.StatusForbidden, "Must have admin rights to Repository.")
}

// TestBranchRenameRetargets: a rename moves what names the branch (card 135,
// believed from GitHub's docs "Renaming a branch"): the default branch and
// its review rules, the base of each open pull request (with a
// base_ref_changed by the renamer) and the head of each open one, while a
// closed pull request keeps the old head name. Renaming the default branch
// needs admin; without it GitHub's answer isn't captured.
func TestBranchRenameRetargets(t *testing.T) {
	f := newBase(t)
	wantStatus(t, f.refused(t, http.MethodPost, world.Bob, "/repos/acme/api/branches/main/rename", `{"new_name":"trunk"}`, http.StatusNotImplemented),
		http.StatusNotImplemented, "not implemented: GitHub's answer to renaming the default branch without admin")
	wantStatus(t, f.send(http.MethodPost, world.Owner, "/repos/acme/api/branches/main/rename", `{"new_name":"trunk"}`), http.StatusCreated, "")
	if r := f.get(world.Dana, "/repos/acme/api").object(t); r["default_branch"] != "trunk" {
		t.Errorf("default_branch after the rename: %v", r["default_branch"])
	}
	if b := f.get(world.Dana, "/repos/acme/api/branches/trunk").object(t); b["protected"] != true {
		t.Errorf("trunk keeps main's review rules: %v", b)
	}
	wantStatus(t, f.get(world.Dana, "/repos/acme/api/branches/main"), http.StatusMovedPermanently, "Moved Permanently")

	// Every open pull request based on main is now based on trunk; closed
	// and merged ones keep main.
	for _, p := range f.get(world.Dana, "/repos/acme/api/pulls?state=all&per_page=100").list(t) {
		base, open := str(t, sub(t, p, "base"), "ref"), p["state"] == "open"
		if open && base == "main" || !open && base == "trunk" {
			t.Errorf("#%v (%v) is based on %s", p["number"], p["state"], base)
		}
	}
	seven := f.get(world.Dana, "/repos/acme/api/pulls/7").object(t)
	if seven["state"] != "open" || str(t, sub(t, seven, "base"), "ref") != "trunk" {
		t.Fatalf("#7: %v", seven)
	}
	var changed map[string]any
	for _, e := range f.get(world.Dana, "/repos/acme/api/issues/7/events?per_page=100").list(t) {
		if e["event"] == "base_ref_changed" {
			changed = e
		}
	}
	if changed == nil || str(t, sub(t, changed, "actor"), "login") != world.Owner {
		t.Errorf("#7's base_ref_changed: %v", changed)
	}

	// An open pull request's head moves to the new name.
	head := str(t, sub(t, seven, "head"), "ref")
	wantStatus(t, f.send(http.MethodPost, world.Bob, "/repos/acme/api/branches/"+head+"/rename", `{"new_name":"renamed-head"}`), http.StatusCreated, "")
	if got := f.get(world.Dana, "/repos/acme/api/pulls/7").object(t); str(t, sub(t, got, "head"), "ref") != "renamed-head" {
		t.Errorf("#7's head after the rename: %v", sub(t, got, "head"))
	}

	// A closed pull request keeps its head's old name.
	five := f.get(world.Dana, "/repos/acme/api/pulls/5").object(t)
	old := str(t, sub(t, five, "head"), "ref")
	if five["state"] != "closed" {
		t.Fatalf("#5: %v", five["state"])
	}
	wantStatus(t, f.send(http.MethodPost, world.Bob, "/repos/acme/api/branches/"+old+"/rename", `{"new_name":"renamed-closed"}`), http.StatusCreated, "")
	if got := f.get(world.Dana, "/repos/acme/api/pulls/5").object(t); str(t, sub(t, got, "head"), "ref") != old {
		t.Errorf("#5's head after the rename: %v", sub(t, got, "head"))
	}
}
