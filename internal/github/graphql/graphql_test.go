package graphql

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

type fixedClock time.Time

func (c fixedClock) Now() time.Time { return time.Time(c) }

// tokens knows one token, "alice-token".
type tokens struct{}

func (tokens) CredentialForToken(_ context.Context, token string) (auth.Credential, error) {
	if token == "alice-token" {
		return auth.Credential{Viewer: "alice"}, nil
	}
	return auth.Credential{}, fmt.Errorf("%w: token", orgproj.ErrNotFound)
}

func newAuth() *auth.Authenticator {
	return auth.New(tokens{}, fixedClock(time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)))
}

func post(t *testing.T, h http.Handler, query string) (int, string) {
	t.Helper()
	return postAs(t, h, "alice-token", query)
}

func postAs(t *testing.T, h http.Handler, token, query string) (int, string) {
	t.Helper()
	body, err := json.Marshal(map[string]string{"query": query})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/graphql", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("Content-Type %q", ct)
	}
	return rec.Code, rec.Body.String()
}

func newTestHandler(t *testing.T) http.Handler {
	t.Helper()
	h, err := New(newAuth(), nil, nil, nil) // these tests never reach a resolver that reads
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func assertResponse(t *testing.T, h http.Handler, query, want string) {
	t.Helper()
	status, got := post(t, h, query)
	if status != http.StatusOK || got != want {
		t.Errorf("query %s\n got %d %s\nwant 200 %s", query, status, got, want)
	}
}

func TestNonNullRootFieldIsNotImplemented(t *testing.T) {
	t.Parallel()
	// meta is GitHubMetadata!, so its error nulls the whole of data.
	assertResponse(t, newTestHandler(t), `{ meta { gitHubServicesSha } }`,
		`{"data":null,"errors":[{"type":"NOT_IMPLEMENTED","path":["meta"],"locations":[{"line":1,"column":3}],"message":"not implemented: Query.meta"}]}`)
}

func TestNullableRootFieldIsNotImplemented(t *testing.T) {
	t.Parallel()
	assertResponse(t, newTestHandler(t), `query { codeOfConduct(key: "x") { name } }`,
		`{"data":{"codeOfConduct":null},"errors":[{"type":"NOT_IMPLEMENTED","path":["codeOfConduct"],"locations":[{"line":1,"column":9}],"message":"not implemented: Query.codeOfConduct"}]}`)
}

func TestEveryRootFieldIsNotImplemented(t *testing.T) {
	t.Parallel()
	h := newTestHandler(t)
	assertResponse(t, h, `{ a: codeOfConduct(key: "x") { name } b: enterprise(slug: "y") { name } }`,
		`{"data":{"a":null,"b":null},"errors":[`+
			`{"type":"NOT_IMPLEMENTED","path":["a"],"locations":[{"line":1,"column":3}],"message":"not implemented: Query.codeOfConduct"},`+
			`{"type":"NOT_IMPLEMENTED","path":["b"],"locations":[{"line":1,"column":39}],"message":"not implemented: Query.enterprise"}]}`)
}

// A listed field gets past the gate to the generated backstop resolver, which
// answers the same way.
func TestBackstopResolverIsNotImplemented(t *testing.T) {
	t.Parallel()
	h, err := newHandler(Unimplemented{}, map[string]bool{"Query.codeOfConduct": true})
	if err != nil {
		t.Fatal(err)
	}
	assertResponse(t, h, `{ codeOfConduct(key: "x") { name } }`,
		`{"data":{"codeOfConduct":null},"errors":[{"type":"NOT_IMPLEMENTED","path":["codeOfConduct"],"locations":[{"line":1,"column":3}],"message":"not implemented: Query.codeOfConduct"}]}`)
}

func TestIntrospectionIsServed(t *testing.T) {
	t.Parallel()
	assertResponse(t, newTestHandler(t), `{ __typename __schema { queryType { name } } __type(name: "Actor") { kind } }`,
		`{"data":{"__typename":"Query","__schema":{"queryType":{"name":"Query"}},"__type":{"kind":"INTERFACE"}}}`)
}

// A query that isn't valid against GitHub's schema fails validation and
// doesn't execute, so there's no data. gqlgen's message and extensions differ
// from GitHub's (see docs/graphql-codegen.md).
func TestUnknownFieldFailsValidation(t *testing.T) {
	t.Parallel()
	status, got := post(t, newTestHandler(t), `{ meta { noSuchField } }`)
	var resp struct {
		Data   *json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal([]byte(got), &resp); err != nil {
		t.Fatal(err)
	}
	if status != http.StatusOK || resp.Data != nil || len(resp.Errors) != 1 ||
		!strings.Contains(resp.Errors[0].Message, "noSuchField") {
		t.Errorf("got %d %s", status, got)
	}
}

// overlappingFieldsHandler builds a handler with the real field list but
// unimplemented resolvers, so these tests exercise validation only.
func overlappingFieldsHandler(t *testing.T) http.Handler {
	t.Helper()
	h, err := newHandler(Unimplemented{}, implementedFields())
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// GitHub accepts User.name (String) and Team.name (String!) under the same
// response key on RequestedReviewer; gqlparser's default rule rejects it.
// This is the fragment shape from gh's PullRequestByNumber (pr view).
func TestOverlappingFieldsAllowNullabilityAcrossObjectTypes(t *testing.T) {
	t.Parallel()
	query := `{ repository(owner:"acme",name:"api"){ pullRequest(number:1){ reviewRequests(first:5){ nodes{ requestedReviewer{ __typename ...on User{login,name} ...on Bot{login} ...on Team{organization{login} name, slug} } } } } } }`
	status, got := post(t, overlappingFieldsHandler(t), query)
	if status != http.StatusOK {
		t.Fatalf("status %d %s", status, got)
	}
	if strings.Contains(got, `Fields "name" conflict`) {
		t.Fatalf("GitHub-compatible query failed overlapping-fields validation: %s", got)
	}
	// Validation passed; Query.repository is listed but the Unimplemented
	// backstop answers NOT_IMPLEMENTED (no projection needed).
	if !strings.Contains(got, "not implemented: Query.repository") {
		t.Fatalf("expected execution after validation, got %s", got)
	}
}

// Observed on GitHub 2026-11-30: aliased fields of different named types on
// disjoint object parents are accepted too.
func TestOverlappingFieldsAllowDifferentTypesAcrossObjectTypes(t *testing.T) {
	t.Parallel()
	query := `{ repository(owner:"acme",name:"api"){ pullRequest(number:1){ reviewRequests(first:5){ nodes{ requestedReviewer{ ...on User{x: name} ...on Bot{x: login} } } } } } }`
	status, got := post(t, overlappingFieldsHandler(t), query)
	if status != http.StatusOK || strings.Contains(got, `Fields "x" conflict`) ||
		!strings.Contains(got, "not implemented: Query.repository") {
		t.Fatalf("got %d %s", status, got)
	}
}

// Same-parent conflicts still fail, as on GitHub: two different fields aliased
// to the same response name under one object type.
func TestOverlappingFieldsRejectSameParentConflict(t *testing.T) {
	t.Parallel()
	status, got := post(t, newTestHandler(t), `{ viewer { x: login x: name } }`)
	var resp struct {
		Data   *json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal([]byte(got), &resp); err != nil {
		t.Fatal(err)
	}
	if status != http.StatusOK || resp.Data != nil || len(resp.Errors) != 1 ||
		!strings.Contains(resp.Errors[0].Message, `Fields "x" conflict`) {
		t.Errorf("got %d %s", status, got)
	}
}

func TestImplementedFieldsMustBeInSchema(t *testing.T) {
	t.Parallel()
	_, err := newHandler(Unimplemented{}, map[string]bool{"Organization.login": true, "Organization.nope": true, "Actor.login": true})
	if !errors.Is(err, ErrBadImplementedField) || !strings.HasSuffix(err.Error(), ": Actor.login, Organization.nope") {
		t.Errorf("got %v", err)
	}
}

type orgRoot struct{ Unimplemented }

func (orgRoot) Query() exec.QueryResolver { return orgQuery{} }

type orgQuery struct{ UnimplementedQuery }

func (orgQuery) Organization(_ context.Context, login string) (*model.Organization, error) {
	name := "Acme"
	return &model.Organization{Login: login, Name: &name}, nil
}

// The gate covers fields gqlgen reads straight from a model struct, not just
// resolvers: Organization.name is set on the model but isn't listed, so it's
// "not implemented", never the struct's value.
func TestGateCoversModelFields(t *testing.T) {
	t.Parallel()
	h, err := newHandler(orgRoot{}, map[string]bool{"Query.organization": true, "Organization.login": true})
	if err != nil {
		t.Fatal(err)
	}
	assertResponse(t, h, `{ organization(login: "acme") { login name } }`,
		`{"data":{"organization":{"login":"acme","name":null}},"errors":[{"type":"NOT_IMPLEMENTED","path":["organization","name"],"locations":[{"line":1,"column":39}],"message":"not implemented: Organization.name"}]}`)
}

// GitHub authenticates before it reads the query (observed 2026-11-29).
func TestGraphQLAuthentication(t *testing.T) {
	t.Parallel()
	h := newTestHandler(t)

	status, body := postAs(t, h, "bogus", "this is not even GraphQL")
	if status != http.StatusUnauthorized || body != `{"message":"Bad credentials","documentation_url":"https://docs.github.com/rest","status":"401"}` {
		t.Errorf("a bad token: %d %s", status, body)
	}

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/graphql", strings.NewReader(`{"query":"{ viewer { login } }"}`))
	req.RemoteAddr = "203.0.113.9:5555"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	want := `{"message":"API rate limit exceeded for 203.0.113.9. (But here's the good news: Authenticated requests get a higher rate limit. Check out the documentation for more details.)","documentation_url":"https://docs.github.com/rest/overview/resources-in-the-rest-api#rate-limiting"}`
	if rec.Code != http.StatusForbidden || rec.Body.String() != want {
		t.Errorf("no token: %d %s", rec.Code, rec.Body.String())
	}
	for header, value := range map[string]string{
		"X-Ratelimit-Limit": "0", "X-Ratelimit-Remaining": "0", "X-Ratelimit-Used": "0",
		"X-Ratelimit-Resource": "graphql", "X-Ratelimit-Reset": "1795914000",
	} {
		if got := rec.Header().Get(header); got != value {
			t.Errorf("%s = %q, want %q", header, got, value)
		}
	}
}
