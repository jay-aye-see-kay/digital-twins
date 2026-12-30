package rest

import (
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Organisation membership and invitation writes (card 076). Every answer
// but the rate limit's, a repeated invitation's and a second cancel's is
// believed (service_membership_write.go).

// userID is a user's ID as GET /users/{username} shows it.
func (f *fixture) userID(login string) int64 {
	f.t.Helper()
	return idOf(f.t, f.get(world.Owner, "/users/"+login).object(f.t))
}

func TestCreateInvitation(t *testing.T) { // POST /orgs/{org}/invitations
	f := newBase(t)
	erin := f.userID(world.Erin)
	body := fmt.Sprintf(`{"invitee_id":%d}`, erin)
	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPost, world.Owner, "/orgs/acme/invitations", body) },
		twintest.Want{Actor: world.Owner, Payload: orgdomain.MemberInvited{Org: world.Org, Invitee: world.Erin, Role: orgdomain.RoleMember}})
	wantStatus(t, r, http.StatusCreated, "")
	got := r.object(t)
	id := idOf(t, got)
	if got["login"] != world.Erin || got["role"] != "direct_member" || jsonNumber(got["team_count"]) != "0" {
		t.Errorf("the 201: %s", r.Raw)
	}
	if l := logins(t, f.get(world.Owner, "/orgs/acme/invitations"), "login"); !slices.Contains(l, world.Erin) {
		t.Errorf("pending invitations: %v", l)
	}
	if m := f.get(world.Erin, "/user/memberships/orgs/acme"); m.Status != http.StatusOK || m.object(t)["state"] != "pending" {
		t.Errorf("erin's membership: %d %s", m.Status, m.Raw)
	}

	// Again is the same invitation (captured); at another role isn't modelled.
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPost, world.Owner, "/orgs/acme/invitations", body) })
	wantStatus(t, r, http.StatusCreated, "")
	if idOf(t, r.object(t)) != id {
		t.Errorf("inviting again made another: %s", r.Raw)
	}
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Owner, "/orgs/acme/invitations", fmt.Sprintf(`{"invitee_id":%d,"role":"admin"}`, erin))
	})
	wantStatus(t, r, http.StatusNotImplemented, "")

	// By email, as an owner.
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Owner, "/orgs/acme/invitations", `{"email":"new@acme.test","role":"admin"}`)
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.MemberInvited{Org: world.Org, Email: "new@acme.test", Role: orgdomain.RoleAdmin}})
	wantStatus(t, r, http.StatusCreated, "")
	if got := r.object(t); got["login"] != nil || got["email"] != "new@acme.test" || got["role"] != "admin" {
		t.Errorf("an email invitation: %s", r.Raw)
	}

	for name, c := range map[string]struct {
		login, body string
		status      int
	}{
		"a member":       {world.Alice, body, http.StatusForbidden},
		"neither":        {world.Owner, `{"role":"admin"}`, http.StatusUnprocessableEntity},
		"both":           {world.Owner, fmt.Sprintf(`{"invitee_id":%d,"email":"x@acme.test"}`, erin), http.StatusUnprocessableEntity},
		"an active one":  {world.Owner, fmt.Sprintf(`{"invitee_id":%d}`, f.userID(world.Alice)), http.StatusUnprocessableEntity},
		"no such user":   {world.Owner, `{"invitee_id":999999}`, http.StatusUnprocessableEntity},
		"no such team":   {world.Owner, fmt.Sprintf(`{"invitee_id":%d,"team_ids":[999999]}`, f.userID(world.Frank)), http.StatusUnprocessableEntity},
		"a bad address":  {world.Owner, `{"email":"not an address"}`, http.StatusUnprocessableEntity},
		"no address":     {world.Owner, `{"email":""}`, http.StatusUnprocessableEntity},
		"billing":        {world.Owner, fmt.Sprintf(`{"invitee_id":%d,"role":"billing_manager"}`, f.userID(world.Frank)), http.StatusNotImplemented},
		"no write scope": {world.Bob, body, http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPost, c.login, "/orgs/acme/invitations", c.body) })
			wantStatus(t, r, c.status, "")
		})
	}
}

// TestInvitationTeams: an invitation's teams are listed under it and under
// each team, and accepting it makes the invitee a member of each.
func TestInvitationTeams(t *testing.T) {
	f := newBase(t)
	eng := idOf(t, f.get(world.Owner, "/orgs/acme/teams/engineering").object(t))
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Owner, "/orgs/acme/invitations", fmt.Sprintf(`{"invitee_id":%d,"team_ids":[%d]}`, f.userID(world.Frank), eng))
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.MemberInvited{Org: world.Org, Invitee: world.Frank, Role: orgdomain.RoleMember, Teams: []string{"engineering"}}})
	wantStatus(t, r, http.StatusCreated, "")
	id := idOf(t, r.object(t))
	if got := jsonNumber(r.object(t)["team_count"]); got != "1" {
		t.Errorf("team_count %s", got)
	}
	teams := f.get(world.Owner, fmt.Sprintf("/orgs/acme/invitations/%d/teams", id)).list(t)
	if len(teams) != 1 || teams[0]["slug"] != "engineering" {
		t.Errorf("the invitation's teams: %v", teams)
	}
	if l := logins(t, f.get(world.Owner, "/orgs/acme/teams/engineering/invitations"), "login"); !slices.Equal(l, []string{world.Frank}) {
		t.Errorf("the team's invitations: %v", l)
	}

	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPatch, world.Frank, "/user/memberships/orgs/acme", `{"state":"active"}`)
	}, twintest.Want{Actor: world.Frank, Payload: orgdomain.InvitationAccepted{Org: world.Org, Invitee: world.Frank}})
	wantStatus(t, r, http.StatusAccepted, "") // captured: org-lifecycle
	if got := r.object(t); got["state"] != "active" || got["role"] != "member" {
		t.Errorf("accepted: %s", r.Raw)
	}
	if l := logins(t, f.get(world.Owner, "/orgs/acme/teams/engineering/members"), "login"); !slices.Contains(l, world.Frank) {
		t.Errorf("engineering's members: %v", l)
	}
	if l := logins(t, f.get(world.Owner, "/orgs/acme/teams/engineering/invitations"), "login"); len(l) != 0 {
		t.Errorf("the team's invitations after: %v", l)
	}
	// Active already is the membership, nothing changed.
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPatch, world.Frank, "/user/memberships/orgs/acme", `{"state":"active"}`) })
	wantStatus(t, r, http.StatusOK, "")
	// Nobody invited erin.
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPatch, world.Erin, "/user/memberships/orgs/acme", `{"state":"active"}`) })
	wantStatus(t, r, http.StatusNotFound, "")
}

func TestCancelInvitation(t *testing.T) { // DELETE /orgs/{org}/invitations/{invitation_id}
	f := newBase(t)
	invs := f.get(world.Owner, "/orgs/acme/invitations").list(t)
	if len(invs) != 1 || invs[0]["login"] != world.Carol {
		t.Fatalf("invitations: %v", invs)
	}
	path := fmt.Sprintf("/orgs/acme/invitations/%d", idOf(t, invs[0]))
	var r reply
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Alice, path, "") })
	wantStatus(t, r, http.StatusForbidden, msgCancelInvitationNeedsOwner)
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Owner, path, "") },
		twintest.Want{Actor: world.Owner, Payload: orgdomain.OrgInvitationCancelled{Org: world.Org, Invitee: world.Carol}})
	wantStatus(t, r, http.StatusNoContent, "")
	if got := f.get(world.Owner, "/orgs/acme/invitations").list(t); len(got) != 0 {
		t.Errorf("after cancelling: %v", got)
	}
	if got := f.get(world.Carol, "/user/memberships/orgs/acme"); got.Status != http.StatusNotFound {
		t.Errorf("carol's membership after: %d", got.Status)
	}
	// Twice is 204 again (captured); an ID never an invitation 404.
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Owner, path, "") })
	wantStatus(t, r, http.StatusNoContent, "")
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Owner, "/orgs/acme/invitations/999999", "") })
	wantStatus(t, r, http.StatusNotFound, "")
}

// TestInvitationRateLimit: once the limit the harness set is spent, an
// invitation is the captured 422 and set-membership the captured 403.
func TestInvitationRateLimit(t *testing.T) {
	f := newBase(t)
	f.append(eventlog.By("twin", orgdomain.InvitationLimitsSet{RateLimit: new(1)}))
	r := f.send(http.MethodPost, world.Owner, "/orgs/acme/invitations", fmt.Sprintf(`{"invitee_id":%d}`, f.userID(world.Erin)))
	wantStatus(t, r, http.StatusCreated, "")
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Owner, "/orgs/acme/invitations", fmt.Sprintf(`{"invitee_id":%d}`, f.userID(world.Frank)))
	})
	wantStatus(t, r, http.StatusUnprocessableEntity, msgOverInvitationLimit)
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.send(http.MethodPut, world.Owner, "/orgs/acme/memberships/dana", `{"role":"admin"}`)
	})
	wantStatus(t, r, http.StatusForbidden, "You have exceeded the organization invitation rate limit of 1 per 24 hours")
	// A cancel doesn't count, and isn't refused.
	r = f.send(http.MethodDelete, world.Owner, "/orgs/acme/memberships/carol", "")
	wantStatus(t, r, http.StatusNoContent, "")
}

// TestFlaggedCantAccept: a flagged invitee's acceptance is refused with
// GitHub's 422 (captured: org-lifecycle 003), and she stays pending.
func TestFlaggedCantAccept(t *testing.T) {
	f := newBase(t)
	f.append(eventlog.By("twin", orgdomain.UserFlagged{Login: "carol"}))
	var r reply
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPatch, world.Carol, "/user/memberships/orgs/acme", `{"state":"active"}`) })
	wantStatus(t, r, http.StatusUnprocessableEntity, "You cannot accept this invitation because your account has been flagged. If you believe this is a mistake, please contact support.")
	if got := f.get(world.Owner, "/orgs/acme/memberships/carol").object(t); got["state"] != "pending" {
		t.Errorf("after: %v", got)
	}
}

// TestOrgInvitationExpiry: with a lifetime the harness set, carol's invitation
// has failed: it leaves the pending list for the failed one, she has no
// membership to accept, and inviting her again renews it.
func TestOrgInvitationExpiry(t *testing.T) {
	f := newBase(t)
	f.append(eventlog.By("twin", orgdomain.InvitationLimitsSet{Lifetime: new(60)}))
	failed := f.get(world.Owner, "/orgs/acme/failed_invitations").list(t)
	if len(failed) != 1 || failed[0]["login"] != world.Carol || failed[0]["failed_reason"] != msgInvitationExpired || failed[0]["failed_at"] == nil {
		t.Fatalf("failed invitations: %v", failed)
	}
	if got := f.get(world.Owner, "/orgs/acme/invitations").list(t); len(got) != 0 {
		t.Errorf("pending: %v", got)
	}
	var r reply
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPatch, world.Carol, "/user/memberships/orgs/acme", `{"state":"active"}`) })
	wantStatus(t, r, http.StatusNotFound, "")
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Owner, "/orgs/acme/invitations", fmt.Sprintf(`{"invitee_id":%d}`, f.userID(world.Carol)))
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.MemberInvited{Org: world.Org, Invitee: world.Carol, Role: orgdomain.RoleMember}})
	wantStatus(t, r, http.StatusCreated, "")
	if got := f.get(world.Owner, "/orgs/acme/failed_invitations").list(t); len(got) != 0 {
		t.Errorf("failed after renewing: %v", got)
	}
}

func TestSetMembership(t *testing.T) { // PUT /orgs/{org}/memberships/{username}
	f := newBase(t)
	var r reply
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Owner, "/orgs/acme/memberships/owen", `{"role":"member"}`) })
	wantStatus(t, r, http.StatusForbidden, msgLastOwner)
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Alice, "/orgs/acme/memberships/dana", `{"role":"admin"}`) })
	wantStatus(t, r, http.StatusForbidden, msgSetMembershipNeedsOwner)

	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Owner, "/orgs/acme/memberships/dana", `{"role":"admin"}`) },
		twintest.Want{Actor: world.Owner, Payload: orgdomain.MemberRoleChanged{Org: world.Org, Member: world.Dana, Role: orgdomain.RoleAdmin}})
	wantStatus(t, r, http.StatusOK, "")
	if got := r.object(t); got["role"] != "admin" || got["state"] != "active" {
		t.Errorf("dana: %s", r.Raw)
	}
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Owner, "/orgs/acme/memberships/dana", `{"role":"admin"}`) })
	wantStatus(t, r, http.StatusOK, "")

	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Owner, "/orgs/acme/memberships/erin", "") },
		twintest.Want{Actor: world.Owner, Payload: orgdomain.MemberInvited{Org: world.Org, Invitee: world.Erin, Role: orgdomain.RoleMember}})
	wantStatus(t, r, http.StatusOK, "")
	if got := r.object(t); got["state"] != "pending" {
		t.Errorf("erin: %s", r.Raw)
	}
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Owner, "/orgs/acme/memberships/erin", `{"role":"admin"}`) })
	wantStatus(t, r, http.StatusNotImplemented, "")
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Owner, "/orgs/acme/memberships/nosuchuser", "") })
	wantStatus(t, r, http.StatusNotFound, "")
}

// TestRemoveMembership: removing a member takes their teams and their
// access through the organisation, and leaves their direct grants, so
// they're an outside collaborator; removing a pending invitee cancels.
func TestRemoveMembership(t *testing.T) { // DELETE /orgs/{org}/memberships/{username}, /members/{username}
	f := newBase(t)
	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Owner, "/orgs/acme/members/bob", "") },
		twintest.Want{Actor: world.Owner, Payload: orgdomain.MemberRemoved{Org: world.Org, Member: world.Bob}})
	wantStatus(t, r, http.StatusNoContent, "")
	if l := logins(t, f.get(world.Owner, "/orgs/acme/members"), "login"); slices.Contains(l, world.Bob) {
		t.Errorf("members: %v", l)
	}
	if l := logins(t, f.get(world.Owner, "/orgs/acme/teams/engineering/members"), "login"); slices.Contains(l, world.Bob) {
		t.Errorf("engineering: %v", l)
	}
	if l := logins(t, f.get(world.Owner, "/orgs/acme/outside_collaborators"), "login"); !slices.Contains(l, world.Bob) {
		t.Errorf("outside collaborators: %v", l)
	}
	// Not a member: 204, nothing changed; a pending invitee isn't modelled.
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Owner, "/orgs/acme/members/erin", "") })
	wantStatus(t, r, http.StatusNoContent, "")
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Owner, "/orgs/acme/members/carol", "") })
	wantStatus(t, r, http.StatusNotImplemented, "")
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Owner, "/orgs/acme/members/owen", "") })
	wantStatus(t, r, http.StatusForbidden, msgLastOwner)

	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Owner, "/orgs/acme/memberships/carol", "") },
		twintest.Want{Actor: world.Owner, Payload: orgdomain.MemberRemoved{Org: world.Org, Member: world.Carol}})
	wantStatus(t, r, http.StatusNoContent, "")
	if got := f.get(world.Owner, "/orgs/acme/invitations").list(t); len(got) != 0 {
		t.Errorf("invitations: %v", got)
	}
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Owner, "/orgs/acme/memberships/erin", "") })
	wantStatus(t, r, http.StatusNotFound, "")
}

// TestPublicMembership: a member publicises and conceals only their own.
func TestPublicMembership(t *testing.T) { // PUT, DELETE /orgs/{org}/public_members/{username}
	f := newBase(t)
	f.append(eventlog.By("twin", orgdomain.TokenIssued{Token: "bob-org", Login: "bob", Scopes: []string{"write:org"}}))
	bob := "token:bob-org"
	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPut, bob, "/orgs/acme/public_members/bob", "") },
		twintest.Want{Actor: world.Bob, Payload: orgdomain.MembershipPublicised{Org: world.Org, Member: world.Bob}})
	wantStatus(t, r, http.StatusNoContent, "")
	if l := logins(t, f.get("", "/orgs/acme/public_members"), "login"); !slices.Contains(l, world.Bob) {
		t.Errorf("public members: %v", l)
	}
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPut, bob, "/orgs/acme/public_members/bob", "") })
	wantStatus(t, r, http.StatusNoContent, "")
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPut, bob, "/orgs/acme/public_members/dana", "") })
	wantStatus(t, r, http.StatusForbidden, msgOwnMembershipOnly)
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Bob, "/orgs/acme/public_members/bob", "") })
	wantStatus(t, r, http.StatusNotFound, "")

	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodDelete, bob, "/orgs/acme/public_members/bob", "") },
		twintest.Want{Actor: world.Bob, Payload: orgdomain.MembershipConcealed{Org: world.Org, Member: world.Bob}})
	wantStatus(t, r, http.StatusNoContent, "")
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodDelete, bob, "/orgs/acme/public_members/bob", "") })
	wantStatus(t, r, http.StatusNoContent, "")
}

// TestOutsideCollaboratorWrites: removing dave takes every repository of
// acme from him; converting mia keeps what her teams gave her as direct
// grants.
func TestOutsideCollaboratorWrites(t *testing.T) { // DELETE, PUT /orgs/{org}/outside_collaborators/{username}
	f := newBase(t)
	var r reply
	// A member who isn't an owner (captured: org-lifecycle 022 and 030).
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Alice, "/orgs/acme/outside_collaborators/bob", "") })
	wantStatus(t, r, http.StatusNotFound, "")
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Alice, "/orgs/acme/outside_collaborators/dave", "") })
	wantStatus(t, r, http.StatusForbidden, msgRemoveOutsideNeedsOwner)
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Owner, "/orgs/acme/outside_collaborators/alice", "") })
	wantStatus(t, r, http.StatusUnprocessableEntity, msgOutsideIsMember)
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Owner, "/orgs/acme/outside_collaborators/dave", "") },
		twintest.Want{Actor: world.Owner, Payload: orgdomain.OutsideCollaboratorRemoved{Org: world.Org, User: world.Dave}})
	wantStatus(t, r, http.StatusNoContent, "")
	if got := f.get(world.Dave, "/repos/acme/billing"); got.Status != http.StatusNotFound {
		t.Errorf("dave reads acme/billing: %d", got.Status)
	}
	if l := logins(t, f.get(world.Owner, "/orgs/acme/outside_collaborators"), "login"); slices.Contains(l, world.Dave) {
		t.Errorf("outside collaborators: %v", l)
	}
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Owner, "/orgs/acme/outside_collaborators/dave", "") })
	wantStatus(t, r, http.StatusNoContent, "")

	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Owner, "/orgs/acme/outside_collaborators/mia", "") },
		twintest.Want{Actor: world.Owner, Payload: orgdomain.MemberConvertedToOutsideCollaborator{Org: world.Org, Member: world.Mia}})
	wantStatus(t, r, http.StatusNoContent, "")
	if l := logins(t, f.get(world.Owner, "/orgs/acme/outside_collaborators"), "login"); !slices.Contains(l, world.Mia) {
		t.Errorf("outside collaborators: %v", l)
	}
	if got := f.get(world.Owner, "/repos/acme/billing/collaborators/mia/permission").object(t); got["role_name"] != "triage" {
		t.Errorf("mia on acme/billing: %v", got)
	}
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Owner, "/orgs/acme/outside_collaborators/erin", "") })
	wantStatus(t, r, http.StatusForbidden, msgNotAMember)
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Owner, "/orgs/acme/outside_collaborators/owen", "") })
	wantStatus(t, r, http.StatusForbidden, msgLastOwner)
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPut, world.Owner, "/orgs/acme/outside_collaborators/tom", `{"async":true}`)
	},
		twintest.Want{Actor: world.Owner, Payload: orgdomain.MemberConvertedToOutsideCollaborator{Org: world.Org, Member: world.Tom}})
	wantStatus(t, r, http.StatusAccepted, "")
}
