package rest

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Admins included, and the bypass list (card 169,
// docs/domain-branch-protection.md#who-gets-past). Who merges past a rule is
// tested through both APIs in internal/server.

// TestProtectionEnforceAdmins: the switch over its own operations and in a
// PUT, with the rest of the rule kept.
func TestProtectionEnforceAdmins(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	main := protectionPath("acme/api", "main")
	object := func(on bool) string {
		return fmt.Sprintf(`{"url":"http://twin.test%s","enabled":%t}`, main+enforcePart, on)
	}
	reads := func(when string, on bool) {
		t.Helper()
		if r := f.get(world.Owner, main+enforcePart); r.Status != http.StatusOK || r.Raw != object(on) {
			t.Errorf("%s: %d %s, want %s", when, r.Status, r.Raw, object(on))
		}
		if whole := f.get(world.Owner, main); !strings.Contains(whole.Raw, `"enforce_admins":`+object(on)) {
			t.Errorf("%s: the rule is %s", when, whole.Raw)
		}
	}
	kept := prdomain.ReviewRule{Approvals: 1, DismissStale: true} // the base world's
	edited := func(on bool) twintest.Want {
		return twintest.Want{Actor: world.Owner, Payload: prdomain.BranchProtectionRuleEdited{
			Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &kept, EnforceAdmins: on},
		}}
	}
	reads("at first", false)
	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPost, world.Owner, main+enforcePart, "") }, edited(true))
	if r.Status != http.StatusOK || r.Raw != object(true) {
		t.Errorf("POST: %d %s", r.Status, r.Raw)
	}
	reads("on", true)
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPost, world.Owner, main+enforcePart, "") })
	if r.Status != http.StatusOK || r.Raw != object(true) {
		t.Errorf("POST again: %d %s", r.Status, r.Raw)
	}
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Owner, main+enforcePart, "") }, edited(false))
	if r.Status != http.StatusNoContent || r.Raw != "" {
		t.Errorf("DELETE: %d %q", r.Status, r.Raw)
	}
	reads("off", false)
	twintest.WantNothingAppended(t, f.tw, func() {
		wantStatus(t, f.send(http.MethodDelete, world.Owner, main+enforcePart, ""), http.StatusNoContent, "")
	})
	wantStatus(t, f.send(http.MethodPut, world.Owner, main, strings.Replace(oneApproval, `"enforce_admins":null`, `"enforce_admins":true`, 1)), http.StatusOK, "")
	reads("by PUT", true)
	// Its reviews can be changed under it.
	wantStatus(t, f.send(http.MethodPatch, world.Owner, main+reviewsPart, `{"required_approving_review_count":2}`), http.StatusOK, "")
	reads("after a PATCH", true)
}

// bypassers are who a rule, or its review part, lists as allowed past the pull
// request, in order.
func bypassers(t *testing.T, r reply) string {
	t.Helper()
	return whoListed(t, r, "bypass_pull_request_allowances")
}

func whoListed(t *testing.T, r reply, key string) string {
	t.Helper()
	o := r.object(t)
	if review, ok := o["required_pull_request_reviews"]; ok {
		o, _ = review.(map[string]any)
	}
	list, ok := o[key].(map[string]any)
	if !ok {
		return "none"
	}
	var out []string
	for kind, key := range map[string]string{"users": "login", "teams": "slug", "apps": "slug"} {
		for _, v := range subs(t, list, kind) {
			who, _ := v.(map[string]any)
			out = append(out, fmt.Sprint(kind, " ", who[key]))
		}
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}

// putReviews puts a rule with only this review part.
func (f *fixture) putReviews(path, review string) reply {
	f.t.Helper()
	return f.send(http.MethodPut, world.Owner, path, strings.Replace(noProtection, `"required_pull_request_reviews":null`, `"required_pull_request_reviews":`+review, 1))
}

// listedAsRead wants the list's first team and App to be the ones their own
// reads show.
func (f *fixture) listedAsRead(list map[string]any) {
	f.t.Helper()
	for kind, path := range map[string]string{"teams": "/orgs/acme/teams", "apps": "/apps/acme-reader"} {
		got, _ := subs(f.t, list, kind)[0].(map[string]any)
		alone := f.get(world.Owner, path)
		var is map[string]any
		if kind == "teams" {
			for _, o := range alone.list(f.t) {
				if o["slug"] == got["slug"] {
					is = o
				}
			}
		} else {
			is = alone.object(f.t)
		}
		if is == nil || got["node_id"] != is["node_id"] || got["id"] != is["id"] {
			f.t.Errorf("%s: %v, and alone %v", kind, got, is)
		}
	}
}

// TestProtectionBypassList: bypass_pull_request_allowances written by PUT and
// PATCH, and shown as the description's users, teams and Apps.
func TestProtectionBypassList(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	main := protectionPath("acme/api", "main")
	put := func(review string) reply { return f.putReviews(main, review) }
	const all = `{"users":["Bob","alice"],"teams":["engineering"],"apps":["acme-reader"]}`
	want := func(when string, r reply, who string) {
		t.Helper()
		wantStatus(t, r, http.StatusOK, "")
		for _, got := range []reply{r, f.get(world.Owner, main), f.get(world.Owner, main+reviewsPart)} {
			if bypassers(t, got) != who {
				t.Errorf("%s: %s, want %s in %s", when, bypassers(t, got), who, got.Raw)
			}
		}
	}
	const everyone = "apps acme-reader, teams engineering, users alice, users bob"
	made := put(`{"bypass_pull_request_allowances":` + all + `}`)
	want("PUT", made, everyone)
	part := f.get(world.Owner, main+reviewsPart)
	if !strings.Contains(part.Raw, `/required_pull_request_reviews","bypass_pull_request_allowances":{"users":[{"login":"bob",`) {
		t.Errorf("the key's place: %s", part.Raw)
	}
	f.listedAsRead(sub(t, part.object(t), "bypass_pull_request_allowances"))

	patch := func(body string) reply { return f.send(http.MethodPatch, world.Owner, main+reviewsPart, body) }
	want("a PATCH of something else", patch(`{"dismiss_stale_reviews":true}`), everyone)
	want("a PATCH of the list", patch(`{"bypass_pull_request_allowances":{"users":["mia"]}}`), "users mia")
	// A PUT that says nothing of a list the rule has (B21).
	var r reply
	twintest.WantNothingAppended(t, f.tw, func() { r = put(`{}`) })
	if r.Status != http.StatusNotImplemented || !strings.Contains(r.Raw, prdomain.ListBypassers) {
		t.Errorf("a PUT without the key: %d %s", r.Status, r.Raw)
	}
	want("a PATCH to nobody", patch(`{"bypass_pull_request_allowances":{"users":[],"teams":[]}}`), "none")
	want("a PUT without the key, with no list", put(`{}`), "none")
	want("a PUT of nobody", put(`{"bypass_pull_request_allowances":{}}`), "none")
	want("a PUT of one", put(`{"bypass_pull_request_allowances":{"teams":["platform"]}}`), "teams platform")
	want("a PUT of nobody over one", put(`{"bypass_pull_request_allowances":{"users":[]}}`), "none")
}

// TestProtectionUnknownBypassers: a list naming someone who isn't there, or
// an organisation, is refused by name.
func TestProtectionUnknownBypassers(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	main := protectionPath("acme/api", "main")
	var r reply
	for _, who := range []string{`{"users":["nobody"]}`, `{"teams":["nobody"]}`, `{"apps":["nobody"]}`, `{"users":["acme"]}`} {
		twintest.WantNothingAppended(t, f.tw, func() { r = f.putReviews(main, `{"bypass_pull_request_allowances":`+who+`}`) })
		if r.Status != http.StatusNotImplemented {
			t.Errorf("%s: %d %s", who, r.Status, r.Raw)
		}
	}
}

// TestProtectionSecretBypassers: a secret team on the list, to an admin of the
// repository who can't see the team: refused by name to read and to write,
// not left out.
func TestProtectionSecretBypassers(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("owen", orgdomain.CollaboratorPermissionChanged{Repo: "acme/api", User: "alice", Permission: orgdomain.CreatorGrant}))
	main := protectionPath("acme/api", "main")
	const body = `{"bypass_pull_request_allowances":{"teams":["security"]}}`
	refused := func(method, path, body string) {
		t.Helper()
		twintest.WantNothingAppended(t, f.tw, func() {
			wantStatus(t, f.send(method, world.Alice, path, body), http.StatusNotImplemented,
				unimplemented+`branch protection that names a team the viewer can't see, "security"`)
		})
	}
	refused(http.MethodPatch, main+reviewsPart, body)
	wantStatus(t, f.send(http.MethodPatch, world.Owner, main+reviewsPart, body), http.StatusOK, "")
	refused(http.MethodGet, main, "")
	refused(http.MethodGet, main+reviewsPart, "")
	wantStatus(t, f.get(world.Alice, main+enforcePart), http.StatusOK, "")
	// Its switch is a write that doesn't show the list.
	wantStatus(t, f.send(http.MethodPost, world.Alice, main+enforcePart, ""), http.StatusOK, "")
}

// TestProtectionDismissers: who may dismiss a review, written by PUT and PATCH
// and shown with the description's URLs, beside the review part's other two
// strict settings (card 179).
func TestProtectionDismissers(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	main := protectionPath("acme/api", "main")
	put := func(review string) reply { return f.putReviews(main, review) }
	patch := func(body string) reply { return f.send(http.MethodPatch, world.Owner, main+reviewsPart, body) }
	const strict = `"require_code_owner_reviews":true,"require_last_push_approval":true,"required_approving_review_count":0`
	want := func(when string, r reply, who string) {
		t.Helper()
		wantStatus(t, r, http.StatusOK, "")
		for _, got := range []reply{r, f.get(world.Owner, main), f.get(world.Owner, main+reviewsPart)} {
			if whoListed(t, got, "dismissal_restrictions") != who || !strings.Contains(got.Raw, strict) {
				t.Errorf("%s: want %s and %s in %s", when, who, strict, got.Raw)
			}
		}
	}
	want("PUT", put(`{`+strict+`,"dismissal_restrictions":{"users":["Bob"],"teams":["engineering"]}}`), "teams engineering, users bob")
	const url = "http://twin.test/repos/acme/api/branches/main/protection/dismissal_restrictions"
	if part := f.get(world.Owner, main+reviewsPart); !strings.Contains(part.Raw,
		`/required_pull_request_reviews","dismissal_restrictions":{"url":"`+url+`","users_url":"`+url+`/users","teams_url":"`+url+`/teams","users":[{"login":"bob",`) {
		t.Errorf("the key's place and its URLs: %s", part.Raw)
	}
	want("a PATCH of something else", patch(`{"dismiss_stale_reviews":true}`), "teams engineering, users bob")
	want("a PATCH of the list", patch(`{"dismissal_restrictions":{"users":["alice"]}}`), "users alice")
	// Without the key (B21), or naming someone who can't write (B52).
	for body, names := range map[string]string{`{}`: prdomain.ListDismissers, `{"dismissal_restrictions":{"users":["dana"]}}`: `naming user \"dana\", who can't write to acme/api`} {
		var r reply
		twintest.WantNothingAppended(t, f.tw, func() { r = put(body) })
		if r.Status != http.StatusNotImplemented || !strings.Contains(r.Raw, names) {
			t.Errorf("a PUT of %s: %d %s", body, r.Status, r.Raw)
		}
	}
	nobody := patch(`{"dismissal_restrictions":{"users":[],"teams":[]}}`)
	want("empty lists let only admins", nobody, "")
	if !strings.Contains(nobody.Raw, `/teams","users":[],"teams":[],"apps":[]}`) {
		t.Errorf("empty lists: %s", nobody.Raw)
	}
	want("an empty object turns it off", patch(`{"dismissal_restrictions":{}}`), "none")
	want("a PUT without the key, with no list", put(`{`+strict+`}`), "none")
}
