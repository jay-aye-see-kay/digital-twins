package graphql

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
	gqlvalidator "github.com/vektah/gqlparser/v2/validator"
	"github.com/vektah/gqlparser/v2/validator/rules"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
)

// ghQuery is one query gh sent, from testdata/gh-queries.json
// (scripts/gh-queries.sh, gh 2.106.1).
type ghQuery struct {
	Commands  []string       `json:"commands"`
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables"`
}

func ghQueries(t *testing.T) []ghQuery {
	t.Helper()
	raw, err := os.ReadFile("testdata/gh-queries.json")
	if err != nil {
		t.Fatal(err)
	}
	var qs []ghQuery
	if err := json.Unmarshal(raw, &qs); err != nil {
		t.Fatal(err)
	}
	if len(qs) == 0 {
		t.Fatal("no gh queries")
	}
	return qs
}

// Every query gh sends for the twin's domains runs: GitHub runs them all, so
// none may stop at validation, the twin's or gqlgen's backstop, or at its
// variables. A field the twin doesn't serve is an execution error, with data.
// alice's token has read:project too, as the Projects fields gh reads need it
// (resolver_pr_projects.go): without it, GitHub refuses those queries before
// they run, as the twin does.
func TestValidationAcceptsGhQueries(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	alice := projectReader(f, "read:project")
	for _, q := range ghQueries(t) {
		body, err := json.Marshal(map[string]any{"query": q.Query, "variables": q.Variables})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/graphql", strings.NewReader(string(body)))
		req.Header.Set("Authorization", "Bearer "+token(alice))
		rec := httptest.NewRecorder()
		if err := f.tw.Exclusive(func() error { f.h.ServeHTTP(rec, req); return nil }); err != nil {
			t.Fatal(err)
		}
		var resp struct {
			Data   json.RawMessage `json:"data"`
			Errors []struct {
				Message string `json:"message"`
			} `json:"errors"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		ran := resp.Data != nil
		for _, e := range resp.Errors {
			ran = ran && strings.HasPrefix(e.Message, "not implemented: ")
		}
		if rec.Code != http.StatusOK || !ran {
			t.Errorf("%s\n got %d %.600s", q.Commands[0], rec.Code, rec.Body.String())
		}
	}
}

// The gqlparser rules stricter than GitHub, found by running gh's queries
// through each of its default rules: only OverlappingFieldsCanBeMerged
// (card 039), which backstopRules leaves out. A gqlparser upgrade or a new
// gh query that finds another fails here.
func TestBackstopRulesStricterThanGitHub(t *testing.T) {
	t.Parallel()
	schema := exec.NewExecutableSchema(exec.Config{}).Schema()
	refusing := map[string][]string{}
	for _, q := range ghQueries(t) {
		doc, err := parser.ParseQuery(&ast.Source{Input: q.Query})
		if err != nil {
			t.Fatalf("%s: %v", q.Commands[0], err)
		}
		for _, e := range gqlvalidator.ValidateWithRules(schema, doc, rules.NewDefaultRules()) {
			if !slices.Contains(refusing[e.Rule], q.Commands[0]) {
				refusing[e.Rule] = append(refusing[e.Rule], q.Commands[0])
			}
		}
		if errs := gqlvalidator.ValidateWithRules(schema, doc, backstopRules()); errs != nil {
			t.Errorf("backstop refuses %s: %v", q.Commands[0], errs)
		}
	}
	got := make([]string, 0, len(refusing))
	for rule := range refusing {
		got = append(got, rule)
	}
	slices.Sort(got)
	if want := []string{rules.OverlappingFieldsCanBeMergedRule.Name}; !slices.Equal(got, want) {
		t.Errorf("rules refusing gh's queries: %v, want %v\n%v", got, want, refusing)
	}
	if !slices.Contains(refusing[rules.OverlappingFieldsCanBeMergedRule.Name], "gh pr view 1 -R acme/api --json reviewRequests") {
		t.Errorf("OverlappingFieldsCanBeMerged no longer refuses gh's reviewRequests: %v", refusing)
	}
}

// Under one parent the twin keeps every check of the spec's
// OverlappingFieldsCanBeMerged, in graphql-ruby's words. Believed: GitHub
// was seen to refuse only two different fields (validation 068); the rest
// follows the spec and graphql-ruby, for card 043 to record.
func TestValidationRefusesConflictsUnderOneParent(t *testing.T) {
	t.Parallel()
	h := newTestHandler(t)
	for _, tc := range []struct{ name, query, want string }{
		{"two fields, one type twice", `query Q { viewer { ... on User { x: name } ... on User { x: login } } }`,
			`{"errors":[{"path":[],"extensions":{"code":"fieldConflict","conflicts":"name or login","fieldName":"x"},"locations":[{"line":1,"column":34},{"line":1,"column":58}],"message":"Field 'x' has a field conflict: name or login?"}]}`},
		{"nullability, an interface and its object", `query Q { viewer { ... on ProfileOwner { x: email } ... on User { x: email } } }`,
			`{"errors":[{"path":[],"extensions":{"code":"fieldConflict","conflicts":"` + "`String` or `String!`" + `","fieldName":"x"},"locations":[{"line":1,"column":42},{"line":1,"column":67}],"message":"Field 'x' has a return_type conflict: ` + "`String` or `String!`" + `?"}]}`},
		{"an interface and an object", `query Q { node(id: "x") { ... on Node { x: id } ... on User { x: login } } }`,
			`{"errors":[{"path":[],"extensions":{"code":"fieldConflict","conflicts":"id or login","fieldName":"x"},"locations":[{"line":1,"column":41},{"line":1,"column":63}],"message":"Field 'x' has a field conflict: id or login?"}]}`},
		{"nested, under one field merged", `query Q { viewer { r: repository(name: "a") { x: name } r: repository(name: "a") { x: description } } }`,
			`{"errors":[{"path":[],"extensions":{"code":"fieldConflict","conflicts":"name or description","fieldName":"x"},"locations":[{"line":1,"column":47},{"line":1,"column":84}],"message":"Field 'x' has a field conflict: name or description?"}]}`},
	} {
		_, got := post(t, h, tc.query)
		if !sameJSON(t, got, tc.want) {
			t.Errorf("%s\n got %s\nwant %s", tc.name, got, tc.want)
		}
	}
}
