package server

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerChoosesMergeMethod is an ordinary client workflow over the
// real HTTP server (not a fidelity recording): alice and bob each commit to
// a shared branch through the contents API and alice opens a pull request.
// A merge bot reads REST's rebaseable and GraphQL's canBeRebased, which
// agree that it rebases, then squashes it (the repository's choice) as the
// owner, and checks that the squash commit credits bob with a
// Co-authored-by trailer, as REST's commit message and GraphQL's
// Commit.authors show.
//
// Sources: "Get a pull request" (rebaseable),
// https://docs.github.com/en/rest/pulls/pulls#get-a-pull-request;
// PullRequest.canBeRebased, https://docs.github.com/en/graphql/reference/objects#pullrequest;
// "About merge methods on GitHub" (squash and rebase),
// https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/configuring-pull-request-merges/about-merge-methods-on-github;
// "Creating a commit with multiple authors",
// https://docs.github.com/en/pull-requests/committing-changes-to-your-project/creating-and-editing-commits/creating-a-commit-with-multiple-authors.
// The rebase test, the trailers' format and canBeRebased for an unknown
// value are believed, not captured (rebaseable for clean and conflicting
// pull requests is: merge-gate, pr-bumps).
func TestConsumerChoosesMergeMethod(t *testing.T) {
	t.Parallel()
	alice := newLifecycleClient(t)
	bob, owen := alice, alice
	bob.token, owen.token = world.Token(world.Bob), world.Token(world.Owner)

	tip := alice.object(alice.do(http.MethodGet, "/repos/acme/api/git/ref/heads/main", ""), http.StatusOK)
	sha := fmt.Sprint(field(t, tip, "object")["sha"])
	alice.object(alice.do(http.MethodPost, "/repos/acme/api/git/refs", `{"ref":"refs/heads/paired","sha":"`+sha+`"}`), http.StatusCreated)
	for _, c := range []struct {
		who  lifecycleClient
		path string
	}{{alice, "paired-a.txt"}, {bob, "paired-b.txt"}} {
		content := base64.StdEncoding.EncodeToString([]byte(c.path + "\n"))
		c.who.object(c.who.do(http.MethodPut, "/repos/acme/api/contents/"+c.path, `{"message":"Add `+c.path+`","content":"`+content+`","branch":"paired"}`), http.StatusCreated)
	}
	opened := alice.object(alice.do(http.MethodPost, "/repos/acme/api/pulls", `{"title":"Paired","head":"paired","base":"main"}`), http.StatusCreated)
	number := fmt.Sprint(opened["number"])

	p := alice.object(alice.do(http.MethodGet, "/repos/acme/api/pulls/"+number, ""), http.StatusOK)
	var data struct {
		Repository struct{ PullRequest struct{ CanBeRebased bool } }
	}
	alice.graphql(`{ repository(owner:"acme",name:"api") { pullRequest(number:`+number+`) { canBeRebased } } }`, &data)
	if p["rebaseable"] != true || !data.Repository.PullRequest.CanBeRebased || p["mergeable"] != true {
		t.Fatalf("rebaseable %v, canBeRebased %v, mergeable %v", p["rebaseable"], data.Repository.PullRequest.CanBeRebased, p["mergeable"])
	}

	merged := owen.object(owen.do(http.MethodPut, "/repos/acme/api/pulls/"+number+"/merge", `{"merge_method":"squash"}`), http.StatusOK)
	commit := owen.object(owen.do(http.MethodGet, fmt.Sprintf("/repos/acme/api/commits/%v", merged["sha"]), ""), http.StatusOK)
	message := fmt.Sprint(field(t, commit, "commit")["message"])
	if !strings.HasSuffix(message, "\n\n---------\n\nCo-authored-by: bob <7+bob@users.noreply.github.com>") {
		t.Errorf("the squash commit's message: %q", message)
	}
	var authors struct {
		Repository struct {
			Object struct {
				Authors struct {
					Nodes []struct{ User struct{ Login string } }
				}
			}
		}
	}
	alice.graphql(fmt.Sprintf(`{ repository(owner:"acme",name:"api") { object(oid:%q) { ... on Commit { authors(first:5) { nodes { user { login } } } } } } }`, merged["sha"]), &authors)
	if ns := authors.Repository.Object.Authors.Nodes; len(ns) != 2 || ns[0].User.Login != world.Alice || ns[1].User.Login != world.Bob {
		t.Errorf("the squash commit's authors: %+v", ns)
	}
	after := alice.object(alice.do(http.MethodGet, "/repos/acme/api/pulls/"+number, ""), http.StatusOK)
	if after["merged"] != true || after["rebaseable"] != nil {
		t.Errorf("merged: rebaseable %v", after["rebaseable"])
	}
}
