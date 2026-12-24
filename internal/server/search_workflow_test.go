package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerListsAnOrganisationsTemplates is an ordinary client workflow
// over the real HTTP server (not a fidelity recording): gh repo list with a
// filter, which searches (its own query, from gh-queries.json, a page at a
// time), for an organisation's templates
// (https://docs.github.com/en/search-github/searching-on-github/searching-for-repositories),
// against the same search over REST. The syntax is believed, not captured.
func TestConsumerListsAnOrganisationsTemplates(t *testing.T) {
	t.Parallel()
	c := newLifecycleClient(t)
	owen := lifecycleClient{t: t, srv: c.srv, token: world.Token(world.Owner)}
	erin := lifecycleClient{t: t, srv: c.srv, token: world.Token(world.Erin)}
	expect := func(who string, c lifecycleClient, q string, want ...string) {
		t.Helper()
		if got := c.searchReposGraphQL(q); !slices.Equal(got, want) {
			t.Errorf("%s, GraphQL, %s: %v, want %v", who, q, got, want)
		}
		if got := c.searchReposREST(q); !slices.Equal(got, want) {
			t.Errorf("%s, REST, %s: %v, want %v", who, q, got, want)
		}
	}
	const templates = "sort:updated-desc fork:true template:true user:acme"
	expect("owen", owen, templates)
	for _, name := range []string{"api", "billing"} { // billing updated last
		owen.object(owen.do(http.MethodPatch, "/repos/acme/"+name, `{"is_template":true}`), http.StatusOK)
	}
	expect("owen", owen, templates, "acme/billing", "acme/api")
	expect("owen", owen, templates+" NOT billing", "acme/api")
	expect("erin, who can't read billing", erin, templates, "acme/api")
}

// searchReposGraphQL reads every page of gh's repository search, one a page.
func (c lifecycleClient) searchReposGraphQL(q string) []string {
	c.t.Helper()
	query := ghQuery(c.t, "gh repo list acme --archived", "RepositoryListSearch")
	var names []string
	vars := map[string]any{"query": q, "perPage": 1}
	for {
		raw, errs := c.graphqlVars(query, vars)
		if len(errs) != 0 {
			c.t.Fatalf("%s: %v", q, errs)
		}
		var data map[string]any
		if err := json.Unmarshal(raw, &data); err != nil {
			c.t.Fatal(err)
		}
		found := asObject(data["search"])
		nodes, _ := found["nodes"].([]any)
		for _, n := range nodes {
			names = append(names, fmt.Sprint(asObject(n)["nameWithOwner"]))
		}
		page := asObject(found["pageInfo"])
		if page["hasNextPage"] != true {
			if found["repositoryCount"] != float64(len(names)) {
				c.t.Errorf("%s: repositoryCount %v, read %v", q, found["repositoryCount"], names)
			}
			return names
		}
		vars["endCursor"] = page["endCursor"]
	}
}

func (c lifecycleClient) searchReposREST(q string) []string {
	c.t.Helper()
	found := c.object(c.do(http.MethodGet, "/search/repositories?q="+url.QueryEscape(q), ""), http.StatusOK)
	items, _ := found["items"].([]any)
	names := make([]string, 0, len(items))
	for _, r := range items {
		names = append(names, fmt.Sprint(asObject(r)["full_name"]))
	}
	return names
}
