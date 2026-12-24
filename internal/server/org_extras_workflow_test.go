package server

import (
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerRunsAnOrganisationsAccess is an ordinary client workflow over
// the real HTTP server (not a fidelity recording): an access manager makes a
// team whose repositories come at push unless it says otherwise
// (https://docs.github.com/en/rest/teams/teams#create-a-team), gives it two,
// can't give a member less than the organisation's base permission
// (https://docs.github.com/en/rest/collaborators/collaborators#add-a-repository-collaborator),
// and takes a collaborator off a repository, which takes them off its issues
// (#remove-a-repository-collaborator), as both APIs show. Believed, not
// captured.
func TestConsumerRunsAnOrganisationsAccess(t *testing.T) {
	t.Parallel()
	c := newLifecycleClient(t)
	owner := lifecycleClient{t: t, srv: c.srv, token: world.Token(world.Owner)}
	none := func(method, path, body string) {
		t.Helper()
		if r := owner.do(method, path, body); r.status != http.StatusNoContent {
			t.Fatalf("%s %s: %d %s", method, path, r.status, r.body)
		}
	}

	team := owner.object(owner.do(http.MethodPost, "/orgs/acme/teams", `{"name":"Release","permission":"push","repo_names":["acme/ops"]}`), http.StatusCreated)
	if team["permission"] != "push" {
		t.Errorf("the team's permission: %v", team["permission"])
	}
	none(http.MethodPut, "/orgs/acme/teams/release/repos/acme/api", "")
	team = owner.object(owner.do(http.MethodPatch, "/orgs/acme/teams/release", `{"permission":"pull"}`), http.StatusCreated)
	if team["permission"] != "pull" {
		t.Errorf("the team's permission once edited: %v", team["permission"])
	}
	owner.object(owner.do(http.MethodPatch, "/orgs/acme/teams/release", `{"permission":"pull"}`), http.StatusOK) // it was already
	var teams struct {
		Organization struct {
			Team struct {
				Repositories struct {
					Edges []struct {
						Permission string
						Node       struct{ Name string }
					}
				}
			}
		}
	}
	owner.graphql(`{ organization(login: "acme") { team(slug: "release") { repositories(first: 10) { edges { permission node { name } } } } } }`, &teams)
	if edges := teams.Organization.Team.Repositories.Edges; len(edges) != 2 || edges[0].Permission != "WRITE" || edges[1].Permission != "WRITE" {
		t.Errorf("the team's repositories: %+v, want two at WRITE", edges)
	}

	const collaborators = "/repos/acme/api/collaborators/"
	owner.object(owner.do(http.MethodPatch, "/orgs/acme", `{"default_repository_permission":"write"}`), http.StatusOK)
	refused := owner.object(owner.do(http.MethodPut, collaborators+world.Dana, `{"permission":"pull"}`), http.StatusUnprocessableEntity)
	if refused["message"] != "Cannot assign dana permission of read" {
		t.Errorf("less than the base permission: %v", refused["message"])
	}

	if got, _ := owner.object(owner.do(http.MethodGet, "/repos/acme/api/pulls/3", ""), http.StatusOK)["assignees"].([]any); len(got) != 1 {
		t.Fatalf("alice alone should be assigned: %v", got)
	}
	none(http.MethodDelete, collaborators+world.Alice, "")
	if got, _ := owner.object(owner.do(http.MethodGet, "/repos/acme/api/pulls/3", ""), http.StatusOK)["assignees"].([]any); len(got) != 0 {
		t.Errorf("still assigned over REST: %v", got)
	}
	var data struct {
		Repository struct {
			PullRequest struct{ Assignees struct{ TotalCount int } }
		}
	}
	owner.graphql(`{ repository(owner: "acme", name: "api") { pullRequest(number: 3) { assignees { totalCount } } } }`, &data)
	if n := data.Repository.PullRequest.Assignees.TotalCount; n != 0 {
		t.Errorf("still assigned over GraphQL: %d", n)
	}
}
