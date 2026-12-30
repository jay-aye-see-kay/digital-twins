package rest

import (
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestOrgBlocks: an owner blocks an outside collaborator and a pending
// invitee through REST; each is one UserBlocked, takes what the block takes,
// and reads back from the lists (card 078).
func TestOrgBlocks(t *testing.T) {
	f := newBase(t)
	empty := f.get(world.Owner, "/orgs/acme/blocks")
	if empty.Status != http.StatusOK || empty.Raw != "[]" || empty.Header.Get("ETag") == "" {
		t.Fatalf("the owner's empty list: %d %s %v", empty.Status, empty.Raw, empty.Header)
	}
	wantStatus(t, f.get(world.Owner, "/orgs/acme/blocks/dave"), http.StatusNotFound, "Not Found")
	if r := f.get("dave", "/repos/acme/billing"); r.Status != http.StatusOK {
		t.Fatalf("dave can't read acme/billing before the block: %d", r.Status)
	}

	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Owner, "/orgs/acme/blocks/Dave", "") },
		twintest.Want{Actor: world.Owner, Payload: orgdomain.UserBlocked{Blocker: "acme", User: "dave"}})
	if r.Status != http.StatusNoContent || r.Raw != "" {
		t.Fatalf("block: %d %q", r.Status, r.Raw)
	}
	if r := f.get(world.Owner, "/orgs/acme/blocks/dave"); r.Status != http.StatusNoContent {
		t.Errorf("check after the block: %d", r.Status)
	}
	// The outside collaborator's grant is gone with the block.
	wantStatus(t, f.get("dave", "/repos/acme/billing"), http.StatusNotFound, "Not Found")
	if strings.Contains(f.get(world.Owner, "/orgs/acme/outside_collaborators").Raw, `"login":"dave"`) {
		t.Error("dave is still an outside collaborator")
	}
	// Adding them back is refused while blocked (card 075's handler).
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Owner, "/repos/acme/billing/collaborators/dave", "") })
	wantStatus(t, r, http.StatusUnprocessableEntity, msgBlockedCollaborator)
	// The pending invitee's invitation is cancelled.
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Owner, "/orgs/acme/blocks/carol", "") },
		twintest.Want{Actor: world.Owner, Payload: orgdomain.UserBlocked{Blocker: "acme", User: "carol"}})
	if strings.Contains(f.get(world.Owner, "/orgs/acme/invitations").Raw, `"login":"carol"`) {
		t.Error("carol's invitation survived the block")
	}
	if got := logins(t, f.get(world.Owner, "/orgs/acme/blocks"), "login"); strings.Join(got, ",") != "dave,carol" {
		t.Errorf("list: %v, want dave then carol", got)
	}
	page := f.get(world.Owner, "/orgs/acme/blocks?per_page=1")
	if got := logins(t, page, "login"); len(got) != 1 || got[0] != "dave" {
		t.Errorf("page 1: %v", got)
	}
	if link := page.Header.Get("Link"); !strings.Contains(link, `/orgs/acme/blocks?per_page=1&page=2>; rel="next"`) {
		t.Errorf("page 1's Link: %q", link)
	}

	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Owner, "/orgs/acme/blocks/dave", "") },
		twintest.Want{Actor: world.Owner, Payload: orgdomain.UserUnblocked{Blocker: "acme", User: "dave"}})
	if r.Status != http.StatusNoContent {
		t.Errorf("unblock: %d %s", r.Status, r.Raw)
	}
	// Nothing comes back by itself.
	wantStatus(t, f.get("dave", "/repos/acme/billing"), http.StatusNotFound, "Not Found")
}

// TestOrgBlockRefusals: every refusal appends nothing and leaves the clock.
func TestOrgBlockRefusals(t *testing.T) {
	f := newBase(t)
	f.append(eventlog.By("owen", orgdomain.TokenIssued{Token: "owen-repo", Login: "owen", Scopes: []string{"repo"}}),
		eventlog.By("owen", orgdomain.UserBlocked{Blocker: "acme", User: "erin"}))
	cases := []struct {
		name, method, login, path string
		status                    int
		message                   string
	}{
		{"anonymous", http.MethodPut, "", "/orgs/acme/blocks/dave", http.StatusUnauthorized, "Requires authentication"},
		{"the App's bot", http.MethodPut, world.AppBot, "/orgs/acme/blocks/dave", http.StatusForbidden, "Resource not accessible by integration"},
		{"a member", http.MethodPut, "alice", "/orgs/acme/blocks/dave", http.StatusNotFound, "Not Found"},
		{"a token without admin:org", http.MethodPut, "token:owen-repo", "/orgs/acme/blocks/dave", http.StatusNotFound, "Not Found"},
		{"no such user", http.MethodPut, world.Owner, "/orgs/acme/blocks/nobody", http.StatusNotFound, "Not Found"},
		{"an organisation", http.MethodPut, world.Owner, "/orgs/acme/blocks/acme", http.StatusNotFound, "Not Found"},
		{"a member blocked", http.MethodPut, world.Owner, "/orgs/acme/blocks/bob", http.StatusUnprocessableEntity, msgBlockMember},
		{"the owner blocking themselves", http.MethodPut, world.Owner, "/orgs/acme/blocks/owen", http.StatusUnprocessableEntity, msgBlockMember},
		{"already blocked", http.MethodPut, world.Owner, "/orgs/acme/blocks/erin", http.StatusUnprocessableEntity, msgAlreadyBlocked},
		// A 204 that changes nothing (captured: org-writes blocks).
		{"unblocking someone not blocked", http.MethodDelete, world.Owner, "/orgs/acme/blocks/dave", http.StatusNoContent, ""},
		{"a member unblocking", http.MethodDelete, "alice", "/orgs/acme/blocks/erin", http.StatusNotFound, "Not Found"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var r reply
			twintest.WantNothingAppended(t, f.tw, func() { r = f.send(c.method, c.login, c.path, "") })
			wantStatus(t, r, c.status, c.message)
		})
	}
	// The reads: a member's are 404s (captured), the owner's repo token
	// reads (admin:org, repo accepted).
	wantStatus(t, f.get("alice", "/orgs/acme/blocks"), http.StatusNotFound, "Not Found")
	wantStatus(t, f.get("alice", "/orgs/acme/blocks/erin"), http.StatusNotFound, "Not Found")
	if r := f.get("token:owen-repo", "/orgs/acme/blocks/erin"); r.Status != http.StatusNoContent {
		t.Errorf("an owner's repo token checking: %d", r.Status)
	}
}

// TestUserBlocks: the viewer's own blocks, with the user scope.
func TestUserBlocks(t *testing.T) {
	f := newBase(t)
	if r := f.get("alice", "/repos/frank/notes"); r.Status != http.StatusOK {
		t.Fatalf("alice can't read frank/notes before the block: %d", r.Status)
	}
	if r := f.get("frank", "/user/blocks"); r.Status != http.StatusOK || r.Raw != "[]" {
		t.Fatalf("empty list: %d %s", r.Status, r.Raw)
	}
	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPut, "frank", "/user/blocks/alice", "") },
		twintest.Want{Actor: "frank", Payload: orgdomain.UserBlocked{Blocker: "frank", User: "alice"}})
	if r.Status != http.StatusNoContent {
		t.Fatalf("block: %d %s", r.Status, r.Raw)
	}
	// alice's grant on frank's repository went with it.
	wantStatus(t, f.get("alice", "/repos/frank/notes"), http.StatusNotFound, "Not Found")
	if got := logins(t, f.get("frank", "/user/blocks"), "login"); len(got) != 1 || got[0] != "alice" {
		t.Errorf("list: %v", got)
	}
	if r := f.get("frank", "/user/blocks/ALICE"); r.Status != http.StatusNoContent {
		t.Errorf("check: %d", r.Status)
	}
	// Someone else's blocks are their own.
	wantStatus(t, f.get("bob", "/user/blocks/alice"), http.StatusNotFound, "Not Found")

	f.append(eventlog.By("frank", orgdomain.TokenIssued{Token: "frank-repo", Login: "frank", Scopes: []string{"repo"}}))
	cases := []struct {
		name, method, login, path string
		status                    int
		message                   string
	}{
		{"anonymous", http.MethodPut, "", "/user/blocks/bob", http.StatusUnauthorized, "Requires authentication"},
		{"a token without user", http.MethodPut, "token:frank-repo", "/user/blocks/bob", http.StatusNotFound, "Not Found"},
		{"themselves", http.MethodPut, "frank", "/user/blocks/frank", http.StatusUnprocessableEntity, msgBlockSelf},
		{"twice", http.MethodPut, "frank", "/user/blocks/alice", http.StatusUnprocessableEntity, msgAlreadyBlocked},
		{"no such user", http.MethodPut, "frank", "/user/blocks/nobody", http.StatusNotFound, "Not Found"},
		{"unblocking someone not blocked", http.MethodDelete, "frank", "/user/blocks/bob", http.StatusNoContent, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var r reply
			twintest.WantNothingAppended(t, f.tw, func() { r = f.send(c.method, c.login, c.path, "") })
			wantStatus(t, r, c.status, c.message)
		})
	}
	wantStatus(t, f.get("token:frank-repo", "/user/blocks"), http.StatusNotFound, "Not Found")

	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodDelete, "frank", "/user/blocks/alice", "") },
		twintest.Want{Actor: "frank", Payload: orgdomain.UserUnblocked{Blocker: "frank", User: "alice"}})
	if r.Status != http.StatusNoContent {
		t.Errorf("unblock: %d %s", r.Status, r.Raw)
	}
	wantStatus(t, f.get("frank", "/user/blocks/alice"), http.StatusNotFound, "Not Found")
}
