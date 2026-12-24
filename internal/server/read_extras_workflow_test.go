package server

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerReadsRenderedBodies is an ordinary client workflow over the
// real HTTP server (not a fidelity recording): a digest mailer asks for a
// pull request with its body rendered
// (https://docs.github.com/en/rest/pulls/pulls#get-a-pull-request, the full
// media type), as GraphQL's bodyHTML and bodyText have it, and is told by
// name where the twin can't render one. The representations of a pull request
// are captured (media-types 47 to 51); an issue's is believed.
func TestConsumerReadsRenderedBodies(t *testing.T) {
	t.Parallel()
	c := newLifecycleClient(t)
	const pull, body = "/repos/acme/api/pulls/3", "Ready for a look."
	full := []string{"Accept", "application/vnd.github.full+json"}
	c.object(c.do(http.MethodPatch, pull, `{"body":"`+body+`"}`), http.StatusOK)

	var data struct {
		Repository struct {
			PullRequest struct{ Body, BodyHTML, BodyText string }
		}
	}
	c.graphql(`{ repository(owner: "acme", name: "api") { pullRequest(number: 3) { body bodyHTML bodyText } } }`, &data)
	want := data.Repository.PullRequest
	if want.Body != body || want.BodyHTML == "" {
		t.Fatalf("GraphQL: %+v", want)
	}
	for _, path := range []string{pull, "/repos/acme/api/issues/3"} {
		got := c.object(c.do(http.MethodGet, path, "", full...), http.StatusOK)
		if got["body"] != want.Body || got["body_html"] != want.BodyHTML || got["body_text"] != want.BodyText {
			t.Errorf("%s: %v, %v, %v; GraphQL has %+v", path, got["body"], got["body_html"], got["body_text"], want)
		}
	}
	// Without the media type the fields aren't there.
	if got := c.object(c.do(http.MethodGet, pull, ""), http.StatusOK); got["body_html"] != nil || got["body_text"] != nil {
		t.Errorf("the default: %v, %v", got["body_html"], got["body_text"])
	}
	c.object(c.do(http.MethodPatch, pull, `{"body":"Ready for **a look**."}`), http.StatusOK)
	c.object(c.do(http.MethodGet, pull, "", full...), http.StatusNotImplemented)
}

// TestConsumerRefetchesByNodeID is an ordinary client workflow over the real
// HTTP server (not a fidelity recording): a sync that stored the node IDs REST
// gave it for a pull request's commits and reactions refetches them in one
// query (https://docs.github.com/en/graphql/guides/using-global-node-ids),
// and a reaction taken back since is null with an error at its place.
// Believed, not captured.
func TestConsumerRefetchesByNodeID(t *testing.T) {
	t.Parallel()
	c := newLifecycleClient(t)
	const pull = "/repos/acme/api/issues/3"
	rocket := c.object(c.do(http.MethodPost, pull+"/reactions", `{"content":"rocket"}`), http.StatusCreated)
	stored := map[string]any{} // node ID to the SHA or content
	commits := c.list(c.do(http.MethodGet, "/repos/acme/api/pulls/3/commits", ""))
	idList := make([]string, 1, len(commits)+1)
	idList[0] = fmt.Sprintf("%q", rocket["node_id"])
	for _, commit := range commits {
		stored[fmt.Sprint(commit["node_id"])] = commit["sha"]
		idList = append(idList, fmt.Sprintf("%q", commit["node_id"]))
	}
	stored[fmt.Sprint(rocket["node_id"])] = "ROCKET"
	if len(stored) < 2 {
		t.Fatalf("stored %v", stored)
	}
	query := `query($id: ID!) { subject: node(id: $id) { id } nodes(ids: [` + strings.Join(idList, " ") + `]) { id ... on Commit { oid } ... on Reaction { content } } }`
	read := func() (nodes []any, errs int) {
		t.Helper()
		body := c.object(c.do(http.MethodPost, "/graphql", fmt.Sprintf(`{"query":%q,"variables":{"id":%q}}`, query, rocket["node_id"])), http.StatusOK)
		nodes, _ = asObject(body["data"])["nodes"].([]any)
		problems, _ := body["errors"].([]any)
		return nodes, len(problems)
	}
	nodes, errs := read()
	if errs != 0 || len(nodes) != len(stored) {
		t.Fatalf("%d errors, nodes %v", errs, nodes)
	}
	for _, n := range nodes {
		o := asObject(n)
		if got := stored[fmt.Sprint(o["id"])]; got == nil || got != o["oid"] && got != o["content"] {
			t.Errorf("refetched %v, stored %v", o, got)
		}
	}
	if r := c.do(http.MethodDelete, fmt.Sprintf("%s/reactions/%.0f", pull, rocket["id"]), ""); r.status != http.StatusNoContent {
		t.Fatalf("delete: %d %s", r.status, r.body)
	}
	if nodes, errs = read(); errs != 2 || len(nodes) != len(stored) || nodes[0] != nil || nodes[1] == nil {
		t.Errorf("after the reaction went: %d errors, nodes %v", errs, nodes)
	}
}

// TestConsumerRanksRepositoriesByStars is an ordinary client workflow over
// the real HTTP server (not a fidelity recording): a dashboard pages through
// an organisation's repositories most starred first
// (https://docs.github.com/en/graphql/reference/enums#repositoryorderfield),
// and the ranking follows a star made over REST. The tie-break by ID is
// believed: the cursors GitHub gave hold the count and then the ID.
func TestConsumerRanksRepositoriesByStars(t *testing.T) {
	t.Parallel()
	c := newLifecycleClient(t)
	ranking := func() []string {
		t.Helper()
		var out []string
		for after := "null"; ; {
			var data struct {
				Organization struct {
					Repositories struct {
						Nodes    []struct{ Name string }
						PageInfo struct {
							HasNextPage bool
							EndCursor   string
						}
					}
				}
			}
			c.graphql(`{ organization(login: "acme") { repositories(first: 1, after: `+after+`, orderBy: {field: STARGAZERS, direction: DESC}) {
				nodes { name } pageInfo { hasNextPage endCursor } } } }`, &data)
			page := data.Organization.Repositories
			for _, n := range page.Nodes {
				out = append(out, n.Name)
			}
			if !page.PageInfo.HasNextPage {
				return out
			}
			after = fmt.Sprintf("%q", page.PageInfo.EndCursor)
		}
	}
	// billing and ops have a star each: the newer first, descending.
	if got := ranking(); !slices.Equal(got, []string{"api", "billing", "ops"}) {
		t.Errorf("ranking: %v", got)
	}
	bob := lifecycleClient{t: t, srv: c.srv, token: world.Token(world.Bob)}
	if r := bob.do(http.MethodPut, "/user/starred/acme/ops", ""); r.status != http.StatusNoContent {
		t.Fatalf("star: %d %s", r.status, r.body)
	}
	if got := ranking(); !slices.Equal(got, []string{"api", "ops", "billing"}) {
		t.Errorf("ranking after bob's star: %v", got)
	}
}
