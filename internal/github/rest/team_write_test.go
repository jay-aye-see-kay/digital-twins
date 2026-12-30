package rest

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Team writes (card 077). The create's 201 and Location, the repository
// permission's 204 and the delete's 204 are captured (graphql-shape); the
// rest is believed (service_team_write.go).

// refused sends a write that must append nothing and answer status.
func (f *fixture) refused(t *testing.T, method, login, path, body string, status int) reply {
	t.Helper()
	var r reply
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(method, login, path, body) })
	wantStatus(t, r, status, "")
	return r
}

func TestTeamCreate(t *testing.T) { // POST /orgs/{org}/teams
	f := newBase(t)
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Owner, "/orgs/acme/teams", `{"name":"Capture shape","privacy":"closed"}`)
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.TeamCreated{Org: world.Org, Name: "Capture shape", Privacy: orgdomain.TeamClosed}})
	wantStatus(t, r, http.StatusCreated, "")
	got := r.object(t)
	if got["slug"] != "capture-shape" || jsonNumber(got["members_count"]) != "1" || jsonNumber(got["repos_count"]) != "0" ||
		got["permission"] != "pull" || got["notification_setting"] != "notifications_enabled" || got["parent"] != nil {
		t.Errorf("the 201: %s", r.Raw)
	}
	if loc := r.Header.Get("Location"); loc != got["url"] || !strings.Contains(loc, "/organizations/") {
		t.Errorf("Location %q, want the team's url %v", loc, got["url"])
	}
	if r.Header.Get("Deprecation") == "" || r.Header.Get("Sunset") == "" {
		t.Errorf("a 2022-11-28 create has no Deprecation or Sunset (captured): %v", r.Header)
	}
	if g := f.get(world.Owner, "/orgs/acme/teams/capture-shape"); g.Status != http.StatusOK {
		t.Errorf("reading it back: %d %s", g.Status, g.Raw)
	}

	// A member may (members_can_create_teams is on), with a parent she
	// maintains and maintainers; the owner with a repository.
	eng := idOf(t, f.get(world.Owner, "/orgs/acme/teams/engineering").object(t))
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Alice, "/orgs/acme/teams", fmt.Sprintf(`{"name":"API","parent_team_id":%d,"maintainers":["bob"]}`, eng))
	}, twintest.Want{Actor: world.Alice, Payload: orgdomain.TeamCreated{Org: world.Org, Name: "API", Parent: "engineering", Maintainers: []string{world.Bob}}})
	wantStatus(t, r, http.StatusCreated, "")
	got = r.object(t)
	if got["privacy"] != "closed" || jsonNumber(got["members_count"]) != "2" || got["parent"] == nil {
		t.Errorf("a child with a maintainer: %s", r.Raw)
	}
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Owner, "/orgs/acme/teams", `{"name":"Ops","repo_names":["acme/ops","ops"]}`)
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.TeamCreated{Org: world.Org, Name: "Ops", Repos: []string{"acme/ops"}}})
	wantStatus(t, r, http.StatusCreated, "")
	if got = r.object(t); got["privacy"] != "secret" || jsonNumber(got["repos_count"]) != "1" {
		t.Errorf("a secret team with a repository: %s", r.Raw)
	}

	for name, c := range map[string]struct {
		login, body string
		status      int
	}{
		"a name taken":             {world.Owner, `{"name":"capture SHAPE"}`, http.StatusUnprocessableEntity},
		"a non-member":             {world.Erin, `{"name":"Erins"}`, http.StatusForbidden},
		"a secret child":           {world.Owner, fmt.Sprintf(`{"name":"S","privacy":"secret","parent_team_id":%d}`, eng), http.StatusUnprocessableEntity},
		"a child of a secret team": {world.Owner, `{"name":"S","parent_team_slug":"security"}`, http.StatusUnprocessableEntity},
		"no such parent":           {world.Owner, `{"name":"S","parent_team_id":999999}`, http.StatusUnprocessableEntity},
		"a maintainer non-member":  {world.Owner, `{"name":"S","maintainers":["erin"]}`, http.StatusUnprocessableEntity},
		"another account's repo":   {world.Owner, `{"name":"S","repo_names":["frank/dotfiles"]}`, http.StatusUnprocessableEntity},
		"a repo she doesn't admin": {world.Alice, `{"name":"S","repo_names":["acme/api"]}`, http.StatusForbidden},
		"anonymous":                {"", `{"name":"S"}`, http.StatusUnauthorized},
	} {
		t.Run(name, func(t *testing.T) { f.refused(t, http.MethodPost, c.login, "/orgs/acme/teams", c.body, c.status) })
	}
}

// An outsider who may not create teams gets the one 403 whoever they name
// as a maintainer: naming Bob (a concealed member) and Frank (no member)
// must not tell them apart.
func TestTeamCreateHidesMaintainersMembership(t *testing.T) {
	f := newBase(t)
	concealed := f.refused(t, http.MethodPost, world.Erin, "/orgs/acme/teams", `{"name":"S","maintainers":["bob"]}`, http.StatusForbidden)
	outsider := f.refused(t, http.MethodPost, world.Erin, "/orgs/acme/teams", `{"name":"S","maintainers":["frank"]}`, http.StatusForbidden)
	if concealed.Raw != outsider.Raw {
		t.Errorf("a concealed member's answer %s differs from a non-member's %s", concealed.Raw, outsider.Raw)
	}
	// So does naming a repository: the refusal to create comes first.
	f.refused(t, http.MethodPost, world.Erin, "/orgs/acme/teams", `{"name":"S","repo_names":["acme/api"]}`, http.StatusForbidden)
}

func TestTeamUpdate(t *testing.T) { // PATCH /orgs/{org}/teams/{team_slug}
	f := newBase(t)
	var r reply
	// Alice maintains engineering: a new name is a new slug.
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPatch, world.Alice, "/orgs/acme/teams/engineering", `{"name":"Eng","description":"Builds it.","privacy":"closed"}`)
	}, twintest.Want{Actor: world.Alice, Payload: orgdomain.TeamChanged{Org: world.Org, Team: "engineering", Name: new("Eng"), Description: new("Builds it.")}})
	wantStatus(t, r, http.StatusCreated, "")
	if got := r.object(t); got["slug"] != "eng" || got["description"] != "Builds it." {
		t.Errorf("the 201: %s", r.Raw)
	}
	if r.Header.Get("Location") != "" {
		t.Errorf("an edit's Location: %q", r.Header.Get("Location"))
	}
	if g := f.get(world.Owner, "/orgs/acme/teams/engineering"); g.Status != http.StatusNotFound {
		t.Errorf("the old slug: %d", g.Status)
	}
	// The same again changes nothing.
	r = f.refused(t, http.MethodPatch, world.Alice, "/orgs/acme/teams/eng", `{"name":"Eng","description":"Builds it."}`, http.StatusOK)
	// Platform made top-level, then secret.
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPatch, world.Owner, "/orgs/acme/teams/platform", `{"parent_team_id":null}`)
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.TeamChanged{Org: world.Org, Team: "platform", Parent: new("")}})
	wantStatus(t, r, http.StatusCreated, "")
	if r.object(t)["parent"] != nil {
		t.Errorf("platform's parent: %s", r.Raw)
	}
	f.send(http.MethodPatch, world.Owner, "/orgs/acme/teams/platform", `{"privacy":"secret"}`)

	for name, c := range map[string]struct {
		login, path, body string
		status            int
	}{
		"a member who isn't a maintainer": {world.Bob, "/orgs/acme/teams/eng", `{"description":"No."}`, http.StatusNotFound}, // captured: org-writes teams
		"a team she can't see":            {world.Alice, "/orgs/acme/teams/security", `{"description":"No."}`, http.StatusNotFound},
		"a name taken":                    {world.Owner, "/orgs/acme/teams/eng", `{"name":"Security"}`, http.StatusUnprocessableEntity},
		"a secret team nested":            {world.Owner, "/orgs/acme/teams/platform", `{"parent_team_slug":"eng"}`, http.StatusUnprocessableEntity},
		"nested under a secret team":      {world.Owner, "/orgs/acme/teams/eng", `{"parent_team_slug":"security"}`, http.StatusUnprocessableEntity},
	} {
		t.Run(name, func(t *testing.T) { f.refused(t, http.MethodPatch, c.login, c.path, c.body, c.status) })
	}
}

// TestTeamDefaultPermission (card 272): a team's permission attribute is what
// a repository is given to it at when none is said, from its creation on. A
// change of it leaves the repositories it has, and an edit that doesn't
// mention it leaves it.
func TestTeamDefaultPermission(t *testing.T) {
	f := newBase(t)
	const path = "/orgs/acme/teams/release"
	role := func(repo string) any {
		t.Helper()
		for _, r := range f.get(world.Owner, path+"/repos").list(t) {
			if r["full_name"] == repo {
				return r["role_name"]
			}
		}
		return nil
	}
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Owner, "/orgs/acme/teams", `{"name":"Release","permission":"push","repo_names":["acme/ops"]}`)
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.TeamCreated{
		Org: world.Org, Name: "Release", Repos: []string{"acme/ops"}, DefaultPermission: orgdomain.Write,
	}})
	wantStatus(t, r, http.StatusCreated, "")
	if got := r.object(t)["permission"]; got != "push" {
		t.Errorf("the new team's permission: %v", got)
	}
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Owner, path+"/repos/acme/api", "") },
		twintest.Want{Actor: world.Owner, Payload: orgdomain.TeamRepoAdded{Org: world.Org, Team: "release", Repo: "acme/api", Permission: orgdomain.Write}})
	wantStatus(t, r, http.StatusNoContent, "")

	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPatch, world.Owner, path, `{"permission":"admin"}`) },
		twintest.Want{Actor: world.Owner, Payload: orgdomain.TeamChanged{Org: world.Org, Team: "release", DefaultPermission: new(orgdomain.Admin)}})
	wantStatus(t, r, http.StatusCreated, "")
	r = f.send(http.MethodPatch, world.Owner, path, `{"description":"Ships it."}`)
	if got := r.object(t)["permission"]; got != "admin" {
		t.Errorf("the permission after an edit of the description: %v", got)
	}
	wantStatus(t, f.send(http.MethodPut, world.Owner, path+"/repos/acme/billing", ""), http.StatusNoContent, "")
	if ops, api, billing := role("acme/ops"), role("acme/api"), role("acme/billing"); ops != "write" || api != "write" || billing != "admin" {
		t.Errorf("roles: ops %v, api %v, billing %v; want write, admin", ops, api, billing)
	}
	// Beside a repository, permission is the team's there.
	for _, team := range f.get(world.Owner, "/repos/acme/api/teams").list(t) {
		if team["slug"] == "release" && team["permission"] != "push" {
			t.Errorf("among the repository's teams: %v", team["permission"])
		}
	}
}

func TestTeamDelete(t *testing.T) { // DELETE /orgs/{org}/teams/{team_slug}
	f := newBase(t)
	f.refused(t, http.MethodDelete, world.Bob, "/orgs/acme/teams/engineering", "", http.StatusNotFound) // captured: org-writes teams
	f.refused(t, http.MethodDelete, world.Owner, "/orgs/acme/teams/nope", "", http.StatusNotFound)
	// Alice maintains engineering, but only an owner deletes its child
	// teams with it (believed: TeamDeleted).
	f.refused(t, http.MethodDelete, world.Alice, "/orgs/acme/teams/engineering", "", http.StatusForbidden)
	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Owner, "/orgs/acme/teams/engineering", "") },
		twintest.Want{Actor: world.Owner, Payload: orgdomain.TeamDeleted{Org: world.Org, Team: "engineering"}})
	wantStatus(t, r, http.StatusNoContent, "")
	// Its child went with it.
	if g := f.get(world.Owner, "/orgs/acme/teams/platform"); g.Status != http.StatusNotFound {
		t.Errorf("the child team: %d", g.Status)
	}
}

func TestTeamMembershipWrites(t *testing.T) { // PUT, DELETE /orgs/{org}/teams/{team_slug}/memberships/{username}
	f := newBase(t)
	const path = "/orgs/acme/teams/engineering/memberships/"
	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Alice, path+world.Mia, `{"role":"maintainer"}`) },
		twintest.Want{Actor: world.Alice, Payload: orgdomain.TeamMemberAdded{Org: world.Org, Team: "engineering", Member: world.Mia, Role: orgdomain.TeamMaintainer}})
	wantStatus(t, r, http.StatusOK, "")
	if got := r.object(t); got["role"] != "maintainer" || got["state"] != "active" || !strings.HasSuffix(fmt.Sprint(got["url"]), "/memberships/mia") {
		t.Errorf("the 200: %s", r.Raw)
	}
	r = f.refused(t, http.MethodPut, world.Alice, path+world.Mia, `{"role":"maintainer"}`, http.StatusOK)

	// The owner adding a non-member invites them with the team.
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Owner, path+world.Erin, "") },
		twintest.Want{Actor: world.Owner, Payload: orgdomain.MemberInvited{Org: world.Org, Invitee: world.Erin, Role: orgdomain.RoleMember, Teams: []string{"engineering"}}})
	wantStatus(t, r, http.StatusOK, "")
	if got := r.object(t); got["state"] != "pending" || got["role"] != "member" {
		t.Errorf("the invitation's membership: %s", r.Raw)
	}
	if g := f.get(world.Owner, path+world.Erin); g.Status != http.StatusOK || g.object(t)["state"] != "pending" {
		t.Errorf("reading erin's back: %d %s", g.Status, g.Raw)
	}
	if l := logins(t, f.get(world.Owner, "/orgs/acme/teams/engineering/invitations"), "login"); !slices.Contains(l, world.Erin) {
		t.Errorf("the team's invitations: %v", l)
	}
	f.refused(t, http.MethodPut, world.Owner, path+world.Erin, "", http.StatusOK)

	// Bob leaves; frank was never in it.
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Bob, path+world.Bob, "") },
		twintest.Want{Actor: world.Bob, Payload: orgdomain.TeamMemberRemoved{Org: world.Org, Team: "engineering", Member: world.Bob}})
	wantStatus(t, r, http.StatusNoContent, "")
	f.refused(t, http.MethodDelete, world.Owner, path+world.Frank, "", http.StatusNoContent)

	for name, c := range map[string]struct {
		method, login, user, body string
		status                    int
	}{
		"a member adds":                 {http.MethodPut, world.Bob, world.Mia, "", http.StatusForbidden},
		"a maintainer adds an outsider": {http.MethodPut, world.Alice, world.Frank, "", http.StatusForbidden},
		"an outsider as maintainer":     {http.MethodPut, world.Owner, world.Frank, `{"role":"maintainer"}`, http.StatusNotImplemented},
		"carol, invited without it":     {http.MethodPut, world.Owner, world.Carol, "", http.StatusNotImplemented},
		"an organisation":               {http.MethodPut, world.Owner, world.Org, "", http.StatusUnprocessableEntity},
		"no such user":                  {http.MethodPut, world.Owner, "nobody-here", "", http.StatusNotFound},
		"removing an invitee":           {http.MethodDelete, world.Owner, world.Erin, "", http.StatusNotImplemented},
	} {
		t.Run(name, func(t *testing.T) { f.refused(t, c.method, c.login, path+c.user, c.body, c.status) })
	}
	// A member of the team who isn't its maintainer removing another.
	f.send(http.MethodPut, world.Owner, path+world.Bob, "")
	f.refused(t, http.MethodDelete, world.Bob, path+world.Alice, "", http.StatusForbidden)

	// Erin's invitation has the team: as a maintainer is its own 501.
	r = f.refused(t, http.MethodPut, world.Owner, path+world.Erin, `{"role":"maintainer"}`, http.StatusNotImplemented)
	if !strings.Contains(r.Raw, "maintainer") || strings.Contains(r.Raw, "another team") {
		t.Errorf("a teamed invitee as maintainer: %s", r.Raw)
	}
	// Under GitHub's lifetime carol's invitation (April 2025) has expired,
	// so she is invited afresh, with the team.
	f.append(eventlog.By("twin", orgdomain.InvitationLimitsSet{Lifetime: new(604800)}))
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Owner, path+world.Carol, "") },
		twintest.Want{Actor: world.Owner, Payload: orgdomain.MemberInvited{Org: world.Org, Invitee: world.Carol, Role: orgdomain.RoleMember, Teams: []string{"engineering"}}})
	wantStatus(t, r, http.StatusOK, "")
	if r.object(t)["state"] != "pending" {
		t.Errorf("carol invited afresh: %s", r.Raw)
	}
}

func TestTeamRepoWrites(t *testing.T) { // PUT, DELETE /orgs/{org}/teams/{team_slug}/repos/{owner}/{repo}
	f := newBase(t)
	const path = "/orgs/acme/teams/engineering/repos/"
	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Owner, path+"acme/ops", `{"permission":"push"}`) },
		twintest.Want{Actor: world.Owner, Payload: orgdomain.TeamRepoAdded{Org: world.Org, Team: "engineering", Repo: "acme/ops", Permission: orgdomain.Write}})
	wantStatus(t, r, http.StatusNoContent, "")
	if g := f.get(world.Owner, path+"acme/ops"); g.Status != http.StatusNoContent {
		t.Errorf("the permission check: %d", g.Status)
	}
	f.refused(t, http.MethodPut, world.Owner, path+"acme/ops", `{"permission":"push"}`, http.StatusNoContent)
	// No permission is the team's, pull.
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Owner, path+"acme/ops", "") },
		twintest.Want{Actor: world.Owner, Payload: orgdomain.TeamRepoAdded{Org: world.Org, Team: "engineering", Repo: "acme/ops", Permission: orgdomain.Read}})
	wantStatus(t, r, http.StatusNoContent, "")

	for name, c := range map[string]struct {
		login, repo, body string
		status            int
	}{
		"a maintainer without admin": {world.Alice, "acme/billing", "", http.StatusForbidden},
		"a member":                   {world.Bob, "acme/billing", "", http.StatusForbidden},
		"another account's":          {world.Owner, "frank/dotfiles", "", http.StatusUnprocessableEntity},
		"one she can't see":          {world.Alice, "frank/nope", "", http.StatusNotFound},
		"a custom role":              {world.Owner, "acme/billing", `{"permission":"moderate"}`, http.StatusNotImplemented},
	} {
		t.Run(name, func(t *testing.T) { f.refused(t, http.MethodPut, c.login, path+c.repo, c.body, c.status) })
	}

	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Alice, path+"acme/ops", "") },
		twintest.Want{Actor: world.Alice, Payload: orgdomain.TeamRepoRemoved{Org: world.Org, Team: "engineering", Repo: "acme/ops"}})
	wantStatus(t, r, http.StatusNoContent, "")
	f.refused(t, http.MethodDelete, world.Alice, path+"acme/ops", "", http.StatusNoContent)
	f.refused(t, http.MethodDelete, world.Bob, path+"acme/api", "", http.StatusForbidden)
}
