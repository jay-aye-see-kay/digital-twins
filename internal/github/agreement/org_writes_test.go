package agreement

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestRemovedCollaboratorIsAssignedNowhere (card 272): both APIs show the same
// assignees of an issue and a pull request before a collaborator is removed
// and after, when neither has them.
func TestRemovedCollaboratorIsAssignedNowhere(t *testing.T) {
	t.Parallel()
	en := newEnv(t)
	en.advance(time.Second)
	en.appendEvents(eventlog.By("owen", prdomain.IssueOpened{Repo: "acme/api", Title: "Shared", Assignees: []string{"alice", "bob"}}))
	cl, owner := en.client(t, "", 100), viewerNamed(world.Owner)
	issues, _ := cl.get(owner, "/repos/acme/api/issues?state=all&per_page=1").body.([]any)
	if len(issues) != 1 {
		t.Fatalf("the newest issue: %v", issues)
	}
	shared := int(num(obj(issues[0])["number"]))
	want := func(when string, number int, logins ...string) {
		t.Helper()
		r := cl.get(owner, fmt.Sprintf("/repos/acme/api/issues/%d", number))
		people, _ := obj(r.body)["assignees"].([]any)
		rest := make([]string, 0, len(people))
		for _, a := range people {
			rest = append(rest, str(obj(a)["login"]))
		}
		g := cl.graphql(owner, fmt.Sprintf(`{ repository(owner: "acme", name: "api") { issueOrPullRequest(number: %d) {
			... on Issue { assignees(first: 10) { nodes { login } } } ... on PullRequest { assignees(first: 10) { nodes { login } } } } } }`, number))
		nodes, _ := obj(obj(obj(g.data["repository"])["issueOrPullRequest"])["assignees"])["nodes"].([]any)
		gql := make([]string, 0, len(nodes))
		for _, a := range nodes {
			gql = append(gql, str(obj(a)["login"]))
		}
		slices.Sort(rest)
		slices.Sort(gql)
		if !slices.Equal(rest, logins) || !slices.Equal(gql, logins) {
			t.Errorf("%s, #%d is assigned to %v over REST and %v over GraphQL, want %v", when, number, rest, gql, logins)
		}
	}
	want("before", shared, "alice", "bob")
	want("before", 3, "alice")
	en.appendEvents(eventlog.By("owen", orgdomain.CollaboratorRemoved{Repo: "acme/api", User: "alice"}))
	want("after", shared, "bob")
	want("after", 3)
}
