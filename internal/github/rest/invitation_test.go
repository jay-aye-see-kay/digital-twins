package rest

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// erin, who isn't a member of acme, is invited to the private acme/ops with
// read and accepts, as charlie was in the org-reads capture.
func TestRepositoryInvitation(t *testing.T) {
	f := newBase(t)
	f.append(eventlog.By("owen", orgdomain.CollaboratorInvited{Repo: "acme/ops", User: "erin", Permission: orgdomain.Read}))

	// Pending: only an admin lists it (a writer and a reader get the 403), the
	// invitee can't see the repository, and isn't a collaborator yet.
	statuses(t, f, "/repos/acme/ops/invitations", map[string]int{owen: 200, alice: 403, dana: 403, erin: 404, anon: 401})
	if msg, docs, _ := errorOf(t, f.get(alice, "/repos/acme/ops/invitations")); msg != "Must have admin rights to Repository." ||
		docs != "https://docs.github.com/rest/collaborators/invitations#list-repository-invitations" {
		t.Errorf("403: %q %q", msg, docs)
	}
	list := f.get(owen, "/repos/acme/ops/invitations").list(t)
	if len(list) != 1 {
		t.Fatalf("invitations: %v", list)
	}
	in := list[0]
	if str(t, sub(t, in, "invitee"), "login") != erin || str(t, sub(t, in, "inviter"), "login") != owen ||
		str(t, in, "permissions") != "read" || in["expired"] != false || !strings.HasPrefix(str(t, in, "node_id"), "RI_") ||
		str(t, in, "html_url") != "https://github.com/acme/ops/invitations" ||
		!strings.HasSuffix(str(t, in, "url"), "/user/repository_invitations/"+jsonNumber(in["id"])) {
		t.Errorf("invitation: %v", in)
	}
	// The repository is its identity and URL templates only (captured).
	repo := sub(t, in, "repository")
	if _, ok := repo["created_at"]; ok || str(t, repo, "full_name") != "acme/ops" || repo["private"] != true || len(repo) != 46 {
		t.Errorf("invitation's repository has %d keys: %v", len(repo), repo)
	}
	if got := f.get(erin, "/user/repository_invitations").list(t); len(got) != 1 || str(t, sub(t, got[0], "repository"), "full_name") != "acme/ops" {
		t.Errorf("erin's invitations: %v", got)
	}
	statuses(t, f, "/user/repository_invitations", map[string]int{alice: 200, anon: 401})
	if got := f.get(alice, "/user/repository_invitations").list(t); len(got) != 0 {
		t.Errorf("alice's invitations: %v", got)
	}
	statuses(t, f, "/repos/acme/ops", map[string]int{erin: 404})
	statuses(t, f, "/repos/acme/ops/collaborators/erin", map[string]int{owen: 404})
	if got := str(t, f.get(owen, "/repos/acme/ops/collaborators/erin/permission").object(t), "permission"); got != "none" {
		t.Errorf("pending invitee's permission: %q", got)
	}
	if got := logins(t, f.get(owen, "/orgs/acme/outside_collaborators"), "login"); !slices.Equal(got, []string{dave}) {
		t.Errorf("outside collaborators while pending: %v", got)
	}

	// Accepted: the grant takes effect and the invitation is gone.
	f.append(eventlog.By("erin", orgdomain.CollaboratorInvitationAccepted{Repo: "acme/ops", User: "erin"}))
	statuses(t, f, "/repos/acme/ops", map[string]int{erin: 200})
	statuses(t, f, "/repos/acme/ops/collaborators/erin", map[string]int{owen: 204, alice: 204})
	statuses(t, f, "/repos/acme/ops/collaborators", map[string]int{erin: 404}) // read, on a private repository (captured)
	if got := f.get(owen, "/repos/acme/ops/invitations").list(t); len(got) != 0 {
		t.Errorf("invitations after accepting: %v", got)
	}
	if got := f.get(erin, "/user/repository_invitations").list(t); len(got) != 0 {
		t.Errorf("erin's invitations after accepting: %v", got)
	}
	if got := logins(t, f.get(owen, "/orgs/acme/outside_collaborators"), "login"); !slices.Equal(got, []string{dave, erin}) {
		t.Errorf("outside collaborators: %v", got)
	}
	if got := logins(t, f.get(owen, "/repos/acme/ops/collaborators?affiliation=outside"), "login"); !slices.Equal(got, []string{erin}) {
		t.Errorf("outside collaborators of acme/ops: %v", got)
	}
	if got := fullNames(t, f, erin, "/user/repos"); !slices.Contains(got, "acme/ops") {
		t.Errorf("erin's repositories: %v", got)
	}
}

func TestCheckCollaborator(t *testing.T) { // GET .../collaborators/{user}
	f := readBase(t)
	// A collaborator by any affiliation is 204: the owner, a writer, a reader
	// by the base permission; anyone else, or an unknown user, 404.
	for user, want := range map[string]int{owen: 204, alice: 204, dana: 204, erin: 404, "nosuchuser": 404} {
		if got := f.get(owen, "/repos/acme/api/collaborators/"+user); got.Status != want {
			t.Errorf("%s: %d, want %d", user, got.Status, want)
		}
	}
	// It needs push access: a reader gets the 404 on a private repository
	// (captured: org-reads), and the list's 403 on a public one (captured for
	// a non-member: org-users 549 and 550; believed for a member with read).
	statuses(t, f, "/repos/acme/ops/collaborators/owen", map[string]int{alice: 204, dana: 404, erin: 404, anon: 401})
	statuses(t, f, "/repos/acme/api/collaborators/owen", map[string]int{dana: 403, erin: 403})
	if msg, _, _ := errorOf(t, f.get(erin, "/repos/acme/api/collaborators/owen")); msg != "Must have push access to view repository collaborators." {
		t.Errorf("403: %q", msg)
	}
	if msg, docs, _ := errorOf(t, f.get(dana, "/repos/acme/ops/collaborators/owen")); msg != "Not Found" ||
		docs != "https://docs.github.com/rest/collaborators/collaborators#check-if-a-user-is-a-repository-collaborator" {
		t.Errorf("404: %q %q", msg, docs)
	}
}

// jsonNumber is a decoded JSON number as its digits.
func jsonNumber(v any) string {
	n, _ := v.(float64)
	return strconv.FormatFloat(n, 'f', -1, 64)
}

// TestRepositoryInvitationByAnApp: an App's bot may add a collaborator
// (optable), so it can be an invitation's inviter, rendered as the bot
// account in the invitation, the repository's list and the invitee's
// (believed: no capture has a bot's invitation).
func TestRepositoryInvitationByAnApp(t *testing.T) {
	f := newBase(t)
	f.append(eventlog.By("owen", orgdomain.AppRegistered{Slug: "builder", Name: "Builder", Owner: "acme"}),
		eventlog.By("owen", orgdomain.AppInstalled{App: "builder", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"administration": "write", "metadata": "read"}}),
		eventlog.By("twin", orgdomain.TokenIssued{Token: "builder-token", Login: "builder[bot]"}))
	r := f.send(http.MethodPut, "token:builder-token", "/repos/acme/ops/collaborators/erin", `{"permission":"triage"}`)
	wantStatus(t, r, http.StatusCreated, "")
	inviter := func(in map[string]any) {
		t.Helper()
		if who := sub(t, in, "inviter"); who["login"] != "builder[bot]" || who["type"] != "Bot" ||
			who["html_url"] != "https://github.com/apps/builder" {
			t.Errorf("inviter: %v", who)
		}
	}
	inviter(r.object(t))
	for _, c := range []struct{ v, path string }{{owen, "/repos/acme/ops/invitations"}, {erin, "/user/repository_invitations"}} {
		r := f.get(c.v, c.path)
		wantStatus(t, r, http.StatusOK, "")
		if l := r.list(t); len(l) != 1 {
			t.Errorf("%s: %s", c.path, r.Raw)
		} else {
			inviter(l[0])
		}
	}
}
