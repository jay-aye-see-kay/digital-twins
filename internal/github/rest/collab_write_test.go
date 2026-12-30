package rest

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// inviteErin has the owner invite erin to a repository and returns the
// invitation's ID.
func (f *fixture) inviteErin(repo, body string) int64 {
	f.t.Helper()
	r := f.send(http.MethodPut, world.Owner, "/repos/"+repo+"/collaborators/erin", body)
	wantStatus(f.t, r, http.StatusCreated, "")
	return idOf(f.t, r.object(f.t))
}

// idOf is a body's numeric id.
func idOf(t *testing.T, body map[string]any) int64 {
	t.Helper()
	id, ok := body["id"].(float64)
	if !ok {
		t.Fatalf("no id: %v", body)
	}
	return int64(id)
}

// TestAddCollaboratorInvites (card 075): adding a user outside the
// organisation is one CollaboratorInvited and a 201 with the invitation, as
// the lists show it but without expired, and its URL in Location (captured:
// org-reads 056); adding them again is the same invitation, with nothing
// appended.
func TestAddCollaboratorInvites(t *testing.T) {
	f := newBase(t)
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPut, world.Owner, "/repos/acme/ops/collaborators/erin", `{"permission":"pull"}`)
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.CollaboratorInvited{Repo: "acme/ops", User: "erin", Permission: orgdomain.Read}})
	wantStatus(t, r, http.StatusCreated, "")
	body := r.object(t)
	id := idOf(t, body)
	if got, want := r.Header.Get("Location"), fmt.Sprintf("http://twin.test/user/repository_invitations/%d", id); got != want {
		t.Errorf("Location %q, want %q", got, want)
	}
	if r.Header.Get("ETag") == "" {
		t.Error("the 201 has no ETag")
	}
	if _, ok := body["expired"]; ok || body["permissions"] != "read" {
		t.Errorf("body: %s", r.Raw)
	}
	list := f.get(world.Owner, "/repos/acme/ops/invitations").list(t)
	if len(list) != 1 || list[0]["expired"] != false {
		t.Fatalf("the invitations list: %v", list)
	}
	delete(list[0], "expired")
	if fmt.Sprint(list[0]) != fmt.Sprint(body) {
		t.Errorf("the 201's body isn't the list's:\n201  %v\nlist %v", body, list[0])
	}
	if got := f.get("erin", "/user/repository_invitations").list(t); len(got) != 1 {
		t.Errorf("erin's invitations: %v", got)
	}
	if got := f.get("erin", "/repos/acme/ops"); got.Status != http.StatusNotFound {
		t.Errorf("a pending invitee reads the repository: %d", got.Status)
	}

	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.send(http.MethodPut, world.Owner, "/repos/acme/ops/collaborators/erin", `{"permission":"pull"}`)
	})
	wantStatus(t, r, http.StatusCreated, "")
	if idOf(t, r.object(t)) != id {
		t.Errorf("inviting again made another invitation: %s", r.Raw)
	}
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.send(http.MethodPut, world.Owner, "/repos/acme/ops/collaborators/erin", `{"permission":"push"}`)
	})
	wantStatus(t, r, http.StatusNotImplemented, "")
}

// TestAddCollaboratorGrants: a member is added directly (204, captured in
// the issue and git captures), adding them again at the same permission
// changes nothing, and at another changes it (GitHub's description).
func TestAddCollaboratorGrants(t *testing.T) {
	f := newBase(t)
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPut, world.Owner, "/repos/acme/billing/collaborators/bob", `{"permission":"push"}`)
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.CollaboratorAdded{Repo: "acme/billing", User: "bob", Permission: orgdomain.Write}})
	if r.Status != http.StatusNoContent || r.Raw != "" {
		t.Fatalf("status %d, body %q", r.Status, r.Raw)
	}
	wantPermission(t, f, "acme/billing", "bob", "write")

	// No body is GitHub's default, push.
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Owner, "/repos/acme/billing/collaborators/bob", "") })
	wantStatus(t, r, http.StatusNoContent, "")

	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPut, world.Owner, "/repos/acme/billing/collaborators/bob", `{"permission":"maintain"}`)
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.CollaboratorPermissionChanged{Repo: "acme/billing", User: "bob", Permission: orgdomain.Maintain}})
	wantStatus(t, r, http.StatusNoContent, "")
	wantPermission(t, f, "acme/billing", "bob", "maintain")

	// An outside collaborator already has a grant, so it changes too.
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPut, world.Owner, "/repos/acme/billing/collaborators/dave", `{"permission":"triage"}`)
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.CollaboratorPermissionChanged{Repo: "acme/billing", User: "dave", Permission: orgdomain.Triage}})
	wantStatus(t, r, http.StatusNoContent, "")

	// A user's repository has write collaborators only, whatever was sent.
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPut, "frank", "/repos/frank/dotfiles/collaborators/erin", `{"permission":"admin"}`)
	}, twintest.Want{Actor: "frank", Payload: orgdomain.CollaboratorInvited{Repo: "frank/dotfiles", User: "erin", Permission: orgdomain.Write}})
	wantStatus(t, r, http.StatusCreated, "")
}

func wantPermission(t *testing.T, f *fixture, repo, login, want string) {
	t.Helper()
	r := f.get(world.Owner, "/repos/"+repo+"/collaborators/"+login+"/permission")
	if got := str(t, r.object(t), "role_name"); got != want {
		t.Errorf("%s's role on %s is %q, want %q", login, repo, got, want)
	}
}

// TestAddCollaboratorRefusals: who may not add, and what each is told.
func TestAddCollaboratorRefusals(t *testing.T) {
	f := newBase(t)
	cases := []struct {
		name, login, repo, user, body string
		status                        int
		message                       string
	}{
		{"anonymous", "", "acme/api", "erin", "", http.StatusUnauthorized, "Requires authentication"},
		{"the App's bot", world.AppBot, "acme/api", "erin", "", http.StatusForbidden, "Resource not accessible by integration"},
		// A 404, as for a repository they can't see (captured: org-writes
		// repo pieces 025).
		{"a writer", "alice", "acme/ops", "erin", "", http.StatusNotFound, "Not Found"},
		{"a maintainer", "mia", "acme/api", "erin", "", http.StatusNotFound, "Not Found"},
		{"one the viewer can't see", "erin", "acme/ops", "erin", "", http.StatusNotFound, "Not Found"},
		{"no such user", world.Owner, "acme/api", "nobody", "", http.StatusNotFound, "Not Found"},
		{"an organisation", world.Owner, "acme/api", "acme", "", http.StatusNotFound, "Not Found"},
		{"the owner of a user's repository", "frank", "frank/dotfiles", "frank", "", http.StatusUnprocessableEntity, msgOwnerNotCollaborator},
		{"a custom role", world.Owner, "acme/api", "erin", `{"permission":"bogus"}`, http.StatusNotImplemented, ""},
		{"moderate", world.Owner, "acme/api", "erin", `{"permission":"moderate"}`, http.StatusNotImplemented, ""},
		{"not JSON", world.Owner, "acme/api", "carol", `{"permission":"pull"`, http.StatusBadRequest, problemsParsingJSON},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var r reply
			twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPut, c.login, "/repos/"+c.repo+"/collaborators/"+c.user, c.body) })
			wantStatus(t, r, c.status, c.message)
		})
	}
}

// TestRemoveCollaborator (card 075): an admin removes a collaborator (204,
// captured: org-reads 079), a collaborator may remove themselves, and
// removing someone who isn't one changes nothing (believed).
func TestRemoveCollaborator(t *testing.T) {
	f := newBase(t)
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodDelete, world.Owner, "/repos/acme/billing/collaborators/dave", "")
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.CollaboratorRemoved{Repo: "acme/billing", User: "dave"}})
	if r.Status != http.StatusNoContent || r.Raw != "" {
		t.Fatalf("status %d, body %q", r.Status, r.Raw)
	}
	if got := f.get("dave", "/repos/acme/billing"); got.Status != http.StatusNotFound {
		t.Errorf("a removed outside collaborator reads the private repository: %d", got.Status)
	}
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Owner, "/repos/acme/billing/collaborators/dave", "") })
	wantStatus(t, r, http.StatusNoContent, "")

	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodDelete, "alice", "/repos/acme/api/collaborators/alice", "")
	}, twintest.Want{Actor: "alice", Payload: orgdomain.CollaboratorRemoved{Repo: "acme/api", User: "alice"}})
	wantStatus(t, r, http.StatusNoContent, "")

	cases := []struct {
		name, login, repo, user string
		status                  int
	}{
		// Captured: org-writes repo pieces 032.
		{"a writer removing another", "bob", "acme/ops", "tom", http.StatusNotFound},
		{"one the viewer can't see", "erin", "acme/ops", "bob", http.StatusNotFound},
		{"no such user", world.Owner, "acme/ops", "nobody", http.StatusNotFound},
		{"anonymous", "", "acme/api", "bob", http.StatusUnauthorized},
		{"the App's bot", world.AppBot, "acme/api", "bob", http.StatusForbidden},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodDelete, c.login, "/repos/"+c.repo+"/collaborators/"+c.user, "") })
			wantStatus(t, r, c.status, "")
		})
	}
}

// TestRemovingAnInviterCancelsTheirInvitations: GitHub's description says
// removing a collaborator cancels the invitations they sent (believed).
func TestRemovingAnInviterCancelsTheirInvitations(t *testing.T) {
	f := newBase(t)
	f.append(eventlog.By("owen", orgdomain.CollaboratorAdded{Repo: "acme/billing", User: "bob", Permission: orgdomain.CreatorGrant}))
	r := f.send(http.MethodPut, "bob", "/repos/acme/billing/collaborators/erin", `{"permission":"pull"}`)
	wantStatus(t, r, http.StatusCreated, "")
	if got := f.get(world.Owner, "/repos/acme/billing/invitations").list(t); len(got) != 1 {
		t.Fatalf("invitations: %v", got)
	}
	wantStatus(t, f.send(http.MethodDelete, world.Owner, "/repos/acme/billing/collaborators/bob", ""), http.StatusNoContent, "")
	if got := f.get(world.Owner, "/repos/acme/billing/invitations").list(t); len(got) != 0 {
		t.Errorf("bob's invitation outlived his removal: %v", got)
	}
	if got := f.get("erin", "/user/repository_invitations").list(t); len(got) != 0 {
		t.Errorf("erin still has bob's invitation: %v", got)
	}
}

// TestInvitationLifecycle (card 075): the admin changes an invitation, the
// invitee accepts it (captured: org-reads 066), and an invitation already
// gone is a 404 (captured: org-reads 080).
func TestInvitationLifecycle(t *testing.T) {
	f := newBase(t)
	id := f.inviteErin("acme/ops", `{"permission":"pull"}`)
	path := fmt.Sprintf("/repos/acme/ops/invitations/%d", id)

	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPatch, world.Owner, path, `{"permissions":"maintain"}`)
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.CollaboratorInvitationChanged{Repo: "acme/ops", User: "erin", Permission: orgdomain.Maintain}})
	wantStatus(t, r, http.StatusOK, "")
	if body := r.object(t); body["permissions"] != "maintain" || idOf(t, body) != id || body["expired"] != false {
		t.Errorf("body: %s", r.Raw)
	}
	for _, body := range []string{`{"permissions":"maintain"}`, `{}`, ""} {
		twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPatch, world.Owner, path, body) })
		wantStatus(t, r, http.StatusOK, "")
	}
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPatch, world.Owner, path, `{"permissions":"moderate"}`) })
	wantStatus(t, r, http.StatusNotImplemented, "")
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPatch, "alice", path, `{"permissions":"read"}`) })
	wantStatus(t, r, http.StatusForbidden, msgNeedRepoAdmin)
	// The ID must be one of the repository's.
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.send(http.MethodPatch, world.Owner, fmt.Sprintf("/repos/acme/api/invitations/%d", id), `{"permissions":"read"}`)
	})
	wantStatus(t, r, http.StatusNotFound, "Not Found")

	// Only the invitee may accept: anyone else is told there's no such
	// invitation.
	accept := fmt.Sprintf("/user/repository_invitations/%d", id)
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPatch, "dave", accept, "") })
	wantStatus(t, r, http.StatusNotFound, "Not Found")
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPatch, "erin", accept, "")
	}, twintest.Want{Actor: "erin", Payload: orgdomain.CollaboratorInvitationAccepted{Repo: "acme/ops", User: "erin"}})
	if r.Status != http.StatusNoContent || r.Raw != "" {
		t.Fatalf("accept: status %d, body %q", r.Status, r.Raw)
	}
	if r.Header.Get("Deprecation") == "" || r.Header.Get("Sunset") == "" {
		t.Errorf("a 2022-11-28 accept has no Deprecation or Sunset (captured): %v", r.Header)
	}
	if got := f.get("erin", "/repos/acme/ops"); got.Status != http.StatusOK || !strings.Contains(got.Raw, `"maintain":true`) {
		t.Errorf("after accepting, erin reads acme/ops: %d %s", got.Status, got.Raw)
	}
	for _, c := range []struct{ method, login, path string }{
		{http.MethodPatch, "erin", accept},
		{http.MethodDelete, "erin", accept},
		{http.MethodDelete, world.Owner, path},
		{http.MethodPatch, world.Owner, path},
	} {
		twintest.WantNothingAppended(t, f.tw, func() { r = f.send(c.method, c.login, c.path, "") })
		wantStatus(t, r, http.StatusNotFound, "Not Found")
	}
}

// TestInvitationCancelAndDecline: the admin cancels one invitation, and only
// the invitee declines another.
func TestInvitationCancelAndDecline(t *testing.T) {
	f := newBase(t)
	var r reply
	id := f.inviteErin("acme/billing", "")
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodDelete, world.Owner, fmt.Sprintf("/repos/acme/billing/invitations/%d", id), "")
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.CollaboratorInvitationRemoved{Repo: "acme/billing", User: "erin"}})
	wantStatus(t, r, http.StatusNoContent, "")
	id = f.inviteErin("acme/billing", "")
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.send(http.MethodDelete, world.Owner, fmt.Sprintf("/user/repository_invitations/%d", id), "")
	})
	wantStatus(t, r, http.StatusNotFound, "Not Found")
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodDelete, "erin", fmt.Sprintf("/user/repository_invitations/%d", id), "")
	}, twintest.Want{Actor: "erin", Payload: orgdomain.CollaboratorInvitationDeclined{Repo: "acme/billing", User: "erin"}})
	wantStatus(t, r, http.StatusNoContent, "")
	if r.Header.Get("Deprecation") != "" {
		t.Errorf("a decline has Deprecation (believed not): %v", r.Header)
	}
	if got := f.get("erin", "/user/repository_invitations").list(t); len(got) != 0 {
		t.Errorf("erin's invitations after declining: %v", got)
	}
}

// TestInvitationExpiry: seven days on, an invitation reads as expired, can't
// be accepted (a 404, believed) or renewed by inviting again (not
// modelled), but can still be declined.
func TestInvitationExpiry(t *testing.T) {
	f := newBase(t)
	id := f.inviteErin("acme/ops", "")
	if _, err := f.tw.AdvanceClock(orgdomain.InvitationLifetime); err != nil {
		t.Fatal(err)
	}
	if got := f.get("erin", "/user/repository_invitations").list(t); len(got) != 1 || got[0]["expired"] != true {
		t.Fatalf("erin's invitations: %v", got)
	}
	path := fmt.Sprintf("/user/repository_invitations/%d", id)
	var r reply
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPatch, "erin", path, "") })
	wantStatus(t, r, http.StatusNotFound, "Not Found")
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Owner, "/repos/acme/ops/collaborators/erin", "") })
	wantStatus(t, r, http.StatusNotImplemented, "")
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodDelete, "erin", path, "")
	}, twintest.Want{Actor: "erin", Payload: orgdomain.CollaboratorInvitationDeclined{Repo: "acme/ops", User: "erin"}})
	wantStatus(t, r, http.StatusNoContent, "")
}

// TestMemberBelowBasePermission (card 272): a member can't be given less than
// the organisation's base permission, whether added or changed; someone from
// outside, and a member at the base, can.
func TestMemberBelowBasePermission(t *testing.T) {
	f := newBase(t)
	const path = "/repos/acme/ops/collaborators/"
	f.append(eventlog.By("owen", orgdomain.OrgSettingChanged{Org: "acme", DefaultRepositoryPermission: new(orgdomain.Write)}))
	for user, body := range map[string]string{
		world.Dana: `{"permission":"pull"}`,   // no grant of her own yet
		world.Bob:  `{"permission":"triage"}`, // a collaborator
	} {
		var r reply
		twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Owner, path+user, body) })
		name := map[string]string{world.Dana: "read", world.Bob: "triage"}[user]
		wantStatus(t, r, http.StatusUnprocessableEntity, "Cannot assign "+user+" permission of "+name)
	}
	wantStatus(t, f.send(http.MethodPut, world.Owner, path+world.Dana, `{"permission":"push"}`), http.StatusNoContent, "")
	wantStatus(t, f.send(http.MethodPut, world.Owner, path+world.Erin, `{"permission":"pull"}`), http.StatusCreated, "")
}

// TestRepoInvitationLimit (card 272): the 51st invitation to a repository in 24
// hours is refused, a cancelled one counting; a member added isn't one, and
// another repository has its own count.
func TestRepoInvitationLimit(t *testing.T) {
	f := newBase(t)
	for range orgdomain.RepoInvitationLimit {
		id := f.inviteErin("acme/ops", "")
		wantStatus(t, f.send(http.MethodDelete, world.Owner, fmt.Sprintf("/repos/acme/ops/invitations/%d", id), ""), http.StatusNoContent, "")
	}
	var r reply
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Owner, "/repos/acme/ops/collaborators/erin", "") })
	wantStatus(t, r, http.StatusUnprocessableEntity, msgValidationFailed)
	wantStatus(t, f.send(http.MethodPut, world.Owner, "/repos/acme/ops/collaborators/dana", ""), http.StatusNoContent, "")
	f.inviteErin("acme/api", "")
	// A day on, the first no longer counts.
	if _, err := f.tw.AdvanceClock(24 * time.Hour); err != nil {
		t.Fatal(err)
	}
	f.inviteErin("acme/ops", "")
}

// TestRemovedCollaboratorIsUnassigned (card 272): removing a collaborator
// takes them off the repository's issues and pull requests, a closed one too,
// and nobody else.
func TestRemovedCollaboratorIsUnassigned(t *testing.T) {
	f := newBase(t)
	open := f.send(http.MethodPost, world.Owner, "/repos/acme/api/issues", `{"title":"Shared","assignees":["alice","bob"]}`).object(t)
	shut := f.send(http.MethodPost, world.Owner, "/repos/acme/api/issues", `{"title":"Done","assignees":["alice"]}`).object(t)
	number := func(is map[string]any) string { return "/repos/acme/api/issues/" + jsonNumber(is["number"]) }
	wantStatus(t, f.send(http.MethodPatch, world.Owner, number(shut), `{"state":"closed"}`), http.StatusOK, "")
	wantStatus(t, f.send(http.MethodDelete, world.Owner, "/repos/acme/api/collaborators/alice", ""), http.StatusNoContent, "")
	for path, want := range map[string]string{number(open): "[bob]", number(shut): "[]", "/repos/acme/api/issues/3": "[]", "/repos/acme/api/pulls/3": "[]"} {
		var got []string
		list, _ := f.get(world.Owner, path).object(t)["assignees"].([]any)
		for _, a := range list {
			u, _ := a.(map[string]any)
			got = append(got, fmt.Sprint(u["login"]))
		}
		if fmt.Sprint(got) != want {
			t.Errorf("%s: assigned to %v, want %s", path, got, want)
		}
	}
	// Alice is still a member, so can be assigned again.
	wantStatus(t, f.send(http.MethodPost, world.Owner, number(open)+"/assignees", `{"assignees":["alice"]}`), http.StatusCreated, "")
}

// TestRemoveCollaboratorWithFork: GitHub deletes the removed collaborator's fork
// of a private repository, which isn't modelled; a public one's stays.
func TestRemoveCollaboratorWithFork(t *testing.T) {
	f := newBase(t)
	f.append(eventlog.By("owen", orgdomain.OrgSettingChanged{Org: "acme", MembersCanForkPrivateRepos: new(true)}))
	f.append(eventlog.By("bob", orgdomain.RepoForked{Source: "acme/ops", Owner: "bob", Name: "ops"}))
	f.append(eventlog.By("alice", orgdomain.RepoForked{Source: "acme/api", Owner: "alice", Name: "api"}))
	var r reply
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Owner, "/repos/acme/ops/collaborators/bob", "") })
	wantStatus(t, r, http.StatusNotImplemented, "")
	wantStatus(t, f.send(http.MethodDelete, world.Owner, "/repos/acme/api/collaborators/alice", ""), http.StatusNoContent, "")
	wantStatus(t, f.get(world.Alice, "/repos/alice/api"), http.StatusOK, "")
}
