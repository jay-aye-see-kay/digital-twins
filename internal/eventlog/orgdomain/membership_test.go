package orgdomain_test

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// TestOrgInvitationRules (card 076): invitations by email, to teams, and
// their cancelling.
func TestOrgInvitationRules(t *testing.T) {
	t.Parallel()

	w := base(t)
	refused := refuser(t, w)
	w.do("alice", orgdomain.TeamCreated{Org: "acme", Name: "Ops", Privacy: orgdomain.TeamClosed})
	refused("alice", orgdomain.MemberInvited{Org: "acme", Role: orgdomain.RoleMember}, eventlog.ErrInvalid, "neither invitee nor email")
	refused("alice", orgdomain.MemberInvited{Org: "acme", Invitee: "carol", Email: "c@example.com", Role: orgdomain.RoleMember}, eventlog.ErrInvalid, "both")
	refused("alice", orgdomain.MemberInvited{Org: "acme", Email: "not an address", Role: orgdomain.RoleMember}, eventlog.ErrInvalid, "a bad address")
	refused("alice", orgdomain.MemberInvited{Org: "acme", Invitee: "carol", Role: orgdomain.RoleMember, Teams: []string{"nope"}}, eventlog.ErrReference, "an unknown team")
	refused("alice", orgdomain.MemberInvited{Org: "acme", Invitee: "carol", Role: orgdomain.RoleMember, Teams: []string{"ops", "OPS"}}, eventlog.ErrInvalid, "a team twice")

	w.do("alice", orgdomain.MemberInvited{Org: "acme", Email: "Erin@Example.com", Role: orgdomain.RoleMember})
	refused("alice", orgdomain.MemberInvited{Org: "acme", Email: "erin@example.com", Role: orgdomain.RoleMember}, eventlog.ErrExists, "the same address, any case")
	refused("bob", orgdomain.OrgInvitationCancelled{Org: "acme", Email: "erin@example.com"}, eventlog.ErrNotAllowed, "a member cancelling")
	w.do("alice", orgdomain.OrgInvitationCancelled{Org: "acme", Email: "erin@example.com"})
	refused("alice", orgdomain.OrgInvitationCancelled{Org: "acme", Email: "erin@example.com"}, eventlog.ErrReference, "cancelling twice")

	w.do("alice", orgdomain.MemberInvited{Org: "acme", Invitee: "carol", Role: orgdomain.RoleMember, Teams: []string{"ops"}})
	refused("alice", orgdomain.MemberInvited{Org: "acme", Invitee: "carol", Role: orgdomain.RoleMember}, eventlog.ErrExists, "a pending invitee again")
	w.do("carol", orgdomain.InvitationAccepted{Org: "acme", Invitee: "carol"})
	refused("alice", orgdomain.TeamMemberAdded{Org: "acme", Team: "ops", Member: "carol", Role: orgdomain.TeamMember}, eventlog.ErrExists, "carol joined ops on accepting")
}

// TestOrgInvitationExpiry: with a lifetime the harness set, an invitation
// older than it can't be accepted and may be made again; a lifetime of 0
// brings it back, as the lifetime in force is read when asked.
func TestOrgInvitationExpiry(t *testing.T) {
	t.Parallel()

	w := base(t)
	refused := refuser(t, w)
	refused("alice", orgdomain.InvitationLimitsSet{Lifetime: new(1)}, eventlog.ErrNotAllowed, "a user setting the limits")
	refused(orgdomain.HarnessActor, orgdomain.InvitationLimitsSet{}, eventlog.ErrInvalid, "no limits")
	refused(orgdomain.HarnessActor, orgdomain.InvitationLimitsSet{RateLimit: new(-1)}, eventlog.ErrInvalid, "a negative rate limit")
	refused(orgdomain.HarnessActor, orgdomain.InvitationLimitsSet{Lifetime: new(orgdomain.MaxInvitationLifetime + 1)}, eventlog.ErrInvalid, "a lifetime too long")

	w.do(orgdomain.HarnessActor, orgdomain.InvitationLimitsSet{Lifetime: new(1)})
	w.do("alice", orgdomain.MemberInvited{Org: "acme", Invitee: "carol", Role: orgdomain.RoleMember})
	w.do("alice", orgdomain.RepoCreated{Owner: "acme", Name: "later", Visibility: orgdomain.Public}) // a second passes
	refused("carol", orgdomain.InvitationAccepted{Org: "acme", Invitee: "carol"}, eventlog.ErrNotAllowed, "accepting an expired invitation")
	w.do(orgdomain.HarnessActor, orgdomain.InvitationLimitsSet{Lifetime: new(0)})
	w.do("carol", orgdomain.InvitationAccepted{Org: "acme", Invitee: "carol"})

	w.do(orgdomain.HarnessActor, orgdomain.InvitationLimitsSet{Lifetime: new(3)})
	w.do("alice", orgdomain.MemberInvited{Org: "acme", Invitee: "dave", Role: orgdomain.RoleMember})
	refused("alice", orgdomain.MemberInvited{Org: "acme", Invitee: "dave", Role: orgdomain.RoleMember}, eventlog.ErrExists, "inviting again while live")
	for _, name := range []string{"later2", "later3", "later4"} {
		w.do("alice", orgdomain.RepoCreated{Owner: "acme", Name: name, Visibility: orgdomain.Public})
	}
	w.do("alice", orgdomain.MemberInvited{Org: "acme", Invitee: "dave", Role: orgdomain.RoleAdmin}) // renewed
	w.do("dave", orgdomain.InvitationAccepted{Org: "acme", Invitee: "dave"})
}

// TestOutsideCollaboratorRules: converting a member keeps what their teams
// gave them as direct grants; removing an outside collaborator takes every
// grant on the organisation's repositories.
func TestOutsideCollaboratorRules(t *testing.T) {
	t.Parallel()

	w := base(t)
	refused := refuser(t, w)
	w.do("alice", orgdomain.TeamCreated{Org: "acme", Name: "Ops", Privacy: orgdomain.TeamClosed})
	w.do("alice", orgdomain.TeamRepoAdded{Org: "acme", Team: "ops", Repo: "acme/api", Permission: orgdomain.Maintain})
	w.do("alice", orgdomain.TeamMemberAdded{Org: "acme", Team: "ops", Member: "bob", Role: orgdomain.TeamMember})

	refused("bob", orgdomain.MemberConvertedToOutsideCollaborator{Org: "acme", Member: "bob"}, eventlog.ErrNotAllowed, "a member converting")
	refused("alice", orgdomain.MemberConvertedToOutsideCollaborator{Org: "acme", Member: "alice"}, eventlog.ErrNotAllowed, "converting the last owner")
	refused("alice", orgdomain.MemberConvertedToOutsideCollaborator{Org: "acme", Member: "carol"}, eventlog.ErrReference, "converting a non-member")
	refused("alice", orgdomain.OutsideCollaboratorRemoved{Org: "acme", User: "bob"}, eventlog.ErrInvalid, "removing a member as outside")
	refused("alice", orgdomain.OutsideCollaboratorRemoved{Org: "acme", User: "carol"}, eventlog.ErrReference, "removing someone with nothing")

	w.do("alice", orgdomain.MemberConvertedToOutsideCollaborator{Org: "acme", Member: "bob"})
	if !w.org.IsOutsideCollaborator("acme", "bob") || !w.reads("bob", "acme/api") {
		t.Error("bob lost his team's grant on conversion")
	}
	if w.reads("bob", "acme/web") && !w.reads("carol", "acme/web") {
		t.Error("bob reads acme/web other than as anyone does")
	}
	refused("alice", orgdomain.TeamMemberAdded{Org: "acme", Team: "ops", Member: "bob", Role: orgdomain.TeamMember}, eventlog.ErrReference, "an outside collaborator joining a team")

	w.do("alice", orgdomain.OutsideCollaboratorRemoved{Org: "acme", User: "bob"})
	if w.org.IsOutsideCollaborator("acme", "bob") || w.reads("bob", "acme/api") {
		t.Error("bob kept a grant")
	}
}
