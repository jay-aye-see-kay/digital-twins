package server

import (
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerRenamesDefaultBranch is an ordinary client workflow over the
// real HTTP server (not a fidelity recording): a migration script run by owen
// renames acme/api's default branch to trunk through octokit's
// repos.renameBranch, and bob renames #7's head. A sync then reads GraphQL:
// the repository's defaultBranchRef is trunk, #7 is based on trunk from its
// new head, and its last base change is a BaseRefChangedEvent by owen. The
// old name answers REST with a redirect to the new one, which the client
// follows, and a commit written
// to the renamed head moves #7's head.
//
// Sources: "Rename a branch",
// https://docs.github.com/en/rest/branches/branches?apiVersion=2022-11-28#rename-a-branch;
// "Renaming a branch" (the default branch, branch protection and open pull
// requests follow),
// https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-branches-in-your-repository/renaming-a-branch;
// BaseRefChangedEvent, https://docs.github.com/en/graphql/reference/objects#baserefchangedevent.
// The event, its actor and the bump are believed, not captured (only the 301
// is: git-rest 657).
func TestConsumerRenamesDefaultBranch(t *testing.T) {
	t.Parallel()
	alice := newLifecycleClient(t)
	owen, bob := alice, alice
	owen.token, bob.token = world.Token(world.Owner), world.Token(world.Bob)

	if b := owen.object(owen.do(http.MethodPost, "/repos/acme/api/branches/main/rename", `{"new_name":"trunk"}`), http.StatusCreated); b["name"] != "trunk" {
		t.Fatalf("the rename: %v", b)
	}
	head, _ := asObject(alice.object(alice.do(http.MethodGet, pull7, ""), http.StatusOK)["head"])["ref"].(string)
	bob.object(bob.do(http.MethodPost, "/repos/acme/api/branches/"+head+"/rename", `{"new_name":"renamed-head"}`), http.StatusCreated)

	var data struct {
		Repository struct {
			DefaultBranchRef struct{ Name string }
			PullRequest      struct {
				BaseRefName, HeadRefName, HeadRefOid string
				TimelineItems                        struct {
					Nodes []struct {
						Actor                           struct{ Login string }
						PreviousRefName, CurrentRefName string
					}
				}
			}
		}
	}
	query := `{ repository(owner:"acme",name:"api") { defaultBranchRef { name } pullRequest(number:7) { baseRefName headRefName headRefOid
		timelineItems(last: 1, itemTypes: [BASE_REF_CHANGED_EVENT]) { nodes { ... on BaseRefChangedEvent { actor { login } previousRefName currentRefName } } } } } }`
	alice.graphql(query, &data)
	r, p := data.Repository, data.Repository.PullRequest
	if r.DefaultBranchRef.Name != "trunk" || p.BaseRefName != "trunk" || p.HeadRefName != "renamed-head" || len(p.TimelineItems.Nodes) != 1 {
		t.Fatalf("after the renames: %+v", data)
	}
	if n := p.TimelineItems.Nodes[0]; n.Actor.Login != world.Owner || n.PreviousRefName != "main" || n.CurrentRefName != "trunk" {
		t.Errorf("the base change: %+v", n)
	}
	// The client follows the old name's 301 to the new one.
	if b := alice.object(alice.do(http.MethodGet, "/repos/acme/api/branches/main", ""), http.StatusOK); b["name"] != "trunk" {
		t.Errorf("the old name: %v", b["name"])
	}

	written := alice.object(alice.do(http.MethodPut, "/repos/acme/api/contents/RENAMED.md",
		`{"message":"Written to the renamed head","content":"cmVuYW1lZAo=","branch":"renamed-head"}`), http.StatusCreated)
	sha := asObject(written["commit"])["sha"]
	if got := asObject(alice.object(alice.do(http.MethodGet, pull7, ""), http.StatusOK)["head"]); got["sha"] != sha || got["ref"] != "renamed-head" {
		t.Errorf("#7's head after the write: %v, want %v", got, sha)
	}
}
