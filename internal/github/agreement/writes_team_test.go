package agreement

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// teamWriter sends a team test's writes and compares the team entities.
type teamWriter struct {
	t   *testing.T
	en  *env
	cl  *client
	who []string // the viewers each comparison runs as
}

func (w teamWriter) send(step, method, path string, v world.Viewer, body string, status int) {
	w.t.Helper()
	if r := w.cl.send(method, path, v.Token, "", body); r.status != status {
		w.t.Fatalf("%s: %d %s", step, r.status, r.raw)
	}
}

func (w teamWriter) mutate(step string, v world.Viewer, query string) {
	w.t.Helper()
	if g := w.cl.graphql(v, query); len(g.errors) > 0 {
		w.t.Fatalf("%s: %s", step, g.raw)
	}
}

// team compares one team: itself, its members, repositories and child
// teams.
func (w teamWriter) team(slug string) {
	w.t.Helper()
	for _, e := range []entity{oneTeam(), teamMembers(), teamRepos(), childTeams()} {
		entityAgrees(w.t, w.en, e, "acme/"+slug, w.who...)
	}
}

// org compares the organisation's teams and the viewers' own.
func (w teamWriter) org() {
	w.t.Helper()
	entityAgrees(w.t, w.en, orgTeams(), "acme", w.who...)
	entityAgrees(w.t, w.en, viewerTeams(), "", w.who...)
}

// id is the node ID of the organisation's field (a repository or a team).
func (w teamWriter) id(query, field string) string {
	return str(obj(obj(w.cl.graphql(viewerNamed("owen"), query).data["organization"])[field])["id"])
}

// TestTeamWritesReadBackAcrossAPIs (card 077): each team write, made
// through REST (and updateTeamsRepository and updateTeamReviewAssignment
// through GraphQL), reads back the same through both APIs, as the team
// entities compare it: the organisation's teams, the team, its members,
// repositories and child teams, a repository's teams and the viewer's.
func TestTeamWritesReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	en := newEnv(t)
	w := teamWriter{t: t, en: en, cl: en.client(t, "", 100), who: []string{"owen", "alice", "bob", "mia", "erin"}}
	owen, bob := viewerNamed("owen"), viewerNamed("bob")

	w.send("creating", http.MethodPost, "/orgs/acme/teams", owen, `{"name":"QA","privacy":"closed","permission":"push","maintainers":["bob"],"repo_names":["acme/ops"]}`, http.StatusCreated)
	w.org()
	w.team("qa")
	w.send("renaming and nesting", http.MethodPatch, "/orgs/acme/teams/qa", bob, `{"name":"Quality","description":"Tests it.","parent_team_slug":"engineering"}`, http.StatusCreated)
	w.team("quality")
	w.team("engineering")
	w.send("adding a maintainer", http.MethodPut, "/orgs/acme/teams/quality/memberships/mia", owen, `{"role":"maintainer"}`, http.StatusOK)
	w.team("quality")
	w.send("inviting erin with it", http.MethodPut, "/orgs/acme/teams/quality/memberships/erin", owen, "", http.StatusOK)
	entityAgrees(t, en, pendingMembers(), "acme", "owen", "alice")
	w.send("a repository", http.MethodPut, "/orgs/acme/teams/quality/repos/acme/billing", owen, `{"permission":"admin"}`, http.StatusNoContent)
	w.team("quality")
	entityAgrees(t, en, repoTeams(), "acme/billing", w.who...)

	teamMutationsReadBack(t, w)

	w.send("removing the repository", http.MethodDelete, "/orgs/acme/teams/quality/repos/acme/billing", owen, "", http.StatusNoContent)
	w.team("quality")
	w.send("bob leaving", http.MethodDelete, "/orgs/acme/teams/quality/memberships/bob", bob, "", http.StatusNoContent)
	w.team("quality")
	w.org()
	w.send("deleting engineering and its children", http.MethodDelete, "/orgs/acme/teams/engineering", owen, "", http.StatusNoContent)
	w.org()
	entityAgrees(t, en, repoTeams(), "acme/api", w.who...)
}

// teamMutationsReadBack: quality and security given maintain on acme/api,
// and quality's review assignment set, through GraphQL.
func teamMutationsReadBack(t *testing.T, w teamWriter) {
	t.Helper()
	owen := viewerNamed("owen")
	api := w.id(`{ organization(login: "acme") { repository(name: "api") { id } } }`, "repository")
	quality := w.id(`{ organization(login: "acme") { team(slug: "quality") { id } } }`, "team")
	security := w.id(`{ organization(login: "acme") { team(slug: "security") { id } } }`, "team")
	w.mutate("updateTeamsRepository", owen, fmt.Sprintf(`mutation { updateTeamsRepository(input: {repositoryId: %q, teamIds: [%q, %q], permission: MAINTAIN}) { teams { slug } } }`, api, quality, security))
	w.team("quality")
	w.team("security")
	entityAgrees(t, w.en, repoTeams(), "acme/api", w.who...)
	w.mutate("updateTeamReviewAssignment", owen, fmt.Sprintf(`mutation { updateTeamReviewAssignment(input: {id: %q, enabled: true, teamMemberCount: 2}) { team { reviewRequestDelegationMemberCount } } }`, quality))
	w.team("quality")
}
