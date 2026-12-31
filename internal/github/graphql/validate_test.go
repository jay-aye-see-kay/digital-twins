package graphql

import (
	"encoding/json"

	gqlgen "github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
	gqlvalidator "github.com/vektah/gqlparser/v2/validator"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// postBody posts a raw body as alice and returns the status and the body.
func postBody(t *testing.T, h http.Handler, body string) (int, string) {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/graphql", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer alice-token")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func sameJSON(t *testing.T, got, want string) bool {
	t.Helper()
	var g, w any
	if err := json.Unmarshal([]byte(got), &g); err != nil {
		t.Errorf("twin body isn't JSON: %s", got)
		return false
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatal(err)
	}
	return reflect.DeepEqual(g, w)
}

// Every GraphQL exchange of the validation capture that needs no data gets
// GitHub's answer exactly: status, and every key of the body. The capture's
// pagination steps read the lab organisation; they are checked by the
// fidelity replay, and by TestConnectionArgumentErrors here.
func TestValidationCaptureExactly(t *testing.T) {
	t.Parallel()
	h := newTestHandler(t)
	for _, dir := range []string{"20261202T041348Z-validation", "20261129T034940Z-reads"} {
		files, err := filepath.Glob(filepath.Join("..", "..", "..", "captures", dir, "*-alpha-graphql*.json"))
		if err != nil || len(files) == 0 {
			t.Fatalf("no capture in %s: %v", dir, err)
		}
		checked := 0
		for _, file := range files {
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var ex struct {
				Request struct {
					Body json.RawMessage `json:"body"`
				} `json:"request"`
				Response struct {
					Status int             `json:"status"`
					Body   json.RawMessage `json:"body"`
				} `json:"response"`
			}
			if err := json.Unmarshal(raw, &ex); err != nil {
				t.Fatal(err)
			}
			var resp struct {
				Data   json.RawMessage   `json:"data"`
				Errors []json.RawMessage `json:"errors"`
			}
			_ = json.Unmarshal(ex.Response.Body, &resp)
			introspection := strings.Contains(string(ex.Request.Body), "__type")
			if len(resp.Errors) == 0 && !introspection || resp.Data != nil && !introspection {
				continue // reads data, or isn't about errors
			}
			body := string(ex.Request.Body)
			var text string
			if json.Unmarshal(ex.Request.Body, &text) == nil {
				body = text // a body that isn't JSON is kept as a string
			}
			status, got := postBody(t, h, body)
			if status != ex.Response.Status || !sameJSON(t, got, string(ex.Response.Body)) {
				t.Errorf("%s\nsent %s\n got %d %s\nwant %d %s", filepath.Base(file), body, status, got, ex.Response.Status, ex.Response.Body)
			}
			checked++
		}
		if checked == 0 {
			t.Errorf("%s: nothing checked", dir)
		}
	}
}

// What GitHub was not seen to answer follows graphql-ruby's rules: these
// pin the twin's beliefs, so a change to them is deliberate.
func TestValidationBelieved(t *testing.T) {
	t.Parallel()
	h := newTestHandler(t)
	for _, tc := range []struct{ name, body, want string }{
		{"an anonymous query's path", `{"query":"{ viewer { nope } }"}`,
			`{"errors":[{"path":["query","viewer","nope"],"extensions":{"code":"undefinedField","typeName":"User","fieldName":"nope"},"locations":[{"line":1,"column":12}],"message":"Field 'nope' doesn't exist on type 'User'"}]}`},
		{"@defer, which is gqlparser's and not GitHub's", `{"query":"{ viewer { ... @defer(label: \"x\") { login } } }"}`,
			`{"errors":[{"path":["query","viewer","..."],"extensions":{"code":"undefinedDirective","directiveName":"defer"},"locations":[{"line":1,"column":16}],"message":"Directive @defer is not defined"}]}`},
		{"an alias names the path", `{"query":"{ me: viewer { nope } }"}`,
			`{"errors":[{"path":["query","me","nope"],"extensions":{"code":"undefinedField","typeName":"User","fieldName":"nope"},"locations":[{"line":1,"column":16}],"message":"Field 'nope' doesn't exist on type 'User'"}]}`},
		{"an anonymous query's unused variable", `{"query":"query ($a: Int) { viewer { login } }"}`,
			`{"errors":[{"path":["query"],"extensions":{"code":"variableNotUsed","variableName":"a"},"locations":[{"line":1,"column":1}],"message":"Variable $a is declared by anonymous query but not used"}]}`},
		{"a fragment's undeclared variable", `{"query":"query Q { viewer { ...F } } fragment F on User { repositories(first: $n) { totalCount } }"}`,
			`{"errors":[{"path":["fragment F","repositories","first"],"extensions":{"code":"variableNotDefined","variableName":"n"},"locations":[{"line":1,"column":70}],"message":"Variable $n is used by Q but not declared"}]}`},
		{"a fragment's variable of the wrong type", `{"query":"query Q($n: String) { viewer { ...F } } fragment F on User { repositories(first: $n) { totalCount } }"}`,
			`{"errors":[{"path":["fragment F","repositories","first"],"extensions":{"code":"variableMismatch","variableName":"n","typeName":"String","argumentName":"first","errorMessage":"Type mismatch"},"locations":[{"line":1,"column":75}],"message":"Type mismatch on variable $n and argument first (String / Int)"}]}`},
		{"a fragment's mismatch once, though two operations reach it (captured, card 043)", `{"operationName":"A","query":"query A($n: String) { viewer { ...F } } query B($n: String) { viewer { ...F } } fragment F on User { repositories(first: $n) { totalCount } }"}`,
			`{"errors":[{"path":["fragment F","repositories","first"],"extensions":{"code":"variableMismatch","variableName":"n","typeName":"String","argumentName":"first","errorMessage":"Type mismatch"},"locations":[{"line":1,"column":115}],"message":"Type mismatch on variable $n and argument first (String / Int)"}]}`},
		{"a null default leaves a variable nullable", `{"query":"query Q($ids: [ID!] = null) { nodes(ids: $ids) { id } }"}`,
			`{"errors":[{"path":["query Q","nodes","ids"],"extensions":{"code":"variableMismatch","variableName":"ids","typeName":"[ID!]","argumentName":"ids","errorMessage":"Nullability mismatch"},"locations":[{"line":1,"column":37}],"message":"Nullability mismatch on variable $ids and argument ids ([ID!] / [ID!]!)"}]}`},
		{"a conflict inside a fragment, once", `{"query":"query Q { viewer { ...F ...F } } fragment F on User { ...G } fragment G on User { a: login a: name }"}`,
			`{"errors":[{"path":[],"extensions":{"code":"fieldConflict","fieldName":"a","conflicts":"login or name"},"locations":[{"line":1,"column":83},{"line":1,"column":92}],"message":"Field 'a' has a field conflict: login or name?"}]}`},
		{"a named spread on an impossible type", `{"query":"query Q { viewer { ...F } } fragment F on Organization { login }"}`,
			`{"errors":[{"path":["query Q","viewer","... F"],"extensions":{"code":"cannotSpreadFragment","typeName":"Organization","fragmentName":"F","parentName":"User"},"locations":[{"line":1,"column":20}],"message":"Fragment F on Organization can't be spread inside User"}]}`},
		{"a fragment on a scalar", `{"query":"query Q { viewer { ... on String { length } } }"}`,
			`{"errors":[{"path":["query Q","viewer","... on String"],"extensions":{"code":"fragmentOnNonCompositeType","typeName":"String"},"locations":[{"line":1,"column":20}],"message":"Invalid fragment on type String (must be Union, Interface or Object)"}]}`},
		{"a nested input field's bad value", `{"query":"query Q { viewer { repositories(first: 1, orderBy: {field: NAME, direction: UP}) { totalCount } } }"}`,
			`{"errors":[{"path":["query Q","viewer","repositories","orderBy","direction"],"extensions":{"code":"argumentLiteralsIncompatible","typeName":"InputObject","argumentName":"direction"},"locations":[{"line":1,"column":52}],"message":"Argument 'direction' on InputObject 'RepositoryOrder' has an invalid value (UP). Expected type 'OrderDirection!'."}]}`},
		{"a directive's bad value", `{"query":"query Q { viewer { login @include(if: 1) } }"}`,
			`{"errors":[{"path":["query Q","viewer","login","if"],"extensions":{"code":"argumentLiteralsIncompatible","typeName":"Directive","argumentName":"if"},"locations":[{"line":1,"column":26}],"message":"Argument 'if' on Directive 'include' has an invalid value (1). Expected type 'Boolean!'."}]}`},
		{"a directive in the wrong place", `{"query":"query Q @skip(if: true) { viewer { login } }"}`,
			`{"errors":[{"path":["query Q"],"extensions":{"code":"directiveCannotBeApplied","targetName":"OperationDefinition","name":"skip"},"locations":[{"line":1,"column":9}],"message":"'@skip' can't be applied to queries (allowed: fields, fragment spreads, inline fragments)"}]}`},
		{"an argument conflict", `{"query":"query Q { viewer { r: repositories(first: 1) { totalCount } r: repositories(first: 2) { totalCount } } }"}`,
			`{"errors":[{"path":[],"extensions":{"code":"fieldConflict","fieldName":"r","conflicts":"{first:\"1\"} or {first:\"2\"}"},"locations":[{"line":1,"column":20},{"line":1,"column":61}],"message":"Field 'r' has an argument conflict: {first:\"1\"} or {first:\"2\"}?"}]}`},
		{"an enum variable", `{"query":"query Q($p: RepositoryPrivacy) { viewer { repositories(first: 1, privacy: $p) { totalCount } } }","variables":{"p":"SECRET"}}`,
			`{"errors":[{"extensions":{"value":"SECRET","problems":[{"path":[],"explanation":"Expected \"SECRET\" to be one of: PRIVATE, PUBLIC"}]},"locations":[{"line":1,"column":9}],"message":"Variable $p of type RepositoryPrivacy was provided invalid value"}]}`},
		{"an input object variable", `{"query":"query Q($o: RepositoryOrder) { viewer { repositories(first: 1, orderBy: $o) { totalCount } } }","variables":{"o":{"field":"NAME","nope":1}}}`,
			`{"errors":[{"extensions":{"value":{"field":"NAME","nope":1},"problems":[{"path":["nope"],"explanation":"Field is not defined on RepositoryOrder"},{"path":["direction"],"explanation":"Expected value to not be null"}]},"locations":[{"line":1,"column":9}],"message":"Variable $o of type RepositoryOrder was provided invalid value for nope (Field is not defined on RepositoryOrder), direction (Expected value to not be null)"}]}`},
		{"a list variable", `{"query":"query Q($ids: [ID!]!) { nodes(ids: $ids) { id } }","variables":{"ids":["a",null]}}`,
			`{"errors":[{"extensions":{"value":["a",null],"problems":[{"path":[1],"explanation":"Expected value to not be null"}]},"locations":[{"line":1,"column":9}],"message":"Variable $ids of type [ID!]! was provided invalid value for 1 (Expected value to not be null)"}]}`},
		{"variables as a JSON string", `{"query":"query Q($n: Int!) { viewer { repositories(first: $n) { totalCount } } }","variables":"{\"n\":\"x\"}"}`,
			`{"errors":[{"extensions":{"value":"x","problems":[{"path":[],"explanation":"Could not coerce value \"x\" to Int"}]},"locations":[{"line":1,"column":9}],"message":"Variable $n of type Int! was provided invalid value"}]}`},
		{"a blank query", `{"query":"  "}`, `{"errors":[{"message":"A query attribute must be specified and must be a string."}]}`},
		{"a JSON scalar body", `5`, `{"message":"Body should be a JSON object","documentation_url":"https://docs.github.com/graphql","status":"400"}`},
		{"a parse error in a value", `{"query":"query Q { viewer(x: ) { login } }"}`,
			`{"errors":[{"locations":[{"line":1,"column":21}],"message":"Unexpected ) at [1, 21]"}]}`},
		{"an expected keyword", `{"query":"fragment F User { login }"}`,
			`{"errors":[{"locations":[{"line":1,"column":12}],"message":"Expected ON, actual: NAME (\"User\") at [1, 12]"}]}`},
	} {
		_, got := postBody(t, h, tc.body)
		if !sameJSON(t, got, tc.want) {
			t.Errorf("%s\n got %s\nwant %s", tc.name, got, tc.want)
		}
	}
}

// Valid queries, including the tricky ones the rules must not refuse, run:
// their responses have data.
func TestValidationAcceptsValidQueries(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	for _, q := range []string{
		`{ viewer { login, login } }`,
		`query Q($n: Int = 5) { viewer { repositories(first: $n) { totalCount } } }`,
		`query Q($n: Int!) { viewer { repositories(first: $n) { totalCount } } }`,
		`query Q($skip: Boolean!) { viewer { login @skip(if: $skip) } }`,
		`query Q($o: OrderDirection!) { viewer { repositories(first: 1, orderBy: {field: NAME, direction: $o}) { totalCount } } }`,
		`query Q($id: ID!) { nodes(ids: [$id]) { id } }`,
		`query Q { nodes(ids: "one") { id } }`,
		`query Q { node(id: "x") { ... on Issue { s: state } ... on PullRequest { p: state } } }`,
		`query Q { node(id: "x") { ... on User { x: login } ... on Organization { x: login } } }`,
		`query Q { viewer { ...A ...A } } fragment A on User { login }`,
		`query Q { viewer { a: repositories(first: 1) { totalCount } a: repositories(first: 1) { nodes { name } } } }`,
		`query Q { search(query: "x", type: ISSUE, first: 1) { nodes { ... on Issue { title } ... on PullRequest { title } } } }`,
		`{ __schema { types { name kind fields(includeDeprecated: true) { name args { name type { kind name ofType { kind name ofType { kind name ofType { kind name } } } } } } } } }`,
	} {
		body, err := json.Marshal(map[string]any{"query": q, "variables": map[string]any{"n": 1, "skip": false, "o": "ASC", "id": "x"}})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/graphql", strings.NewReader(string(body)))
		req.Header.Set("Authorization", "Bearer "+token("alice"))
		rec := httptest.NewRecorder()
		if err := f.tw.Exclusive(func() error { f.h.ServeHTTP(rec, req); return nil }); err != nil {
			t.Fatal(err)
		}
		var resp map[string]json.RawMessage
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if _, ran := resp["data"]; !ran {
			t.Errorf("%s\n got %d %s", q, rec.Code, rec.Body.String())
		}
	}
}

// gh's PullRequestByNumber selects name under User (String) and Team
// (String!): the spec's SameResponseShape refuses it, but GitHub runs it
// (believed, card 039; card 043 records it). Neither the twin's own rules
// nor gqlgen's backstop refuse it, nor the same shapes a level down, under
// two object types.
func TestValidationAcceptsShapesAcrossObjectTypes(t *testing.T) {
	t.Parallel()
	schema := exec.NewExecutableSchema(exec.Config{}).Schema()
	for _, q := range []string{
		`query Q { node(id: "x") { ... on ReviewRequest { requestedReviewer { __typename ...on User{login,name} ...on Bot{login} ...on Team{organization{login} name, slug} } } } }`,
		`query Q { node(id: "x") { ... on User { r: repository(name: "a") { x: name } } ... on Organization { r: repository(name: "a") { x: description } } } }`,
	} {
		if errs := checkQuery(schema, &gqlgen.RawParams{Query: q}); errs != nil {
			t.Errorf("refused: %v", errs)
		}
		doc, err := parser.ParseQuery(&ast.Source{Input: q})
		if err != nil {
			t.Fatal(err)
		}
		if errs := gqlvalidator.ValidateWithRules(schema, doc, backstopRules()); errs != nil {
			t.Errorf("backstop refused: %v", errs)
		}
	}
}

// Every way of sending a query reaches checkQuery before it can run: gqlgen's
// backstop no longer has OverlappingFieldsCanBeMerged (backstopRules), so a
// transport that skipped the twin's own validation would run a query with a
// field conflict. Whatever the method and encoding, a conflicting query is
// refused in GitHub's words or not run at all, never answered with data.
func TestEveryTransportChecksTheQuery(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	const query = `query Q { viewer { a: login a: name } }`
	jsonBody := `{"query":"` + query + `"}`
	form := url.Values{"query": {query}}.Encode()
	var multipart strings.Builder
	multipart.WriteString("--B\r\nContent-Disposition: form-data; name=\"operations\"\r\n\r\n" + jsonBody + "\r\n--B\r\n" +
		"Content-Disposition: form-data; name=\"map\"\r\n\r\n{}\r\n--B--\r\n")
	type send struct{ method, contentType, query, body string }
	methods := []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions, http.MethodHead}
	sends := make([]send, 0, 5*len(methods))
	for _, m := range methods {
		sends = append(sends,
			send{m, "", "?" + form, ""},
			send{m, "application/json", "", jsonBody},
			send{m, "application/graphql", "", query},
			send{m, "application/x-www-form-urlencoded", "", form},
			send{m, "multipart/form-data; boundary=B", "", multipart.String()},
		)
	}
	for _, s := range sends {
		req := httptest.NewRequestWithContext(t.Context(), s.method, "/graphql"+s.query, strings.NewReader(s.body))
		req.Header.Set("Authorization", "Bearer "+token("alice"))
		if s.contentType != "" {
			req.Header.Set("Content-Type", s.contentType)
		}
		rec := httptest.NewRecorder()
		if err := f.tw.Exclusive(func() error { f.h.ServeHTTP(rec, req); return nil }); err != nil {
			t.Fatal(err)
		}
		var resp map[string]json.RawMessage
		if json.Unmarshal(rec.Body.Bytes(), &resp) != nil {
			continue // not a GraphQL response at all
		}
		if data, ran := resp["data"]; ran && string(data) != "null" {
			t.Errorf("%s %s (%s) ran the query: %d %s", s.method, s.query, s.contentType, rec.Code, rec.Body.String())
		}
		if s.method == http.MethodPost && strings.HasPrefix(s.contentType, "application/json") && !strings.Contains(rec.Body.String(), codeFieldConflict) {
			t.Errorf("POST JSON: not GitHub's field conflict: %d %s", rec.Code, rec.Body.String())
		}
	}
}
