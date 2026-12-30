package agreement

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// membershipWrite is one REST write of TestMembershipWritesReadBackAcrossAPIs,
// compared after unless quiet (the next write finishes what it began).
type membershipWrite struct {
	step, method, path string
	v                  world.Viewer
	body               string
	status             int
	quiet              bool
}

// membershipWriter sends a membership test's writes and compares the
// membership entities after each.
type membershipWriter struct {
	t   *testing.T
	en  *env
	cl  *client
	org world.Viewer // frank's token with write:org
}

func (w membershipWriter) send(m membershipWrite) response {
	w.t.Helper()
	r := w.cl.send(m.method, m.path, m.v.Token, "", m.body)
	if r.status != m.status {
		w.t.Fatalf("%s: %d %s", m.step, r.status, r.raw)
	}
	if !m.quiet {
		w.agree()
	}
	return r
}

// agree compares what the writes change. Frank, not erin, is the one
// invited: erin is the public's stand-in on GraphQL, so she stays outside
// acme.
func (w membershipWriter) agree() {
	w.t.Helper()
	t, en := w.t, w.en
	orgViewers := []string{"owen", "alice", "dave", "erin", ""}
	entityAgrees(t, en, pendingMembers(), "acme", orgViewers...)
	entityAgrees(t, en, members(), "acme", orgViewers...)
	entityAgrees(t, en, memberCheck(), "acme/frank", orgViewers...)
	entityAgrees(t, en, outsideCollaborators(), "acme", "owen", "alice")
	entityAgrees(t, en, membershipRole(), "acme/frank", "owen", "alice")
	entityAgrees(t, en, teamMembers(), "acme/engineering", "owen", "alice")
	entityAgrees(t, en, teamInvitations(), "acme/engineering", "owen", "alice", "dana", "erin") // card 085
	entityAgrees(t, en, viewerMemberships(), "", "frank", "carol", "dave")
	agreesAs(t, en, viewerMemberships(), "", w.org)
}

// TestMembershipWritesReadBackAcrossAPIs (card 076): each organisation
// membership and invitation write, made through REST (and
// removeOutsideCollaborator through GraphQL), reads back the same through
// both APIs, as the membership entities compare it: the pending members, the
// members and their roles, the membership checks, the viewer's memberships,
// the outside collaborators, and a team's members.
func TestMembershipWritesReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	en := newEnv(t)
	en.appendEvents(eventlog.By("frank", orgdomain.TokenIssued{Token: "frank-write-org", Login: "frank", Scopes: []string{"read:org", "repo", "write:org"}}))
	w := membershipWriter{t: t, en: en, cl: en.client(t, "", 100), org: world.Viewer{Kind: "frank with write:org", Login: "frank", Token: "frank-write-org"}}
	owen, frank := viewerNamed("owen"), viewerNamed("frank")
	w.agree()
	get := func(path string) any {
		return w.send(membershipWrite{step: path, method: http.MethodGet, path: path, v: owen, status: http.StatusOK, quiet: true}).body
	}
	frankID, engID := fmt.Sprint(obj(get("/users/frank"))["id"]), fmt.Sprint(obj(get("/orgs/acme/teams/engineering"))["id"])

	// Carol's invitation cancelled first: with two pending, REST lists
	// invitations by when they were made and GraphQL's pendingMembers by
	// user ID, and which order GitHub's are in isn't known
	// (tasks/backlog/membership-write-extras.md).
	carol := fmt.Sprint(obj(list(get("/orgs/acme/invitations"))[0])["id"])
	w.send(membershipWrite{"cancelling carol's", http.MethodDelete, "/orgs/acme/invitations/" + carol, owen, "", http.StatusNoContent, false})
	r := w.send(membershipWrite{"inviting frank", http.MethodPost, "/orgs/acme/invitations", owen, `{"invitee_id":` + frankID + `}`, http.StatusCreated, false})
	for _, m := range []membershipWrite{
		{"cancelling", http.MethodDelete, "/orgs/acme/invitations/" + fmt.Sprint(obj(r.body)["id"]), owen, "", http.StatusNoContent, false},
		{"inviting frank to a team", http.MethodPost, "/orgs/acme/invitations", owen, `{"invitee_id":` + frankID + `,"team_ids":[` + engID + `]}`, http.StatusCreated, false},
		{"accepting", http.MethodPatch, "/user/memberships/orgs/acme", frank, `{"state":"active"}`, http.StatusAccepted, false},
		// His role, his membership's visibility, and his leaving.
		{"making frank an owner", http.MethodPut, "/orgs/acme/memberships/frank", owen, `{"role":"admin"}`, http.StatusOK, false},
		{"publicising", http.MethodPut, "/orgs/acme/public_members/frank", w.org, "", http.StatusNoContent, false},
		{"concealing", http.MethodDelete, "/orgs/acme/public_members/frank", w.org, "", http.StatusNoContent, false},
		{"removing frank's membership", http.MethodDelete, "/orgs/acme/memberships/frank", owen, "", http.StatusNoContent, false},
		// Set-membership invites; remove-member takes a member.
		{"inviting frank by set-membership", http.MethodPut, "/orgs/acme/memberships/frank", owen, "", http.StatusOK, true},
		{"accepting again", http.MethodPatch, "/user/memberships/orgs/acme", frank, `{"state":"active"}`, http.StatusAccepted, false},
		{"removing frank", http.MethodDelete, "/orgs/acme/members/frank", owen, "", http.StatusNoContent, false},
	} {
		w.send(m)
	}
	outsideWritesReadBack(t, w, owen)
}

// outsideWritesReadBack: bob, in engineering, converted, keeps engineering's
// write on acme/api as a direct grant; REST removes him, GraphQL dave.
func outsideWritesReadBack(t *testing.T, w membershipWriter, owen world.Viewer) {
	t.Helper()
	w.send(membershipWrite{"converting bob", http.MethodPut, "/orgs/acme/outside_collaborators/bob", owen, "", http.StatusNoContent, false})
	collaboratorsAgree(t, w.en, "acme/api", "converting bob", map[string]string{"bob": "WRITE"})
	w.send(membershipWrite{"removing bob", http.MethodDelete, "/orgs/acme/outside_collaborators/bob", owen, "", http.StatusNoContent, false})
	collaboratorsAgree(t, w.en, "acme/api", "removing bob", map[string]string{"bob": ""})

	acme := str(obj(w.cl.graphql(owen, `{ organization(login: "acme") { id } }`).data["organization"])["id"])
	dave := str(obj(w.cl.graphql(owen, `{ user(login: "dave") { id } }`).data["user"])["id"])
	if g := w.cl.graphql(owen, fmt.Sprintf(`mutation { removeOutsideCollaborator(input: {organizationId: %q, userId: %q}) { removedUser { login } } }`, acme, dave)); len(g.errors) > 0 {
		t.Fatalf("removeOutsideCollaborator: %s", g.raw)
	}
	w.agree()
	collaboratorsAgree(t, w.en, "acme/billing", "removing dave", map[string]string{"dave": ""})
}
