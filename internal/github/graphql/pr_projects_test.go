package graphql

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/consistdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// ghProjectItems is gh 2.106.1's query for `pr view`'s projects, word for
// word (GH_DEBUG=api against the twin; the same text as in cli/cli#12904).
const ghProjectItems = `query PullRequestProjectItems($endCursor:String$name:String!$number:Int!$owner:String!){repository(owner: $owner, name: $name){pullRequest(number: $number){projectItems(first: 100, after: $endCursor){totalCount,nodes{id,project{id,title},status:fieldValueByName(name: "Status"){... on ProjectV2ItemFieldSingleSelectValue{optionId,name}}},pageInfo{hasNextPage,endCursor}}}}}`

func ghProjectVars(number int) map[string]any {
	return map[string]any{"endCursor": nil, "name": "api", "number": number, "owner": "acme"}
}

// projectReader issues alice a token with her base scopes and scope
// (read:project or project), and returns it as ask's viewer.
func projectReader(f *fixture, scope string) string {
	f.t.Helper()
	scopes, err := json.Marshal(append(world.Scopes(world.Alice), scope))
	if err != nil {
		f.t.Fatal(err)
	}
	tok := "alice-" + strings.ReplaceAll(scope, ":", "-")
	f.append(fmt.Sprintf(`{"actor":"alice","type":"token_issued","payload":{"token":%q,"login":"alice","scopes":%s}}`, tok, scopes))
	return "token:" + tok
}

// A token that may read projects gets gh's query answered: no items, as
// nothing puts a pull request in a project (TestNoProjectCause).
func TestPullProjectItemsEmpty(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	empty := `{"repository":{"pullRequest":{"projectItems":{"totalCount":0,"nodes":[],"pageInfo":{"hasNextPage":false,"endCursor":null}}}}}`
	v := projectReader(f, "read:project")
	for _, viewer := range []string{v, projectReader(f, "project")} {
		for _, n := range []int{1, 3, 7} {
			f.askVars(viewer, ghProjectItems, ghProjectVars(n)).want(t, empty)
		}
	}
	f.ask(v, `{ `+api3+`{ projectItems(last: 5, includeArchived: false) { totalCount edges { cursor } nodes { type } pageInfo { hasNextPage hasPreviousPage startCursor endCursor } } } } }`).
		want(t, `{"repository":{"pullRequest":{"projectItems":{"totalCount":0,"edges":[],"nodes":[],"pageInfo":{"hasNextPage":false,"hasPreviousPage":false,"startCursor":null,"endCursor":null}}}}}`)
	// GitHub's answer named no scope for the count or the page's info, so a
	// token without read:project gets them (believed, cli/cli#12904).
	f.ask(world.Alice, `{ `+api3+`{ projectItems(first: 10) { totalCount pageInfo { hasNextPage endCursor } } } } }`).
		want(t, `{"repository":{"pullRequest":{"projectItems":{"totalCount":0,"pageInfo":{"hasNextPage":false,"endCursor":null}}}}}`)
}

// Without read:project, GitHub refused gh's query before it ran
// (cli/cli#12904, believed): no data, and INSUFFICIENT_SCOPES naming
// read:project at the item's id (column 218), the project's id and title
// (229, 232), and the single select value's optionId and name (322, 331).
// The last two are under a fragment narrowing a union, which the twin's
// check doesn't walk (TestInsufficientScopesSkipsAbstractFragments), so it
// gives the first three only: a known divergence. gh ignores the error and
// shows no projects either way.
func TestPullProjectItemsNeedReadProject(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	r := f.askVars(world.Alice, ghProjectItems, ghProjectVars(1))
	r.wantData(t, `null`)
	got := make([]string, 0, len(r.Errors))
	for _, e := range r.Errors {
		got = append(got, fmt.Sprint(e["type"], " ", e["locations"], " ", e["message"]))
	}
	have := "['gist', 'read:org', 'repo', 'user']"
	want := []string{
		"INSUFFICIENT_SCOPES [map[column:218 line:1]] " + scopeMessage("id", "['read:project']", have),
		"INSUFFICIENT_SCOPES [map[column:229 line:1]] " + scopeMessage("id", "['read:project']", have),
		"INSUFFICIENT_SCOPES [map[column:232 line:1]] " + scopeMessage("title", "['read:project']", have),
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("errors =\n%v\nwant\n%v", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// Items selected by fields GitHub's answer doesn't show it checks: not
	// implemented, as whether GitHub answers or refuses isn't known.
	for _, sel := range []string{`nodes { __typename }`, `edges { cursor }`, `nodes { status: fieldValueByName(name: "Status") { ... on ProjectV2ItemFieldSingleSelectValue { name } } }`} {
		f.ask(world.Alice, `{ `+api3+`{ projectItems(first: 10) { `+sel+` } } } }`).
			wantError(t, typeNotImplemented, `["repository","pullRequest","projectItems"]`,
				"not implemented: PullRequest.projectItems's items for a token without read:project (which item fields GitHub's scope check covers isn't known)")
	}
}

// The arguments are checked as every pull request connection's; a cursor
// with a page selected is not implemented (the twin issues none), and
// ignored without one; an App's token is not implemented.
func TestPullProjectItemsArguments(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	v := projectReader(f, "read:project")
	path := `["repository","pullRequest","projectItems"]`
	ask := func(viewer, args, sel string) reply {
		return f.ask(viewer, `{ `+api3+`{ projectItems`+args+` { `+sel+` } } } }`)
	}
	ask(v, ``, `nodes { type }`).wantError(t, typeMissingPaginationBounds, path,
		"You must provide a `first` or `last` value to properly paginate the `projectItems` connection.")
	ask(v, `(first: 101)`, `totalCount nodes { type }`).wantError(t, typeExcessivePagination, path,
		"Requesting 101 records on the `projectItems` connection exceeds the `first` limit of 100 records.")
	ask(v, `(last: -1)`, `nodes { type }`).wantError(t, typeInvalidPagination, path,
		"`last` on the `projectItems` connection cannot be less than zero.")
	if r := ask(v, `(first: 1, last: 1)`, `totalCount nodes { type }`); len(r.Errors) != 1 ||
		r.Errors[0]["message"] != "Passing both `first` and `last` to paginate the `projectItems` connection is not supported." {
		t.Errorf("first and last: %s", r.Raw)
	}
	ask(v, ``, `totalCount`).want(t, `{"repository":{"pullRequest":{"projectItems":{"totalCount":0}}}}`)
	ask(v, `(first: 0)`, `nodes { type }`).want(t, `{"repository":{"pullRequest":{"projectItems":{"nodes":[]}}}}`)
	for _, c := range []string{`after: "Y3Vyc29yOnYyOpHOAAAAAQ=="`, `before: "MQ"`} {
		ask(v, `(first: 10, `+c+`)`, `nodes { type }`).wantError(t, typeNotImplemented, path,
			"not implemented: PullRequest.projectItems(after, before) (the twin issues no project item cursor: no pull request is in a project)")
		ask(v, `(first: 10, `+c+`)`, `totalCount`).want(t, `{"repository":{"pullRequest":{"projectItems":{"totalCount":0}}}}`)
	}
	// An empty cursor is none.
	ask(v, `(first: 10, after: "")`, `nodes { type }`).want(t, `{"repository":{"pullRequest":{"projectItems":{"nodes":[]}}}}`)
	ask(world.AppBot, `(first: 10)`, `totalCount`).wantError(t, typeNotImplemented, path,
		"not implemented: PullRequest.projectItems for an App's installation token (the projects permission GitHub asks of an App isn't known)")
}

// The empty connection holds only while nothing in the model can put an
// issue or a pull request in a project, as TestNoAutoMergeCause guards
// autoMergeRequest. When a cause appears, this fails, and projectItems
// (resolver_pr_projects.go) must read the projection instead.
func TestNoProjectCause(t *testing.T) {
	t.Parallel()
	// The settings that show a Projects tab put nothing in a project.
	settings := map[string]bool{"HasProjects": true, "HasOrganizationProjects": true, "HasRepositoryProjects": true}
	payloads := orgdomain.New().Payloads()
	payloads = append(payloads, faultdomain.Domain{}.Payloads()...)
	payloads = append(payloads, consistdomain.Domain{}.Payloads()...)
	for _, p := range payloads {
		checkProjectFree(t, payload{typ: string(p.EventType()), fields: fieldNames(reflect.TypeOf(p), map[reflect.Type]bool{})}, settings)
	}
	for _, p := range prPayloads() {
		checkProjectFree(t, p, settings)
	}
	project := regexp.MustCompile(`(?i)project`)
	for line := range strings.SplitSeq(fieldsTxt, "\n") {
		if strings.HasPrefix(line, "Mutation.") && project.MatchString(line) {
			t.Errorf("fields.txt serves %s: make projectItems read the projection", line)
		}
	}
	ops, err := os.ReadFile("../rest/operations.txt")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(ops)) {
		if strings.HasPrefix(strings.TrimSpace(line), "projects/") {
			t.Errorf("operations.txt serves %s: make projectItems read the projection", strings.TrimSpace(line))
		}
	}
	// The writes that take projects refuse them, before anything is appended.
	f := newBase(t)
	repo := f.id(`{ repository(owner: "acme", name: "api") { id } }`, "repository", "id")
	issue := f.id(`{ repository(owner: "acme", name: "api") { issue(number: 14) { id } } }`, "repository", "issue", "id")
	for _, c := range []struct{ query, field string }{
		{fmt.Sprintf(`mutation { createIssue(input: {repositoryId: %q, title: "T", projectIds: ["x"]}) { issue { number } } }`, repo), "createIssue"},
		{fmt.Sprintf(`mutation { createIssue(input: {repositoryId: %q, title: "T", projectV2Ids: ["x"]}) { issue { number } } }`, repo), "createIssue"},
		{fmt.Sprintf(`mutation { updateIssue(input: {id: %q, projectIds: ["x"]}) { issue { number } } }`, issue), "updateIssue"},
		{fmt.Sprintf(`mutation { updatePullRequest(input: {pullRequestId: %q, projectIds: ["x"]}) { pullRequest { number } } }`, pullNodeID(t, f, "api", 3)), "updatePullRequest"},
	} {
		wantNI(t, f, world.Alice, c.query, c.field, "projects")
	}
}

func checkProjectFree(t *testing.T, p payload, allowed map[string]bool) {
	t.Helper()
	if strings.Contains(strings.ToLower(p.typ), "project") {
		t.Errorf("event %s: make projectItems read the projection (resolver_pr_projects.go)", p.typ)
	}
	for _, name := range p.fields {
		if strings.Contains(strings.ToLower(name), "project") && !allowed[name] {
			t.Errorf("event %s has %s: if it puts something in a project, make projectItems read the projection", p.typ, name)
		}
	}
}
