package rest

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The team reads (card 070) on the base world's teams: engineering (closed:
// owen and alice maintain it, bob is in it, write on acme/api), platform
// (engineering's child: mia is in it, triage on acme/billing) and security (secret:
// owen and mia maintain it, read on acme/ops). Owen created all three.

func TestTeamsList(t *testing.T) { // GET /orgs/{org}/teams
	t.Parallel()
	f := readBase(t)
	statuses(t, f, "/orgs/acme/teams", map[string]int{owen: 200, alice: 200, dana: 200, mia: 200, carol: 403, dave: 403, erin: 403, anon: 401})
	// A member sees the closed teams, and the secret ones they are in; an
	// owner sees every team (believed, from GitHub's docs on visibility).
	for v, want := range map[string][]string{
		owen: {world.TeamEng, world.TeamPlatform, world.TeamSecurity}, mia: {world.TeamEng, world.TeamPlatform, world.TeamSecurity},
		dana: {world.TeamEng, world.TeamPlatform}, alice: {world.TeamEng, world.TeamPlatform},
	} {
		if got := logins(t, f.get(v, "/orgs/acme/teams"), "slug"); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", v, got, want)
		}
	}
	// Captured: org-users 124, a non-member's 403.
	if msg, docs, _ := errorOf(t, f.get(erin, "/orgs/acme/teams")); msg != "Must have admin rights to Repository." ||
		docs != "https://docs.github.com/rest/teams/teams#list-teams" {
		t.Errorf("403: %q %q", msg, docs)
	}
	list := f.get(owen, "/orgs/acme/teams").list(t)
	eng, platform := list[0], list[1]
	if eng["parent"] != nil || eng["permission"] != "pull" || eng["type"] != "organization" || eng["privacy"] != "closed" {
		t.Errorf("engineering: %v", eng)
	}
	if p := sub(t, platform, "parent"); p["slug"] != world.TeamEng || p["parent"] != nil {
		t.Errorf("platform's parent: %v", p)
	}
	if got := f.get(owen, "/orgs/acme/teams?team_type=enterprise").list(t); len(got) != 0 {
		t.Errorf("enterprise teams: %v", got)
	}
}

func TestTeamByName(t *testing.T) { // GET /orgs/{org}/teams/{team_slug}
	t.Parallel()
	f := readBase(t)
	path := "/orgs/acme/teams/" + world.TeamSecurity
	statuses(t, f, path, map[string]int{owen: 200, mia: 200, alice: 404, dana: 404, erin: 404, anon: 401})
	statuses(t, f, "/orgs/acme/teams/no-such-team", map[string]int{owen: 404, erin: 404})
	sec := f.get(mia, path).object(t)
	org := sub(t, sec, "organization")
	api := fmt.Sprintf("http://twin.test/organizations/%v/team/%v", org["id"], sec["id"])
	for k, want := range map[string]any{
		"slug": world.TeamSecurity, "name": "Security", "privacy": "secret", "notification_setting": "notifications_disabled",
		"members_count": 2.0, "repos_count": 1.0, "url": api, "members_url": api + "/members{/member}",
		"repositories_url": api + "/repos", "html_url": "https://github.com/orgs/acme/teams/security",
		"organization_id": org["id"], "parent": nil,
	} {
		if sec[k] != want {
			t.Errorf("%s: %v, want %v", k, sec[k], want)
		}
	}
	// team-organization: the profile, without a member's or an owner's
	// fields (captured: graphql-shape 002, for an owner).
	if org["login"] != "acme" || org["has_organization_projects"] != true {
		t.Errorf("organization: %v", org)
	}
	for _, k := range []string{"plan", "total_private_repos", "default_repository_permission"} {
		if _, ok := org[k]; ok {
			t.Errorf("organization has %s", k)
		}
	}
}

func TestTeamMembers(t *testing.T) { // GET /orgs/{org}/teams/{team_slug}/members
	t.Parallel()
	f := readBase(t)
	base := "/orgs/acme/teams/" + world.TeamEng + "/members"
	// Its child teams' members are in it: mia, through platform.
	for q, want := range map[string][]string{
		"": {owen, alice, "bob", mia}, "?role=maintainer": {owen, alice}, "?role=member": {"bob", mia}, "?role=bogus": {owen, alice, "bob", mia},
	} {
		if got := logins(t, f.get(dana, base+q), "login"); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", q, got, want)
		}
	}
	statuses(t, f, "/orgs/acme/teams/"+world.TeamSecurity+"/members", map[string]int{owen: 200, mia: 200, dana: 404, anon: 401})
	// The Link header names the team by ID, and following it works.
	r := f.get(dana, base+"?per_page=1")
	next := ""
	for l := range strings.SplitSeq(r.Header.Get("Link"), ",") {
		if strings.Contains(l, `rel="next"`) {
			next = strings.TrimPrefix(strings.Trim(strings.TrimSpace(strings.Split(l, ";")[0]), "<>"), "http://twin.test")
		}
	}
	if !strings.Contains(next, "/team/") {
		t.Fatalf("next: %q", next)
	}
	if got := logins(t, f.get(dana, next), "login"); !slices.Equal(got, []string{alice}) {
		t.Errorf("page 2: %v", got)
	}
	if got := f.get(erin, next); got.Status != http.StatusNotFound {
		t.Errorf("page 2 as a non-member: %d", got.Status)
	}
}

func TestTeamMembership(t *testing.T) { // GET /orgs/{org}/teams/{team_slug}/memberships/{username}
	t.Parallel()
	f := readBase(t)
	for path, want := range map[string]string{
		world.TeamEng + "/memberships/alice":     "maintainer",
		world.TeamEng + "/memberships/mia":       "member", // through platform
		world.TeamSecurity + "/memberships/owen": "maintainer",
	} {
		m := f.get(owen, "/orgs/acme/teams/"+path).object(t)
		if m["role"] != want || m["state"] != "active" || !strings.HasSuffix(str(t, m, "url"), "/memberships/"+path[strings.LastIndex(path, "/")+1:]) {
			t.Errorf("%s: %v, want %s", path, m, want)
		}
	}
	statuses(t, f, "/orgs/acme/teams/"+world.TeamEng+"/memberships/dana", map[string]int{owen: 404})
	statuses(t, f, "/orgs/acme/teams/"+world.TeamSecurity+"/memberships/mia", map[string]int{mia: 200, dana: 404})
}

func TestTeamRepos(t *testing.T) { // GET /orgs/{org}/teams/{team_slug}/repos
	t.Parallel()
	f := readBase(t)
	// The team's own repositories, with its permission: platform has
	// engineering's access to acme/api, but doesn't list it (believed).
	for team, want := range map[string]string{world.TeamEng: world.RepoAPI + " write", world.TeamPlatform: world.RepoBilling + " triage"} {
		var got []string
		for _, r := range f.get(dana, "/orgs/acme/teams/"+team+"/repos").list(t) {
			got = append(got, str(t, r, "full_name")+" "+str(t, r, "role_name"))
		}
		if !slices.Equal(got, []string{want}) {
			t.Errorf("%s: %v, want %s", team, got, want)
		}
	}
	r := f.get(dana, "/orgs/acme/teams/"+world.TeamPlatform+"/repos").list(t)[0]
	if p := sub(t, r, "permissions"); p["triage"] != true || p["push"] != false {
		t.Errorf("platform's permissions on billing: %v", p)
	}
}

func TestTeamRepoPermission(t *testing.T) { // GET /orgs/{org}/teams/{team_slug}/repos/{owner}/{repo}
	t.Parallel()
	f := readBase(t)
	for path, want := range map[string]int{
		world.TeamEng + "/repos/acme/api":          204,
		world.TeamPlatform + "/repos/acme/api":     204, // its parent's grant
		world.TeamPlatform + "/repos/acme/billing": 204,
		world.TeamEng + "/repos/acme/billing":      404, // not its child's
		world.TeamPlatform + "/repos/acme/ops":     404,
		world.TeamPlatform + "/repos/acme/missing": 404,
		"no-such-team/repos/acme/api":              404,
		world.TeamSecurity + "/repos/acme/ops":     404, // dana can't see the team
	} {
		if got := f.get(dana, "/orgs/acme/teams/"+path); got.Status != want {
			t.Errorf("%s: %d, want %d", path, got.Status, want)
		}
	}
	// The repository media type answers with the repository: not served.
	if got := f.get(dana, "/orgs/acme/teams/"+world.TeamEng+"/repos/acme/api", "Accept", "application/vnd.github.v3.repository+json"); got.Status != http.StatusNotImplemented {
		t.Errorf("repository media type: %d", got.Status)
	}
}

func TestChildTeams(t *testing.T) { // GET /orgs/{org}/teams/{team_slug}/teams
	t.Parallel()
	f := readBase(t)
	if got := logins(t, f.get(dana, "/orgs/acme/teams/"+world.TeamEng+"/teams"), "slug"); !slices.Equal(got, []string{world.TeamPlatform}) {
		t.Errorf("engineering's children: %v", got)
	}
	if got := f.get(dana, "/orgs/acme/teams/"+world.TeamPlatform+"/teams").list(t); len(got) != 0 {
		t.Errorf("platform's children: %v", got)
	}
}

func TestViewerTeams(t *testing.T) { // GET /user/teams
	t.Parallel()
	f := readBase(t)
	statuses(t, f, "/user/teams", map[string]int{mia: 200, tom: 200, anon: 401, appBot: 403})
	if got := logins(t, f.get(mia, "/user/teams"), "slug"); !slices.Equal(got, []string{world.TeamPlatform, world.TeamSecurity}) {
		t.Errorf("mia's teams: %v", got)
	}
	if got := f.get(tom, "/user/teams").list(t); len(got) != 0 {
		t.Errorf("tom's teams: %v", got)
	}
	if o := f.get(mia, "/user/teams").list(t)[0]; sub(t, o, "organization")["login"] != "acme" || o["members_count"] != 2.0 {
		t.Errorf("team-full: %v", o)
	}
}

func TestRepoTeams(t *testing.T) { // GET /repos/{owner}/{repo}/teams
	t.Parallel()
	f := readBase(t)
	// For the repository's admins only (captured: org-users 486 to 561, 404
	// to members with read).
	statuses(t, f, "/repos/acme/api/teams", map[string]int{owen: 200, alice: 404, mia: 404, erin: 404, anon: 401})
	for repo, want := range map[string]string{world.RepoAPI: world.TeamEng + " push", world.RepoBilling: world.TeamPlatform + " triage"} {
		var got []string
		for _, tm := range f.get(owen, "/repos/"+repo+"/teams").list(t) {
			got = append(got, str(t, tm, "slug")+" "+str(t, tm, "permission"))
		}
		if !slices.Equal(got, []string{want}) {
			t.Errorf("%s: %v, want %s", repo, got, want)
		}
	}
	if got := f.get(owen, "/repos/acme/ops/teams").list(t); len(got) != 1 || sub(t, got[0], "permissions")["pull"] != true {
		t.Errorf("ops: %v", got)
	}
}

func TestTeamInvitations(t *testing.T) { // the team invitation reads, where the base world has none
	t.Parallel()
	f := newBase(t)
	if got := f.get(alice, "/orgs/acme/teams/"+world.TeamEng+"/invitations").list(t); len(got) != 0 {
		t.Errorf("team invitations: %v", got)
	}
	statuses(t, f, "/orgs/acme/teams/no-such-team/invitations", map[string]int{owen: 404})
	id := f.get(owen, "/orgs/acme/invitations").list(t)[0]["id"]
	path := fmt.Sprintf("/orgs/acme/invitations/%v/teams", id)
	if got := f.get(owen, path).list(t); len(got) != 0 {
		t.Errorf("invitation teams: %v", got)
	}
	statuses(t, f, path, map[string]int{alice: 403, erin: 403, anon: 401})
	statuses(t, f, "/orgs/acme/invitations/999999/teams", map[string]int{owen: 404})
	// Captured: org-users 113, a non-owner's 403.
	if msg, _, _ := errorOf(t, f.get(alice, path)); msg != "You must be an admin to list the teams off an organization invitation." {
		t.Errorf("403: %q", msg)
	}
}
