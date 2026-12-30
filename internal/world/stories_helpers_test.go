package world_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/server"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// storyTwin is a boundary story's committed seed loaded into the binary's
// handler and served over HTTP, asked as a consumer would ask: REST and
// GraphQL with alice's token, and the control plane to change things.
type storyTwin struct {
	t   *testing.T
	srv *httptest.Server
}

// afterStories is when the tests' clock starts: after every story, so the
// whole of one is visible and events a test appends come later. The clock
// steps a second per write.
func afterStories() time.Time { return time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC) }

func newStoryTwin(t *testing.T, name string) *storyTwin {
	t.Helper()
	seed, err := world.StoryJSONL(name)
	if err != nil {
		t.Fatal(err)
	}
	clk, err := clock.NewStep(afterStories(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	// A story begins with the base world, whose image the binary keeps.
	tw, err := twintest.SeededOn(twin.Config{Clock: clk, Rand: rng.New(1)}, world.BaseJSONL(), seed)
	if err != nil {
		t.Fatalf("story %s doesn't load: %v", name, err)
	}
	h, err := server.New(tw.Twin)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(func() {
		srv.Close()
		if err := tw.Close(); err != nil {
			t.Error(err)
		}
	})
	return &storyTwin{t: t, srv: srv}
}

// do sends one request as alice (or to the control plane, which ignores the
// token) and returns the status, the body and the Link header.
func (s *storyTwin) do(method, path string, body []byte) (int, []byte, string) {
	s.t.Helper()
	req, err := http.NewRequestWithContext(s.t.Context(), method, s.srv.URL+path, bytes.NewReader(body))
	if err != nil {
		s.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+world.Token(world.Alice))
	res, err := s.srv.Client().Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer func() {
		if err := res.Body.Close(); err != nil {
			s.t.Error(err)
		}
	}()
	out, err := io.ReadAll(res.Body)
	if err != nil {
		s.t.Fatal(err)
	}
	return res.StatusCode, out, res.Header.Get("Link")
}

// restPage is one page of a REST list.
type restPage struct {
	items []map[string]any
	link  string
}

// rel is the URL of a Link relation, or "" if the header hasn't it.
func (p restPage) rel(name string) string {
	m := regexp.MustCompile(`<([^>]*)>; rel="` + name + `"`).FindStringSubmatch(p.link)
	if m == nil {
		return ""
	}
	return m[1]
}

// list GETs one page of a REST list (a path with its query), which must
// answer 200 with an array.
func (s *storyTwin) list(path string) restPage {
	s.t.Helper()
	status, body, link := s.do(http.MethodGet, path, nil)
	if status != http.StatusOK {
		s.t.Fatalf("GET %s: %d %s", path, status, body)
	}
	var items []map[string]any
	if err := json.Unmarshal(body, &items); err != nil {
		s.t.Fatalf("GET %s: not an array: %s", path, body)
	}
	return restPage{items: items, link: link}
}

// get GETs a REST object.
func (s *storyTwin) get(path string) map[string]any {
	s.t.Helper()
	status, body, _ := s.do(http.MethodGet, path, nil)
	if status != http.StatusOK {
		s.t.Fatalf("GET %s: %d %s", path, status, body)
	}
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		s.t.Fatalf("GET %s: not an object: %s", path, body)
	}
	return out
}

// next follows a page's rel="next" as a client does, verbatim: the twin's
// Link URLs are rooted at the twin.
func (s *storyTwin) next(p restPage) (restPage, bool) {
	s.t.Helper()
	u := p.rel("next")
	if u == "" {
		return restPage{}, false
	}
	path, ok := strings.CutPrefix(u, s.srv.URL)
	if !ok {
		s.t.Fatalf("rel=next %s is not on the twin", u)
	}
	return s.list(path), true
}

// listAll follows rel="next" from the first page to the end, as a sync
// does, and returns every page.
func (s *storyTwin) listAll(path string) []restPage {
	s.t.Helper()
	pages := []restPage{s.list(path)}
	for {
		p, ok := s.next(pages[len(pages)-1])
		if !ok {
			return pages
		}
		pages = append(pages, p)
		if len(pages) > 1000 {
			s.t.Fatalf("GET %s: rel=next never ends", path)
		}
	}
}

// items are every item of the pages, in order.
func items(pages []restPage) []map[string]any {
	var out []map[string]any
	for _, p := range pages {
		out = append(out, p.items...)
	}
	return out
}

// gql runs a GraphQL query as alice and returns its data, failing on any
// error.
func (s *storyTwin) gql(query string, vars map[string]any) map[string]any {
	s.t.Helper()
	data, errs := s.gqlErrors(query, vars)
	if len(errs) != 0 {
		s.t.Fatalf("GraphQL errors: %v\nquery: %s", errs, query)
	}
	return data
}

// gqlErrors runs a GraphQL query and returns its data and errors.
func (s *storyTwin) gqlErrors(query string, vars map[string]any) (map[string]any, []map[string]any) {
	s.t.Helper()
	body, err := json.Marshal(map[string]any{"query": query, "variables": vars})
	if err != nil {
		s.t.Fatal(err)
	}
	status, out, _ := s.do(http.MethodPost, "/graphql", body)
	var parsed struct {
		Data   map[string]any   `json:"data"`
		Errors []map[string]any `json:"errors"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil || status != http.StatusOK {
		s.t.Fatalf("GraphQL: %d %s", status, out)
	}
	return parsed.Data, parsed.Errors
}

// conn is one page of a GraphQL connection.
type conn struct {
	totalCount      int
	hasNextPage     bool
	hasPreviousPage bool
	endCursor       string
	nodes           []map[string]any
}

// connAt reads the connection at a path of field names in data; "[0]"
// steps into the first element of a list.
func connAt(t *testing.T, data map[string]any, path ...string) conn {
	t.Helper()
	var v any = data
	for _, p := range path {
		if p == "[0]" { // the first node of a list
			list, _ := v.([]any)
			if len(list) == 0 {
				t.Fatalf("no first node in %v", v)
			}
			v = list[0]
			continue
		}
		m, ok := v.(map[string]any)
		if !ok {
			t.Fatalf("no %s in %v", p, v)
		}
		v = m[p]
	}
	m, _ := v.(map[string]any)
	info, _ := m["pageInfo"].(map[string]any)
	c := conn{}
	if n, ok := m["totalCount"].(float64); ok {
		c.totalCount = int(n)
	}
	c.hasNextPage, _ = info["hasNextPage"].(bool)
	c.hasPreviousPage, _ = info["hasPreviousPage"].(bool)
	c.endCursor, _ = info["endCursor"].(string)
	nodes, _ := m["nodes"].([]any)
	for _, n := range nodes {
		node, _ := n.(map[string]any)
		c.nodes = append(c.nodes, node)
	}
	return c
}

// gqlAll pages a connection to its end by the variable $after, as a sync
// does, and returns every page.
func (s *storyTwin) gqlAll(query string, path ...string) []conn {
	s.t.Helper()
	var pages []conn
	after := any(nil)
	for {
		c := connAt(s.t, s.gql(query, map[string]any{"after": after}), path...)
		pages = append(pages, c)
		if !c.hasNextPage {
			return pages
		}
		after = c.endCursor
		if len(pages) > 1000 {
			s.t.Fatalf("hasNextPage never ends: %s", query)
		}
	}
}

// nodes are every node of the pages, in order.
func nodes(pages []conn) []map[string]any {
	var out []map[string]any
	for _, p := range pages {
		out = append(out, p.nodes...)
	}
	return out
}

// appendEvents appends JSONL events through the control plane, stamped by
// the clock, as a harness changes the world between a consumer's requests.
func (s *storyTwin) appendEvents(jsonl string) {
	s.t.Helper()
	status, body, _ := s.do(http.MethodPost, "/__control/events", []byte(jsonl))
	if status != http.StatusOK {
		s.t.Fatalf("POST /__control/events: %d %s", status, body)
	}
}

// field is one field of each item as a string (a number as its digits), for
// comparing orders.
func field(list []map[string]any, name string) []string {
	out := make([]string, len(list))
	for i, it := range list {
		out[i] = scalar(it[name])
	}
	return out
}

// scalar is a JSON scalar as a string, a number as its digits.
func scalar(v any) string {
	switch x := v.(type) {
	case float64:
		return strconv.FormatInt(int64(x), 10)
	case string:
		return x
	case nil:
		return "<null>"
	}
	return fmt.Sprint(v)
}

// numbersOf is the pull request numbers of a list, as strings.
func numbersOf(list []map[string]any) []string { return field(list, "number") }

// seq is the numbers from..to (either direction), as strings.
func seq(from, to int) []string {
	var out []string
	step := 1
	if to < from {
		step = -1
	}
	for i := from; ; i += step {
		out = append(out, strconv.Itoa(i))
		if i == to {
			return out
		}
	}
}

// without is list without the values given.
func without(list []string, drop ...string) []string {
	return slices.DeleteFunc(slices.Clone(list), func(s string) bool { return slices.Contains(drop, s) })
}

// distinct reports the first value seen twice, or "".
func duplicate(list []string) string {
	seen := map[string]bool{}
	for _, s := range list {
		if seen[s] {
			return s
		}
		seen[s] = true
	}
	return ""
}

// wantList fails unless got equals want, naming what.
func wantList(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got %v\nwant %v", what, got, want)
	}
}

// ts is a time as the APIs write it.
func ts(t time.Time) string { return t.UTC().Format(time.RFC3339) }
