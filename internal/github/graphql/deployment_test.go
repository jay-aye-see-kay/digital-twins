package graphql

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
)

// deployer makes deployments on acme/api over GraphQL.
type deployer struct {
	t         *testing.T
	f         *fixture
	repo, ref string
}

func newDeployer(t *testing.T) deployer {
	t.Helper()
	f := newBase(t)
	r := f.ask("alice", `{ repository(owner: "acme", name: "api") { id ref(qualifiedName: "main") { id } } }`)
	repo := obj(obj(r.Data)["repository"])
	return deployer{t: t, f: f, repo: str(repo["id"]), ref: str(obj(repo["ref"])["id"])}
}

// deploy makes a deployment of main as login, with more input, and is its ID.
func (d deployer) deploy(login, more string) string {
	d.t.Helper()
	r := d.f.ask(login, fmt.Sprintf(`mutation { createDeployment(input: {repositoryId: %q, refId: %q %s}) { autoMerged deployment { id } } }`, d.repo, d.ref, more))
	if len(r.Errors) != 0 {
		d.t.Fatalf("createDeployment: %s", r.Raw)
	}
	made := obj(obj(r.Data)["createDeployment"])
	if made["autoMerged"] != false {
		d.t.Errorf("autoMerged %v", made["autoMerged"])
	}
	return str(obj(made["deployment"])["id"])
}

// status posts a status on a deployment as login, and is the deployment's state after it.
func (d deployer) status(login, id, input string) string {
	d.t.Helper()
	r := d.f.ask(login, fmt.Sprintf(`mutation { createDeploymentStatus(input: {deploymentId: %q, %s}) { deploymentStatus { id deployment { state } } } }`, id, input))
	if len(r.Errors) != 0 {
		d.t.Fatalf("createDeploymentStatus: %s", r.Raw)
	}
	return str(obj(obj(obj(obj(r.Data)["createDeploymentStatus"])["deploymentStatus"])["deployment"])["state"])
}

func (d deployer) state(id string) string {
	d.t.Helper()
	r := d.f.ask("dana", fmt.Sprintf(`{ node(id: %q) { ... on Deployment { state } } }`, id))
	return str(obj(obj(r.Data)["node"])["state"])
}

// TestDeployments: deployments made, reported on and read over GraphQL (card
// 370): every field of one and of its statuses, the repository's and the
// commit's connections, and a deployment and a status by node ID.
func TestDeployments(t *testing.T) { //nolint:funlen // one world of deployments, read part by part
	t.Parallel()
	d := newDeployer(t)
	first := d.deploy("bob", `environment: "staging"`)
	if got := d.status("bob", first, `state: SUCCESS`); got != "ACTIVE" {
		t.Errorf("a successful deployment is %s", got)
	}
	second := d.deploy("alice", `environment: "staging", task: "deploy:migrations", description: "Release 7", payload: "{\"release\": 7}"`)
	d.status("alice", second, `state: IN_PROGRESS, logUrl: "https://deploy.acme.test/runs/2", description: "Deploying"`)
	d.status("alice", second, `state: SUCCESS, environmentUrl: "https://staging.acme.test", environment: "staging-eu"`)
	if d.state(first) != "ACTIVE" {
		t.Errorf("a deployment to another environment made the first %s", d.state(first))
	}
	third := d.deploy("alice", `environment: "staging"`)
	d.status("alice", third, `state: SUCCESS`)
	if d.state(first) != "INACTIVE" || d.state(second) != "ACTIVE" {
		t.Errorf("after a later success: %s %s", d.state(first), d.state(second))
	}

	r := d.f.ask("dana", fmt.Sprintf(`{ node(id: %q) { ... on Deployment {
		id databaseId commitOid commit { oid } createdAt updatedAt creator { login } description environment latestEnvironment originalEnvironment
		payload task state ref { name prefix } repository { nameWithOwner }
		latestStatus { state environment environmentUrl logUrl description }
		statuses(first: 5) { totalCount nodes { id state description environment environmentUrl logUrl createdAt updatedAt creator { login } deployment { id } } }
	} } }`, second))
	if len(r.Errors) != 0 {
		t.Fatalf("errors: %s", r.Raw)
	}
	dep := obj(obj(r.Data)["node"])
	for key, want := range map[string]any{
		"id": second, "description": "Release 7", "environment": "staging-eu", "latestEnvironment": "staging-eu", "originalEnvironment": "staging",
		"payload": `{"release":7}`, "task": "deploy:migrations", "state": "ACTIVE",
	} {
		if dep[key] != want {
			t.Errorf("the deployment's %s is %v, want %v", key, dep[key], want)
		}
	}
	if !strings.HasPrefix(second, "DE_") || num(dep["databaseId"]) == 0 || str(obj(dep["commit"])["oid"]) != str(dep["commitOid"]) || len(str(dep["commitOid"])) != 40 ||
		str(obj(dep["creator"])["login"]) != "alice" || dep["createdAt"] == dep["updatedAt"] ||
		jsonString(t, dep["ref"]) != `{"name":"main","prefix":"refs/heads/"}` || str(obj(dep["repository"])["nameWithOwner"]) != "acme/api" {
		t.Errorf("the deployment: %v", dep)
	}
	if got := jsonString(t, dep["latestStatus"]); got != `{"description":"","environment":"staging-eu","environmentUrl":"https://staging.acme.test","logUrl":null,"state":"SUCCESS"}` {
		t.Errorf("latestStatus %s", got)
	}
	statuses := arr(obj(dep["statuses"])["nodes"])
	if len(statuses) != 2 || num(obj(dep["statuses"])["totalCount"]) != 2 {
		t.Fatalf("statuses %v", dep["statuses"])
	}
	started := obj(statuses[0])
	if started["state"] != "IN_PROGRESS" || started["logUrl"] != "https://deploy.acme.test/runs/2" || started["environmentUrl"] != nil || started["environment"] != "staging" ||
		started["description"] != "Deploying" || started["createdAt"] != started["updatedAt"] || !strings.HasPrefix(str(started["id"]), "DES_") ||
		str(obj(started["creator"])["login"]) != "alice" || str(obj(started["deployment"])["id"]) != second {
		t.Errorf("the first status: %v", started)
	}
	d.f.ask("dana", fmt.Sprintf(`{ node(id: %q) { ... on DeploymentStatus { state deployment { id } } } }`, str(started["id"]))).
		want(t, fmt.Sprintf(`{"node":{"state":"IN_PROGRESS","deployment":{"id":%q}}}`, second))

	// The repository's, oldest first unless asked, by environment, and paged; and the commit's.
	list := func(args string) string {
		t.Helper()
		r := d.f.ask("dana", `{ repository(owner: "acme", name: "api") { deployments(`+args+`) { totalCount pageInfo { hasNextPage } nodes { id } } } }`)
		if len(r.Errors) != 0 {
			t.Fatalf("%s: %s", args, r.Raw)
		}
		conn := obj(obj(obj(r.Data)["repository"])["deployments"])
		nodes := arr(conn["nodes"])
		got := make([]string, 0, len(nodes)+1)
		got = append(got, fmt.Sprint(conn["totalCount"], obj(conn["pageInfo"])["hasNextPage"]))
		for _, n := range nodes {
			got = append(got, map[string]string{first: "first", second: "second", third: "third"}[str(obj(n)["id"])])
		}
		return strings.Join(got, " ")
	}
	for args, want := range map[string]string{
		`first: 10`: "3 false first second third",
		`first: 2, orderBy: {field: CREATED_AT, direction: DESC}`: "3 true third second",
		`first: 10, environments: ["staging-eu", "nowhere"]`:      "1 false second",
		`last: 1`: "3 false third",
	} {
		if got := list(args); got != want {
			t.Errorf("deployments(%s): %q, want %q", args, got, want)
		}
	}
	d.f.ask("dana", `{ repository(owner: "acme", name: "api") { ref(qualifiedName: "main") { target { ... on Commit { deployments(first: 1) { totalCount } } } }
		other: ref(qualifiedName: "rework-config") { target { ... on Commit { deployments(first: 1) { totalCount } } } } } }`).
		want(t, `{"repository":{"ref":{"target":{"deployments":{"totalCount":3}}},"other":{"target":{"deployments":{"totalCount":0}}}}}`)

	// One that nobody reports on is pending, and abandoned half an hour on.
	left := d.deploy("alice", `environment: "qa"`)
	if d.state(left) != "PENDING" {
		t.Errorf("a new deployment is %s", d.state(left))
	}
	if _, err := d.f.tw.AdvanceClock(30 * time.Minute); err != nil {
		t.Fatal(err)
	}
	if d.state(left) != "ABANDONED" || d.state(third) != "ACTIVE" {
		t.Errorf("half an hour on: %s %s", d.state(left), d.state(third))
	}
	// An inactive deployment to a transient environment is destroyed (made over REST's event: the mutation has no transient).
	d.f.append(eventlog.By("alice", prdomain.DeploymentCreated{Repo: "acme/api", Ref: "main", SHA: str(dep["commitOid"]), Task: "deploy", Environment: "review", TransientEnvironment: true, RequiredContexts: []string{}}))
	all := arr(obj(obj(obj(d.f.ask("dana", `{ repository(owner: "acme", name: "api") { deployments(last: 1) { nodes { id ref { name } } } } }`).Data)["repository"])["deployments"])["nodes"])
	review := str(obj(all[0])["id"])
	if got := d.status("bob", review, `state: INACTIVE`); got != "DESTROYED" {
		t.Errorf("an inactive transient deployment is %s", got)
	}
}

// TestDeploymentMutationRefusals: what the deployment mutations refuse (card
// 370), each appending nothing.
func TestDeploymentMutationRefusals(t *testing.T) {
	t.Parallel()
	d := newDeployer(t)
	active := d.deploy("alice", `environment: "staging"`)
	d.status("alice", active, `state: SUCCESS`)
	other := d.deploy("alice", `environment: "staging"`)
	d.status("alice", other, `state: SUCCESS, autoInactive: false`)
	r := d.f.ask("alice", `{ repository(owner: "acme", name: "api") { old: ref(qualifiedName: "rework-config") { id } } }`)
	behind := str(obj(obj(obj(r.Data)["repository"])["old"])["id"])
	create := func(input string) string {
		return fmt.Sprintf(`mutation { createDeployment(input: {repositoryId: %q, %s}) { deployment { id } } }`, d.repo, input)
	}
	status := func(id, input string) string {
		return fmt.Sprintf(`mutation { createDeploymentStatus(input: {deploymentId: %q, %s}) { deploymentStatus { id } } }`, id, input)
	}
	remove := func(id string) string {
		return fmt.Sprintf(`mutation { deleteDeployment(input: {id: %q}) { clientMutationId } }`, id)
	}
	cases := []struct {
		name, login, query, typ, path, message string
	}{
		{"a reader deploys", "dana", create(fmt.Sprintf(`refId: %q`, d.ref)), "FORBIDDEN", `["createDeployment"]`, "dana does not have the correct permissions to execute `CreateDeployment`"},
		{"a ref that isn't one", "alice", create(`refId: "REF_nope"`), "NOT_FOUND", `["createDeployment"]`, "Could not resolve to a node with the global id of 'REF_nope'"},
		{"a branch behind main, to be merged", "alice", create(fmt.Sprintf(`refId: %q, requiredContexts: []`, behind)), "NOT_IMPLEMENTED", `["createDeployment"]`, ""},
		{"contexts that failed", "alice", create(fmt.Sprintf(`refId: %q, autoMerge: false`, behind)), "NOT_IMPLEMENTED", `["createDeployment"]`, ""},
		{"a payload that is no object", "alice", create(fmt.Sprintf(`refId: %q, payload: "[1]"`, d.ref)), "NOT_IMPLEMENTED", `["createDeployment"]`, ""},
		{"a reader reports", "dana", status(active, `state: FAILURE`), "FORBIDDEN", `["createDeploymentStatus"]`, "dana does not have the correct permissions to execute `CreateDeploymentStatus`"},
		{"waiting", "alice", status(active, `state: WAITING`), "NOT_IMPLEMENTED", `["createDeploymentStatus"]`, ""},
		{"no such deployment", "alice", status("DE_nope", `state: FAILURE`), "NOT_FOUND", `["createDeploymentStatus"]`, "Could not resolve to a node with the global id of 'DE_nope'"},
		{"a reader deletes", "dana", remove(active), "FORBIDDEN", `["deleteDeployment"]`, "dana does not have the correct permissions to execute `DeleteDeployment`"},
		{"an active one deleted", "alice", remove(active), "UNPROCESSABLE", `["deleteDeployment"]`, msgDeploymentActive},
	}
	for _, c := range cases {
		var r reply
		twintest.WantNothingAppended(t, d.f.tw, func() { r = d.f.ask(c.login, c.query) })
		if len(r.Errors) != 1 || str(r.Errors[0]["type"]) != c.typ || jsonString(t, r.Errors[0]["path"]) != c.path || c.message != "" && r.Errors[0]["message"] != c.message {
			t.Errorf("%s: %s", c.name, r.Raw)
		}
	}
	// Once it isn't active it goes, and its node with it.
	d.status("alice", active, `state: FAILURE`)
	d.f.ask("alice", remove(active)).want(t, `{"deleteDeployment":{"clientMutationId":null}}`)
	d.f.ask("alice", fmt.Sprintf(`{ node(id: %q) { id } }`, active)).wantError(t, "NOT_FOUND", `["node"]`, "Could not resolve to a node with the global id of '"+active+"'.")
}
