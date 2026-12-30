package graphql

import (
	"fmt"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// makeAPIPrivate makes acme/api private, on a plan where its rules hold still.
func (f *fixture) makeAPIPrivate() {
	f.t.Helper()
	f.append(eventlog.By("twin", orgdomain.OrgPlanSet{Org: "acme", Name: "team", Space: 976562499, PrivateRepos: 999999, Seats: 10}),
		eventlog.By("owen", orgdomain.RepoVisibilityChanged{Repo: "acme/api", Visibility: orgdomain.Private}))
}

// TestAppsReadPublicRepositories: an installation token with no permission but metadata
// reads of a public repository what REST's pages let anyone read, by a field and by node(id:),
// and is refused the same once it is private; what administers, and a team, it is refused in
// both. That GraphQL follows REST here is believed.
// https://docs.github.com/en/rest/checks/runs#list-check-runs-for-a-git-reference
func TestAppsReadPublicRepositories(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	_, in := f.readerApp()
	f.append(eventlog.By("twin", orgdomain.TokenIssued{Token: "bare", Login: world.AppBot, Installation: in.ID, Permissions: map[string]string{"metadata": "read"}}))
	f.append(eventlog.By("twin", orgdomain.TokenIssued{Token: "owen-all", Login: "owen", Scopes: []string{"repo", "read:org"}}))
	head := shaOf(f, "head")
	checkRun(f, "acme/api", head, "build", `,"conclusion":"success"`)
	repository := func(selection string) string {
		return `{ repository(owner: "acme", name: "api") { ` + selection + ` } }`
	}
	id := func(selection string, path ...any) string {
		return str(lookup(f.ask("token:owen-all", repository(selection)).Data, append([]any{"repository"}, path...)...))
	}
	node := func(id string) string { return fmt.Sprintf(`{ node(id: %q) { id } }`, id) }
	commit := fmt.Sprintf(`object(oid: %q) { ... on Commit { `, head)
	shown := map[string]string{
		"issues":            repository(`issues(first: 5) { totalCount nodes { title } }`),
		"an issue":          repository(`issue(number: 13) { title comments(first: 5) { nodes { body } } }`),
		"labels":            repository(`labels(first: 5) { nodes { name } }`),
		"milestones":        repository(`milestones(first: 5) { totalCount }`),
		"assignable users":  repository(`assignableUsers(first: 1) { totalCount }`),
		"pull requests":     repository(`pullRequests(first: 5) { nodes { title reviews(first: 5) { nodes { body state } } files(first: 1) { nodes { path } } } }`),
		"a rollup":          repository(`pullRequest(number: 3) { statusCheckRollup { contexts(first: 5) { totalCount } } }`),
		"statuses":          repository(commit + `status { contexts { context } combinedContexts(first: 5) { totalCount } } } }`),
		"check suites":      repository(commit + `checkSuites(first: 5) { nodes { checkRuns(first: 5) { nodes { name } } } } } }`),
		"an issue by ID":    node(id(`issue(number: 13) { id }`, "issue", "id")),
		"a comment by ID":   node(id(`issue(number: 13) { comments(first: 1) { nodes { id } } }`, "issue", "comments", "nodes", 0, "id")),
		"a pull by ID":      node(id(`pullRequest(number: 1) { id }`, "pullRequest", "id")),
		"a status by ID":    node(id(commit+`status { id } } }`, "object", "status", "id")),
		"a check run by ID": node(id(commit+`checkSuites(first: 1) { nodes { checkRuns(first: 1) { nodes { id } } } } } }`, "object", "checkSuites", "nodes", 0, "checkRuns", "nodes", 0, "id")),
		"a rollup by ID":    node(id(commit+`statusCheckRollup { id } } }`, "object", "statusCheckRollup", "id")),
	}
	refused := map[string]string{
		"rules": repository(`branchProtectionRules(first: 1) { totalCount }`),
		"teams": `{ organization(login: "acme") { teams(first: 1) { totalCount } } }`,
	}
	for name, q := range shown {
		if r := f.ask("token:bare", q); len(r.Errors) != 0 {
			t.Errorf("%s of a public repository: %s", name, r.Raw)
		} else if want := f.ask("token:owen-all", q); r.Raw != want.Raw && name != "assignable users" { // by who may see whom
			t.Errorf("%s of a public repository: %s\nits owner reads %s", name, r.Raw, want.Raw)
		}
	}
	for name, q := range refused {
		if r := f.ask("token:bare", q); len(r.Errors) == 0 || r.Errors[0]["type"] != "FORBIDDEN" {
			t.Errorf("%s: %s", name, r.Raw)
		}
	}
	f.makeAPIPrivate()
	for name, q := range shown {
		if r := f.ask("token:bare", q); len(r.Errors) == 0 || r.Errors[0]["type"] != "FORBIDDEN" && name != "a comment by ID" { // which isn't found
			t.Errorf("%s of a private repository: %s", name, r.Raw)
		}
	}
}
