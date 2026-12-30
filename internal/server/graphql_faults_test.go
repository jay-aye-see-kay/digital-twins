package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// newPages is a twin of acme/pages, whose 101 pull requests are "Page edge 1" on.
func newPages(t *testing.T) *fixture {
	t.Helper()
	seed := twintest.Stories(t, "page-edge-pulls")
	return serveEvents(t, seed, start())
}

// queryTimeoutBody is GraphQL's timeout, in the nth request's answer.
func queryTimeoutBody(n int) string {
	return fmt.Sprintf("{\"data\":null,\"errors\":[{\"message\":\"Something went wrong while executing your query. This may be the result of a timeout, or it could be a GitHub bug. Please include `0000:000000:0000000:0000000:%08X` when reporting this issue.\"}]}", n)
}

// TestGraphQLErrorAtAPath puts an error at a field: the field is null, or the
// nearest parent that can be is, and the rest of data is served.
func TestGraphQLErrorAtAPath(t *testing.T) {
	t.Parallel()
	f := newPages(t)
	alice := world.Token(world.Alice)
	const query = `query Pulls { repository(owner: "acme", name: "pages") { name about: description pullRequests(first: 2) { nodes { number title } } } }`
	const about, pulls = `"about":"Page edges: 100 open pull requests, 101 in all"`, `"pullRequests":{"nodes":[{"number":1,"title":"Page edge 1"},{"number":2,"title":"Page edge 2"}]}`
	whole := `{"data":{"repository":{"name":"pages",` + about + `,` + pulls + `}}}`
	for _, tc := range []struct{ name, fault, want string }{
		{
			"a field that may be null, by its alias", `{"path":"repository.about","type":"FORBIDDEN","message":"No."}`,
			`{"data":{"repository":{"name":"pages","about":null,` + pulls + `}},"errors":[{"type":"FORBIDDEN","path":["repository","about"],"locations":[{"line":1,"column":63}],"message":"No."}]}`,
		},
		{
			"an item's field that may not", `{"path":"repository.pullRequests.nodes[1].title","message":"Broken."}`,
			`{"data":{"repository":{"name":"pages",` + about + `,"pullRequests":{"nodes":[{"number":1,"title":"Page edge 1"},null]}}},"errors":[{"path":["repository","pullRequests","nodes",1,"title"],"locations":[{"line":1,"column":122}],"message":"Broken."}]}`,
		},
		{
			"a connection, which may not", `{"path":"repository.pullRequests","type":"RATE_LIMITED","message":"Slow down."}`,
			`{"data":{"repository":null},"errors":[{"type":"RATE_LIMITED","path":["repository","pullRequests"],"locations":[{"line":1,"column":82}],"message":"Slow down."}]}`,
		},
	} {
		f.do(http.MethodDelete, "/__control/faults", "", "")
		f.script(`{"operation":"Pulls","times":1,"effect":"graphql_error","error":` + tc.fault + `}`)
		got := f.query(alice, query)
		if got.status != http.StatusOK || got.body != tc.want {
			t.Errorf("%s:\n got %d %s\nwant 200 %s", tc.name, got.status, got.body, tc.want)
		}
		if got.header.Get("X-Ratelimit-Remaining") == "0" || got.header.Get("X-Ratelimit-Resource") != "graphql" {
			t.Errorf("%s: the budget's headers %v", tc.name, got.header)
		}
		if fs := f.faults(); fs[0].Matched != 1 || fs[0].Fired != 1 {
			t.Errorf("%s: %+v", tc.name, fs)
		}
		if got := f.query(alice, query); got.body != whole {
			t.Errorf("%s, after: %s", tc.name, got.body)
		}
	}
}

// TestGraphQLErrorMessages: the messages of an error that is given none.
func TestGraphQLErrorMessages(t *testing.T) {
	t.Parallel()
	f := newManual(t)
	f.script(`{"operation":"Repo","times":1,"effect":"graphql_error","error":{"path":"repository","type":"RATE_LIMITED"}}`)
	f.script(`{"operation":"Repo","after":1,"times":1,"effect":"graphql_error","error":{"path":"repository"}}`)
	const at = `"path":["repository"],"locations":[{"line":1,"column":14}],"message":`
	for _, want := range []string{
		`{"data":{"repository":null},"errors":[{"type":"RATE_LIMITED",` + at + `"API rate limit exceeded for user ID 2."}]}`,
		strings.Replace(queryTimeoutBody(2), `{"data":null,"errors":[{"message":`, `{"data":{"repository":null},"errors":[{`+at, 1),
		repoData,
	} {
		if got := f.query("bob-token", repoQuery); got.status != http.StatusOK || got.body != want {
			t.Errorf("got %d %s\nwant 200 %s", got.status, got.body, want)
		}
	}
}

// TestGraphQLErrorNotReached: a query without the rule's field is answered as
// usual, and the rule shows that it matched and did nothing. So does one refused
// before it runs.
func TestGraphQLErrorNotReached(t *testing.T) {
	t.Parallel()
	f := newManual(t)
	f.script(`{"path":"/graphql","effect":"graphql_error","error":{"path":"repository.pullRequests"}}`)
	if got := f.query("alice-token", repoQuery); got.body != repoData {
		t.Errorf("without the field: %d %s", got.status, got.body)
	}
	if got := f.query("alice-token", `{ nothing }`); strings.Contains(got.body, "Something went wrong") {
		t.Errorf("not valid: %s", got.body)
	}
	if fs := f.faults(); fs[0].Matched != 2 || fs[0].Fired != 0 {
		t.Errorf("rule state %+v", fs)
	}
}

// TestGraphQLErrorOnAMutation: an error at the mutation's own field comes before
// it writes, and one under it after.
func TestGraphQLErrorOnAMutation(t *testing.T) {
	t.Parallel()
	f := newManual(t)
	create := func(name string) string {
		return `mutation Create { createRepository(input: {name: "` + name + `", visibility: PRIVATE}) { repository { name } } }`
	}
	f.script(`{"operation":"Create","times":1,"effect":"graphql_error","error":{"path":"createRepository","type":"RATE_LIMITED"}}`)
	f.script(`{"operation":"Create","after":1,"effect":"graphql_error","error":{"path":"createRepository.repository"}}`)
	for _, tc := range []struct {
		name, data string
		status     int
	}{
		{"refused", `{"data":{"createRepository":null},`, http.StatusNotFound},
		{"written", `{"data":{"createRepository":{"repository":null}},`, http.StatusOK},
	} {
		if got := f.query("alice-token", create(tc.name)); !strings.HasPrefix(got.body, tc.data) {
			t.Errorf("%s: %s", tc.name, got.body)
		}
		if got := f.do(http.MethodGet, "/repos/alice/"+tc.name, "alice-token", ""); got.status != tc.status {
			t.Errorf("%s: then %d, want %d", tc.name, got.status, tc.status)
		}
	}
}

// TestQueryTimeout: GraphQL's own timeout, in place of the query.
func TestQueryTimeout(t *testing.T) {
	t.Parallel()
	f := newManual(t)
	f.script(`{"operation":"Repo","times":1,"effect":"query_timeout"}`)
	f.script(`{"operation":"Repo","after":1,"times":1,"effect":"query_timeout","status":502}`)
	for i, status := range []int{http.StatusOK, http.StatusBadGateway} {
		got := f.query("alice-token", repoQuery)
		if got.status != status || got.body != queryTimeoutBody(i+1) || got.header.Get("X-Ratelimit-Resource") != "graphql" {
			t.Errorf("got %d %s %v\nwant %d %s", got.status, got.body, got.header, status, queryTimeoutBody(i+1))
		}
	}
	if got := f.query("alice-token", repoQuery); got.body != repoData {
		t.Errorf("after: %s", got.body)
	}
}

// TestSizeRuleCountsNodes gives each query's answer a rule of exactly its nodes,
// which lets it through uncounted, and one of a node fewer, which times it out.
func TestSizeRuleCountsNodes(t *testing.T) {
	t.Parallel()
	f := newPages(t)
	alice := world.Token(world.Alice)
	const last = `pullRequests(last: 3) `
	for _, tc := range []struct {
		name, fields string
		nodes        int
	}{
		{"items that came back, not those asked for", `pullRequests(first: 100, states: CLOSED) { nodes { number } }`, 1},
		{"nodes and edges are the same items", last + `{ nodes { number } edges { cursor node { number } } }`, 3},
		{"edges by an alias", last + `{ e: edges { cursor } }`, 3},
		{"a connection under each item", last + `{ nodes { commits(first: 5) { nodes { id } } } }`, 6},
		{"two selections of one field", last + `{ nodes { number } } ` + last + `{ nodes { title } }`, 3},
		{"two fields by aliases", `a: ` + last + `{ nodes { number } } b: ` + last + `{ nodes { number } }`, 6},
		{"a fragment", `... on Repository { ` + last + `{ nodes { number } } }`, 3},
		{"no items selected", last + `{ totalCount }`, 0},
	} {
		query := `query Sized { repository(owner: "acme", name: "pages") { ` + tc.fields + ` } }`
		f.do(http.MethodDelete, "/__control/faults", "", "")
		plain := f.query(alice, query)
		f.script(fmt.Sprintf(`{"operation":"Sized","effect":"query_timeout","over_nodes":%d}`, tc.nodes))
		if got := f.query(alice, query); got.status != http.StatusOK || got.body != plain.body || strings.Contains(got.body, `"errors"`) {
			t.Errorf("%s, not over: %d %s", tc.name, got.status, got.body)
		}
		if fs := f.faults(); fs[0].Matched != 0 {
			t.Errorf("%s: counted when not over: %+v", tc.name, fs)
		}
		if tc.nodes == 0 {
			continue
		}
		f.script(fmt.Sprintf(`{"operation":"Sized","effect":"query_timeout","over_nodes":%d}`, tc.nodes-1))
		if got := f.query(alice, query); !strings.HasPrefix(got.body, `{"data":null,"errors":[{"message":"Something went wrong`) {
			t.Errorf("%s, over: %d %s", tc.name, got.status, got.body)
		}
	}
}

// TestSizeRuleWindow: a size rule counts only the queries over its size, and
// neither hides another rule's fault nor counts a query that one answered.
func TestSizeRuleWindow(t *testing.T) {
	t.Parallel()
	f := newPages(t)
	alice := world.Token(world.Alice)
	ask := func(first int) int {
		return f.query(alice, fmt.Sprintf(`query Sized { repository(owner: "acme", name: "pages") { pullRequests(first: %d) { nodes { number } } } }`, first)).status
	}
	f.script(`{"path":"/graphql","after":1,"times":1,"effect":"query_timeout","over_nodes":5,"status":502}`)
	f.script(`{"path":"/graphql","after":2,"times":1,"effect":"service_unavailable"}`)
	sizes := []int{6, 5, 6, 6, 6}
	got := make([]int, 0, len(sizes))
	for _, first := range sizes {
		got = append(got, ask(first))
	}
	if want := "[200 200 503 502 200]"; fmt.Sprint(got) != want {
		t.Errorf("got %v, want %s", got, want)
	}
	if fs := f.faults(); fs[0].Matched != 3 || fs[0].Fired != 1 || fs[1].Matched != 5 || fs[1].Fired != 1 {
		t.Errorf("rule states %+v", fs)
	}
}
