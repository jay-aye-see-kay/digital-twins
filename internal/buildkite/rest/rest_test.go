package rest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest/docpages"
)

func readDocs(t *testing.T) *docpages.Docs {
	t.Helper()
	docs, err := docpages.Read(os.DirFS("../../../specs/buildkite/pages"))
	if err != nil {
		t.Fatal(err)
	}
	return docs
}

func ask(t *testing.T, method, path string) (int, refusal) {
	t.Helper()
	w := httptest.NewRecorder()
	Unimplemented().ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), method, path, nil))
	var body refusal
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("%s %s: %v in %q", method, path, err, w.Body)
	}
	return w.Code, body
}

var paramRE = regexp.MustCompile(`\{[^}]*\}`)

// Every endpoint on the pages is answered "not implemented", as itself: by the
// operation of its own method and template, not another whose template also
// matches.
func TestEveryDocumentedEndpointHasARoute(t *testing.T) {
	t.Parallel()
	for _, e := range readDocs(t).Endpoints() {
		status, body := ask(t, e.Method, paramRE.ReplaceAllString(e.Path, "x"))
		if status != http.StatusNotImplemented || body.Message != "not implemented" {
			t.Errorf("%s %s (%s): %d %q; want a 501, not implemented", e.Method, e.Path, e.Page, status, body.Message)
			continue
		}
		i := slices.IndexFunc(operations, func(op operation) bool { return op.id == body.Operation })
		if op := operations[i]; op.method != e.Method || paramRE.ReplaceAllString(op.path, "{}") != paramRE.ReplaceAllString(e.Path, "{}") {
			t.Errorf("%s %s is answered as %s %s", e.Method, e.Path, op.method, op.path)
		}
	}
}

// undocumented says whether an address in the examples is one no page documents:
// the anchor of an API catalogue, which is no endpoint, and an organisation under
// /v2/analytics, in a registry token.
func undocumented(path string) bool {
	return path == "/v2/analytics" || path == "/v2/analytics/organizations/my_great_org"
}

// An address Buildkite puts in an answer leads to an operation, so a consumer
// that follows one is told what isn't implemented.
func TestAddressesInExamplesHaveARoute(t *testing.T) {
	t.Parallel()
	docs := readDocs(t)
	apiRE := regexp.MustCompile(`^https?://api\.buildkite\.com(/v2/[^?]*)`)
	routes := newRouter(operations)
	n := 0
	var follow func(page string, v any)
	follow = func(page string, v any) {
		switch v := v.(type) {
		case []any:
			for _, x := range v {
				follow(page, x)
			}
		case map[string]any:
			for _, x := range v {
				follow(page, x)
			}
		case string:
			m := apiRE.FindStringSubmatch(v)
			if m == nil {
				return
			}
			n++
			if _, ok := routes.match(http.MethodGet, m[1]); !ok && !undocumented(m[1]) {
				t.Errorf("%s has %s, which has no route", page, v)
			}
		}
	}
	for _, op := range operations {
		page := strings.TrimPrefix(strings.TrimPrefix(op.docs, "https://buildkite.com/docs/apis/rest-api"), "/")
		examples, err := docs.Examples(page)
		if err != nil {
			t.Logf("not read: %v", err)
		}
		follow(page, examples)
	}
	if n < 100 {
		t.Errorf("%d addresses in the examples; want the pages' few hundred", n)
	}
}

func TestRouting(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ method, path, want string }{
		{"GET", "/", "root/get-root"},
		{"GET", "/v2/user", "user/get-current-user"},
		{"GET", "/v2/user/", "user/get-current-user"},
		{"GET", "/v2/organizations/a/clusters/b/queues/recommendations", "queues/list-queue-recommendations"},
		{"GET", "/v2/organizations/a/clusters/b/queues/c", "queues/get-queue"},
		{"PATCH", "/v2/organizations/a/clusters/b", "clusters/update-cluster-patch"},
		{"GET", "/v2/organizations/a/jobs/b/log.txt", "jobs/get-job-log-as-txt"},
		{"HEAD", "/v2/organizations/a/jobs/b/log", "jobs/get-log-size-without-downloading"},
		{"HEAD", "/v2/organizations/a", "organizations/get-organization"},
		{"GET", "/v2/organizations/a%2Fb", "organizations/get-organization"},
		{"GET", "/v2/%75ser", "user/get-current-user"},
		{"GET", "/v2/organizations/a/clusters/b/queues/recommend%61tions", "queues/list-queue-recommendations"},
		{"GET", "/v2%2Fuser", ""},
		{"GET", "/v2/organizations//builds", ""},
		{"POST", "/v2/user", ""},
		{"GET", "/v2/nothing", ""},
		{"GET", "/v3/metrics", ""},
	} {
		w := httptest.NewRecorder()
		Unimplemented().ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), c.method, c.path, nil))
		var body refusal
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s %s: %v", c.method, c.path, err)
		}
		if body.Operation != c.want || (w.Code == http.StatusNotFound) != (c.want == "") {
			t.Errorf("%s %s: %d %q, want %q", c.method, c.path, w.Code, body.Operation, c.want)
		}
	}
}
