package agreement

import (
	"net/http"
	"reflect"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// TestRepoWritesReadBackAcrossAPIs (card 072): a write made through one API
// reads back the same through the other, in the base world. A repository
// REST creates (in an organisation or the viewer's account) is GraphQL's to
// read, one GraphQL creates is REST's, and a
// REST delete hides both from both. The repository entity compares each, as
// it compares a seeded one.
func TestRepoWritesReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	en := newEnv(t)
	cl := en.client(t, "", 100)
	owen, frank := viewerNamed("owen"), viewerNamed("frank")
	viewers := []string{"owen", "alice", "dana", "erin", "frank", ""}

	// REST creates; both APIs read it back.
	r := cl.send(http.MethodPost, "/orgs/acme/repos", owen.Token, "", `{"name":"made-by-rest","private":true,"auto_init":true,"description":"REST made it","homepage":"https://acme.example","has_issues":false}`)
	if r.status != http.StatusCreated {
		t.Fatalf("REST create: %d %s", r.status, r.raw)
	}
	if obj(obj(r.body)["permissions"])["admin"] != true {
		t.Errorf("the creator isn't an admin: %v", obj(r.body)["permissions"])
	}
	entityAgrees(t, en, repository(), "acme/made-by-rest", viewers...)
	wantSeen(t, en, "dana", "acme/made-by-rest", true) // a member, through the base permission
	wantSeen(t, en, "erin", "acme/made-by-rest", false)

	// The same create in the viewer's own account.
	if r := cl.send(http.MethodPost, "/user/repos", frank.Token, "", `{"name":"made-by-rest","has_wiki":false}`); r.status != http.StatusCreated {
		t.Fatalf("REST create in the user's account: %d %s", r.status, r.raw)
	}
	entityAgrees(t, en, repository(), "frank/made-by-rest", viewers...)

	// GraphQL creates; both APIs read it back, and the mutation's payload
	// is what a query reads once GitHub has set the repository up.
	const fields = `id databaseId nameWithOwner isPrivate description homepageUrl hasIssuesEnabled hasWikiEnabled isTemplate isEmpty createdAt updatedAt pushedAt viewerPermission`
	g := cl.graphql(frank, `mutation { createRepository(input: {name: "made-by-graphql", visibility: PUBLIC, description: "GraphQL made it", hasWikiEnabled: true}) { repository { `+fields+` } } }`)
	if len(g.errors) > 0 {
		t.Fatalf("GraphQL create: %s", g.raw)
	}
	en.advance(orgdomain.SetupTime)
	read := cl.graphql(frank, `{ `+gqlRepoRoot("frank/made-by-graphql")+` { `+fields+` } }`)
	if got, want := obj(g.data["createRepository"])["repository"], read.data["repository"]; !reflect.DeepEqual(got, want) {
		t.Errorf("createRepository's payload isn't the read's:\npayload %v\nread    %v", got, want)
	}
	entityAgrees(t, en, repository(), "frank/made-by-graphql", viewers...)
	wantSeen(t, en, "erin", "frank/made-by-graphql", true)
	wantSeen(t, en, "", "frank/made-by-graphql", true)

	// REST deletes each, with a token that has delete_repo (frank's base
	// token hasn't); neither API shows it to anyone. acme/api is the base
	// world's busiest repository, with everything that goes with it.
	en.appendEvents(eventlog.By("frank", orgdomain.TokenIssued{Token: "frank-delete", Login: "frank", Scopes: []string{"repo", "delete_repo"}}))
	for _, d := range []struct{ repo, token string }{
		{"acme/made-by-rest", owen.Token},
		{"frank/made-by-graphql", "frank-delete"},
		{"frank/made-by-rest", "frank-delete"},
		{"acme/api", owen.Token},
	} {
		if r := cl.send(http.MethodDelete, "/repos/"+d.repo, d.token, "", ""); r.status != http.StatusNoContent {
			t.Fatalf("REST delete %s: %d %s", d.repo, r.status, r.raw)
		}
		for _, login := range []string{"owen", "alice", "erin", "frank", ""} {
			wantSeen(t, en, login, d.repo, false)
		}
		entityAgrees(t, en, repository(), d.repo, viewers...)
	}
}

// TestForkReadsBackAcrossAPIs (card 112): a fork REST makes is GraphQL's to
// read, with its parent, as the repository entity compares a seeded fork.
func TestForkReadsBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	en := newEnv(t)
	cl := en.client(t, "", 100)
	frank := viewerNamed("frank")
	r := cl.send(http.MethodPost, "/repos/acme/api/forks", frank.Token, "", `{"name":"api-fork","default_branch_only":true}`)
	if r.status != http.StatusAccepted {
		t.Fatalf("REST fork: %d %s", r.status, r.raw)
	}
	if obj(obj(r.body)["parent"])["full_name"] != "acme/api" {
		t.Errorf("the fork's parent: %v", obj(r.body)["parent"])
	}
	entityAgrees(t, en, repository(), "frank/api-fork", "owen", "alice", "dana", "erin", "frank", "")
	wantSeen(t, en, "erin", "frank/api-fork", true)
}

// TestGeneratedReadsBackAcrossAPIs: a repository made from a template
// (repos/create-using-template) reads the same over both APIs.
func TestGeneratedReadsBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	en := newEnv(t)
	cl := en.client(t, "", 100)
	r := cl.send(http.MethodPatch, "/repos/acme/api", viewerNamed("owen").Token, "", `{"is_template":true}`)
	if r.status != http.StatusOK {
		t.Fatalf("REST is_template: %d %s", r.status, r.raw)
	}
	r = cl.send(http.MethodPost, "/repos/acme/api/generate", viewerNamed("frank").Token, "", `{"name":"kit","description":"from api"}`)
	if r.status != http.StatusCreated {
		t.Fatalf("REST generate: %d %s", r.status, r.raw)
	}
	entityAgrees(t, en, repository(), "frank/kit", "owen", "alice", "dana", "erin", "frank", "")
	wantSeen(t, en, "erin", "frank/kit", true)
}
