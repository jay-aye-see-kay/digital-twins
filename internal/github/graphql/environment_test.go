package graphql

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// TestEnvironments: environments made, changed, read and deleted over GraphQL
// (card 375): one a deployment made, one an administrator makes and protects,
// the repository's list, a node by its ID and the latest completed deployment.
func TestEnvironments(t *testing.T) {
	t.Parallel()
	d := newDeployer(t)
	first := d.deploy("alice", `environment: "staging"`)
	d.status("alice", first, `state: FAILURE`)
	d.deploy("alice", `environment: "staging"`)
	made := d.f.ask("owen", fmt.Sprintf(`mutation { createEnvironment(input: {repositoryId: %q, name: "QA"}) { environment { id databaseId name protectionRules(first: 5) { totalCount } } } }`, d.repo))
	if len(made.Errors) != 0 {
		t.Fatalf("createEnvironment: %s", made.Raw)
	}
	qa := obj(obj(obj(made.Data)["createEnvironment"])["environment"])
	if qa["name"] != "QA" || !strings.HasPrefix(str(qa["id"]), "EN_") || num(obj(qa["protectionRules"])["totalCount"]) != 0 {
		t.Errorf("made: %v", qa)
	}
	// Made again, by another case of its name, it is the one there is.
	var again reply
	twintest.WantNoWrite(t, d.f.tw, func() {
		again = d.f.ask("owen", fmt.Sprintf(`mutation { createEnvironment(input: {repositoryId: %q, name: "qa"}) { environment { id name } } }`, d.repo))
	})
	again.want(t, fmt.Sprintf(`{"createEnvironment":{"environment":{"id":%q,"name":"QA"}}}`, str(qa["id"])))

	ids := d.f.ask("owen", `{ user(login: "alice") { id } organization(login: "acme") { team(slug: "engineering") { id } } }`)
	alice, team := str(obj(obj(ids.Data)["user"])["id"]), str(obj(obj(obj(ids.Data)["organization"])["team"])["id"])
	const rules = `protectionRules(first: 5) { totalCount nodes { databaseId type preventSelfReview reviewers(first: 5) { totalCount nodes { ... on User { login } ... on Team { slug } } } } }`
	r := d.f.ask("owen", fmt.Sprintf(`mutation { updateEnvironment(input: {environmentId: %q, waitTimer: 15, preventSelfReview: true, reviewers: [%q, %q]}) { environment { name %s } } }`, str(qa["id"]), alice, team, rules))
	if len(r.Errors) != 0 {
		t.Fatalf("updateEnvironment: %s", r.Raw)
	}
	got := arr(obj(obj(obj(obj(r.Data)["updateEnvironment"])["environment"])["protectionRules"])["nodes"])
	if len(got) != 2 {
		t.Fatalf("rules: %s", r.Raw)
	}
	wait, reviewed := obj(got[0]), obj(got[1])
	if wait["type"] != "WAIT_TIMER" || wait["preventSelfReview"] != nil || num(obj(wait["reviewers"])["totalCount"]) != 0 || num(wait["databaseId"]) == 0 {
		t.Errorf("the wait timer: %v", wait)
	}
	if reviewed["type"] != "REQUIRED_REVIEWERS" || reviewed["preventSelfReview"] != true || jsonString(t, obj(reviewed["reviewers"])["nodes"]) != `[{"login":"alice"},{"slug":"engineering"}]` {
		t.Errorf("the reviewers: %v", reviewed)
	}
	// A change of one thing keeps the others.
	d.f.ask("owen", fmt.Sprintf(`mutation { updateEnvironment(input: {environmentId: %q, waitTimer: 0}) { environment { protectionRules(first: 5) { nodes { type } } } } }`, str(qa["id"]))).
		want(t, `{"updateEnvironment":{"environment":{"protectionRules":{"nodes":[{"type":"REQUIRED_REVIEWERS"}]}}}}`)

	// The repository's, by name, those asked for, and one by its name in any case; the latest that completed.
	d.f.ask("dana", `{ repository(owner: "acme", name: "api") {
		environments(first: 5) { totalCount nodes { name } }
		last: environments(first: 1, orderBy: {field: NAME, direction: DESC}) { nodes { name } pageInfo { hasNextPage } }
		named: environments(first: 5, names: ["qa", "nowhere"]) { nodes { name } }
		environment(name: "STAGING") { name latestCompletedDeployment { id state } }
		none: environment(name: "nowhere") { name } } }`).
		want(t, fmt.Sprintf(`{"repository":{"environments":{"totalCount":2,"nodes":[{"name":"QA"},{"name":"staging"}]},"last":{"nodes":[{"name":"staging"}],"pageInfo":{"hasNextPage":true}},
			"named":{"nodes":[{"name":"QA"}]},"environment":{"name":"staging","latestCompletedDeployment":{"id":%q,"state":"FAILURE"}},"none":null}}`, first))
	d.f.ask("dana", fmt.Sprintf(`{ node(id: %q) { ... on Environment { name } } }`, str(qa["id"]))).want(t, `{"node":{"name":"QA"}}`)

	cases := []struct{ name, login, query, typ string }{
		{"a writer makes one", "alice", fmt.Sprintf(`mutation { createEnvironment(input: {repositoryId: %q, name: "x"}) { clientMutationId } }`, d.repo), "FORBIDDEN"},
		{"a writer deletes one", "alice", fmt.Sprintf(`mutation { deleteEnvironment(input: {id: %q}) { clientMutationId } }`, str(qa["id"])), "FORBIDDEN"},
		{"a wait of more than 30 days", "owen", fmt.Sprintf(`mutation { updateEnvironment(input: {environmentId: %q, waitTimer: 43201}) { clientMutationId } }`, str(qa["id"])), "NOT_IMPLEMENTED"},
		{"a reviewer that is no user", "owen", fmt.Sprintf(`mutation { updateEnvironment(input: {environmentId: %q, reviewers: [%q]}) { clientMutationId } }`, str(qa["id"]), d.repo), "NOT_FOUND"},
		{"pinned ones", "dana", `{ repository(owner: "acme", name: "api") { environments(first: 1, pinnedEnvironmentFilter: ONLY) { totalCount } } }`, "NOT_IMPLEMENTED"},
		{"whether one is pinned", "dana", `{ repository(owner: "acme", name: "api") { environment(name: "qa") { isPinned } } }`, "NOT_IMPLEMENTED"},
	}
	for _, c := range cases {
		var r reply
		twintest.WantNoWrite(t, d.f.tw, func() { r = d.f.ask(c.login, c.query) })
		if len(r.Errors) != 1 || str(r.Errors[0]["type"]) != c.typ {
			t.Errorf("%s: %s", c.name, r.Raw)
		}
	}
	d.f.ask("owen", fmt.Sprintf(`mutation { deleteEnvironment(input: {id: %q}) { clientMutationId } }`, str(qa["id"]))).want(t, `{"deleteEnvironment":{"clientMutationId":null}}`)
	d.f.ask("dana", `{ repository(owner: "acme", name: "api") { environment(name: "qa") { name } } }`).want(t, `{"repository":{"environment":null}}`)
}

// TestAnAppDeploys: an App's token does each deployment and environment mutation where it reaches,
// and is FORBIDDEN on a public repository that it was narrowed away from.
func TestAnAppDeploys(t *testing.T) {
	t.Parallel()
	d := newDeployer(t)
	may := map[string]string{"administration": "write", "deployments": "write", "metadata": "read"}
	d.f.tell(write.By("owen", orgdomain.AppRegistered{Slug: "shipper", Name: "Shipper", Owner: "acme", URL: "https://example.test", Permissions: may}),
		write.By("owen", orgdomain.AppInstalled{App: "shipper", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: may}))
	in := d.f.installationOn("shipper")
	d.f.tell(write.By("twin", orgdomain.TokenIssued{Token: "ships-api", Login: "shipper[bot]", Installation: in, Repositories: []string{"api"}}),
		write.By("twin", orgdomain.TokenIssued{Token: "ships-ops", Login: "shipper[bot]", Installation: in, Repositories: []string{"ops"}}))
	made := func(field, input, what string) string {
		wantRefused(t, d.f, "token:ships-ops", field, input, typeForbidden, "Resource not accessible by integration")
		return str(obj(mutate(d.f, "token:ships-api", field, input, what+" { id }")[what])["id"])
	}
	qa := made("createEnvironment", fmt.Sprintf(`repositoryId: %q, name: "QA"`, d.repo), "environment")
	made("updateEnvironment", fmt.Sprintf(`environmentId: %q, waitTimer: 15`, qa), "environment")
	shipped := made("createDeployment", fmt.Sprintf(`repositoryId: %q, refId: %q`, d.repo, d.ref), "deployment")
	made("createDeploymentStatus", fmt.Sprintf(`deploymentId: %q, state: SUCCESS`, shipped), "deploymentStatus")
	for field, id := range map[string]string{"deleteEnvironment": qa, "deleteDeployment": shipped} {
		wantRefused(t, d.f, "token:ships-ops", field, fmt.Sprintf(`id: %q`, id), typeForbidden, "Resource not accessible by integration")
		mutate(d.f, "token:ships-api", field, fmt.Sprintf(`id: %q`, id), "clientMutationId")
	}
}
