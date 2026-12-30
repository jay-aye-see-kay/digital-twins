package rest

import (
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Branches over REST (card 110), on the base world's acme/api: owen is an
// owner, so an admin; bob has write and dana read; main has review rules.
// The messages are git-rest's (captured 298 to 337).

// TestBranchReads: the list with its protected filter, a branch, and the
// protection only an admin sees.
func TestBranchReads(t *testing.T) {
	f := readBase(t)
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

// TestBranchRequiredStatusChecks checks the branch summaries in both REST
// versions, including the rename response and the review-only baseline.
func TestBranchRequiredStatusChecks(t *testing.T) {
	t.Parallel()
	const path = "/repos/acme/api/branches"
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			f := newBase(t)
			h := []string{"X-GitHub-Api-Version", version}
			app := f.get(world.Owner, "/apps/"+world.App, h...)
			wantStatus(t, app, http.StatusOK, "")
			appID, ok := app.object(t)["id"].(float64)
			if !ok {
				t.Fatalf("no App ID: %s", app.Raw)
			}
			f.append(eventlog.By("owen", prdomain.BranchProtectionRuleCreated{Repo: "acme/api", Pattern: "fix-typo", Rule: prdomain.ProtectionRule{Checks: &prdomain.ChecksRule{Strict: true, Required: []prdomain.RequiredCheck{{Context: "ci/lint"}, {Context: "ci/build", AppID: new(int64(appID))}}}}}))

			checks := map[string]any{
				"enforcement_level": "non_admins",
				"contexts":          []any{"ci/lint", "ci/build"},
				"checks": []any{
					map[string]any{"context": "ci/lint", "app_id": nil},
					map[string]any{"context": "ci/build", "app_id": appID},
				},
			}
			assertProtection := func(b map[string]any, name string, want map[string]any) {
				t.Helper()
				p := sub(t, b, "protection")
				if b["name"] != name || b["protected"] != true || p["enabled"] != true || !reflect.DeepEqual(p["required_status_checks"], want) {
					t.Errorf("%s: name %v, protected %v, protection %v; want enabled with %v", name, b["name"], b["protected"], p, want)
				}
			}
			list := f.get(world.Owner, path+"?protected=true", h...)
			wantStatus(t, list, http.StatusOK, "")
			branches := list.list(t)
			if len(branches) != 2 {
				t.Fatalf("protected list: %s", list.Raw)
			}
			assertProtection(branches[0], "fix-typo", checks)
			assertProtection(branches[1], "main", map[string]any{"enforcement_level": "off", "contexts": []any{}, "checks": []any{}})

			get := f.get(world.Dana, path+"/fix-typo", h...)
			wantStatus(t, get, http.StatusOK, "")
			assertProtection(get.object(t), "fix-typo", checks)
			renamed := f.send(http.MethodPost, world.Owner, path+"/fix-typo/rename", `{"new_name":"checked"}`, h...)
			wantStatus(t, renamed, http.StatusCreated, "")
			assertProtection(renamed.object(t), "checked", checks)
			wantStatus(t, f.send(http.MethodPost, world.Owner, protectionPath("acme/api", "checked")+enforcePart, "", h...), http.StatusOK, "")
			checks["enforcement_level"] = "everyone"
			assertProtection(f.get(world.Dana, path+"/checked", h...).object(t), "checked", checks)
		})
	}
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

// TestProtectionHoldsTheRepository: what a protection rule, a wildcard here,
// stops being changed around it: a writer renaming a branch it applies to
// (GitHub's answer isn't captured) and its repository going private on the
// Free plan (B5).
func TestProtectionHoldsTheRepository(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	const rename = "/repos/acme/api/branches/fix-typo/rename"
	f.append(eventlog.By("owen", prdomain.BranchProtectionRuleCreated{Repo: "acme/api", Pattern: "fix-*", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1}}}))
	wantStatus(t, f.refused(t, http.MethodPost, world.Bob, rename, `{"new_name":"typo"}`, http.StatusNotImplemented),
		http.StatusNotImplemented, "not implemented: GitHub's answer to renaming a protected branch without admin")
	wantStatus(t, f.refused(t, http.MethodPatch, world.Owner, "/repos/acme/api", `{"private":true}`, http.StatusNotImplemented),
		http.StatusNotImplemented, "not implemented: making a repository private whose protection rules its plan doesn't have there")
	renamed := f.send(http.MethodPost, world.Owner, rename, `{"new_name":"typo"}`)
	wantStatus(t, renamed, http.StatusCreated, "")
	if renamed.object(t)["protected"] != false {
		t.Errorf("typo, which the wildcard doesn't match: %s", renamed.Raw)
	}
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
