package graphql

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestUpdateTeamsRepository (card 077): the owner giving engineering and
// platform write on acme/ops is one TeamsRepoGranted and the payload; again
// is the payload with nothing written; engineering's maintainer without
// admin on the repository is FORBIDDEN, and a team that isn't one NOT_FOUND.
func TestUpdateTeamsRepository(t *testing.T) {
	f := newBase(t)
	id := func(q, field string) string {
		return str(obj(obj(obj(f.ask(world.Owner, q).Data)["organization"])[field])["id"])
	}
	ops := id(`{ organization(login: "acme") { repository(name: "ops") { id } } }`, "repository")
	eng := id(`{ organization(login: "acme") { team(slug: "engineering") { id } } }`, "team")
	platform := id(`{ organization(login: "acme") { team(slug: "platform") { id } } }`, "team")
	grant := func(teams ...string) string {
		quoted := make([]string, len(teams))
		for i, t := range teams {
			quoted[i] = strconv.Quote(t)
		}
		list := strings.Join(quoted, ", ")
		return fmt.Sprintf(`mutation { updateTeamsRepository(input: {repositoryId: %q, teamIds: [%s], permission: WRITE, clientMutationId: "m1"}) { clientMutationId repository { nameWithOwner } teams { slug } } }`, ops, list)
	}
	const want = `{"updateTeamsRepository":{"clientMutationId":"m1","repository":{"nameWithOwner":"acme/ops"},"teams":[{"slug":"engineering"},{"slug":"platform"}]}}`
	var r reply
	twintest.WantWrites(t, f.tw, func() { r = f.ask(world.Owner, grant(eng, platform)) },
		twintest.Want{Actor: world.Owner, Payload: orgdomain.TeamsRepoGranted{Org: world.Org, Teams: []string{"engineering", "platform"}, Repo: "acme/ops", Permission: orgdomain.Write}})
	r.want(t, want)
	twintest.WantNoWrite(t, f.tw, func() { r = f.ask(world.Owner, grant(eng, platform)) })
	r.want(t, want)
	got := f.ask(world.Owner, `{ organization(login: "acme") { team(slug: "platform") { repositories(first: 10) { edges { permission node { name } } } } } }`)
	got.want(t, `{"organization":{"team":{"repositories":{"edges":[{"permission":"WRITE","node":{"name":"ops"}},{"permission":"TRIAGE","node":{"name":"billing"}}]}}}}`)

	twintest.WantNoWrite(t, f.tw, func() { r = f.ask(world.Alice, grant(eng)) })
	r.wantError(t, typeForbidden, `["updateTeamsRepository"]`, "alice does not have the correct permissions to execute `UpdateTeamsRepository`")
	twintest.WantNoWrite(t, f.tw, func() { r = f.ask(world.Owner, grant("T_nope")) })
	r.wantError(t, typeNotFound, `["updateTeamsRepository"]`, "Could not resolve to a node with the global id of 'T_nope'")
}

// TestUpdateTeamReviewAssignment (card 077): the settings are stored with
// the input's defaults and read back on Team; a member who isn't the team's
// maintainer is FORBIDDEN, and excluding someone outside the team
// UNPROCESSABLE.
func TestUpdateTeamReviewAssignment(t *testing.T) {
	f := newBase(t)
	eng := str(obj(obj(obj(f.ask(world.Owner, `{ organization(login: "acme") { team(slug: "engineering") { id } } }`).Data)["organization"])["team"])["id"])
	user := func(login string) string {
		return str(obj(obj(f.ask(world.Owner, fmt.Sprintf(`{ user(login: %q) { id } }`, login)).Data)["user"])["id"])
	}
	const fields = `reviewRequestDelegationEnabled reviewRequestDelegationAlgorithm reviewRequestDelegationMemberCount reviewRequestDelegationNotifyTeam`
	f.ask(world.Owner, `{ organization(login: "acme") { team(slug: "engineering") { `+fields+` } } }`).
		want(t, `{"organization":{"team":{"reviewRequestDelegationEnabled":false,"reviewRequestDelegationAlgorithm":null,"reviewRequestDelegationMemberCount":null,"reviewRequestDelegationNotifyTeam":true}}}`)
	set := func(extra string) string {
		return fmt.Sprintf(`mutation { updateTeamReviewAssignment(input: {id: %q, enabled: true%s}) { team { slug %s } } }`, eng, extra, fields)
	}
	var r reply
	on := true
	twintest.WantWrites(t, f.tw, func() {
		r = f.ask(world.Alice, set(fmt.Sprintf(`, algorithm: LOAD_BALANCE, teamMemberCount: 2, notifyTeam: false, excludedTeamMemberIds: [%q]`, user(world.Bob))))
	}, twintest.Want{Actor: world.Alice, Payload: orgdomain.TeamReviewAssignmentChanged{
		Org: world.Org, Team: "engineering", Enabled: true, Algorithm: orgdomain.TeamReviewLoadBalance, MemberCount: new(2),
		NotifyTeam: new(false), CountMembersAlreadyRequested: &on, IncludeChildTeamMembers: &on, RemoveTeamRequest: &on,
		Excluded: []string{world.Bob},
	}})
	const wantSet = `{"updateTeamReviewAssignment":{"team":{"slug":"engineering","reviewRequestDelegationEnabled":true,"reviewRequestDelegationAlgorithm":"LOAD_BALANCE","reviewRequestDelegationMemberCount":2,"reviewRequestDelegationNotifyTeam":false}}}`
	r.want(t, wantSet)
	// The same settings again change nothing; one setting more does.
	same := fmt.Sprintf(`, algorithm: LOAD_BALANCE, teamMemberCount: 2, notifyTeam: false, excludedTeamMemberIds: [%q]`, user(world.Bob))
	twintest.WantNoWrite(t, f.tw, func() { r = f.ask(world.Alice, set(same)) })
	r.want(t, wantSet)
	twintest.WantWrites(t, f.tw, func() { r = f.ask(world.Alice, set(same+`, removeTeamRequest: false`)) },
		twintest.Want{Actor: world.Alice, Payload: orgdomain.TeamReviewAssignmentChanged{
			Org: world.Org, Team: "engineering", Enabled: true, Algorithm: orgdomain.TeamReviewLoadBalance, MemberCount: new(2),
			NotifyTeam: new(false), CountMembersAlreadyRequested: &on, IncludeChildTeamMembers: &on, RemoveTeamRequest: new(false),
			Excluded: []string{world.Bob},
		}})

	twintest.WantNoWrite(t, f.tw, func() { r = f.ask(world.Bob, set("")) })
	r.wantError(t, typeForbidden, `["updateTeamReviewAssignment"]`, "bob does not have the correct permissions to execute `UpdateTeamReviewAssignment`")
	twintest.WantNoWrite(t, f.tw, func() { r = f.ask(world.Owner, set(fmt.Sprintf(`, excludedTeamMemberIds: [%q]`, user(world.Erin)))) })
	r.wantError(t, typeUnprocessable, `["updateTeamReviewAssignment"]`, "Excluded members must be members of engineering.")
}
