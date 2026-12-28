package agreement

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Deployments and their statuses (card 370): REST's deployment against
// GraphQL's Deployment, one by its ID, a repository's and a commit's lists,
// and a deployment's statuses, each also by its ID.

// payloadText reads REST's payload, an object or a string, as GraphQL's
// JSON text.
func payloadText(v any, present bool) (any, bool) {
	if s, ok := v.(string); ok || !present {
		return s, present
	}
	text, err := json.Marshal(v)
	if err != nil {
		return v, present
	}
	return string(text), true
}

// lastID reads the ID that ends an API URL.
func lastID(v any, present bool) (any, bool) {
	s, _ := v.(string)
	n, err := strconv.ParseFloat(s[strings.LastIndexByte(s, '/')+1:], 64)
	if err != nil {
		return v, present
	}
	return n, present
}

var deploymentCols = []column{
	{name: "id", rest: "id", gql: "databaseId"},
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "sha", rest: "sha", gql: "commitOid"},
	{name: "commit", rest: "sha", gql: "commit.oid"},
	{name: "ref", rest: "ref", gql: "ref.name"},
	{name: "task", rest: "task", gql: "task"},
	{name: "payload", rest: "payload", gql: "payload", restMap: payloadText},
	{name: "original_environment", rest: "original_environment", gql: "originalEnvironment"},
	{name: "environment", rest: "environment", gql: "environment"},
	{name: "latest_environment", rest: "environment", gql: "latestEnvironment"},
	{name: "description", rest: "description", gql: "description"},
	{name: "creator", rest: "creator.login", gql: "creator.login"},
	{name: "created_at", rest: "created_at", gql: "createdAt"},
	{name: "updated_at", rest: "updated_at", gql: "updatedAt"},
	{name: "repository", rest: "repository_url", gql: "repository.nameWithOwner", restMap: repoOfURL},
}

var deploymentOnlyREST = []reasoned{
	{"url", "an API URL"},
	{"statuses_url", "an API URL"},
	{"transient_environment", "GraphQL's Deployment doesn't say: its state reads DESTROYED for an inactive one"},
	{"production_environment", "GraphQL's Deployment doesn't say"},
}

var deploymentStatusCols = []column{
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "state", rest: "state", gql: "state", restMap: upper},
	{name: "description", rest: "description", gql: "description"},
	{name: "environment", rest: "environment", gql: "environment"},
	{name: "environment_url", rest: "environment_url", gql: "environmentUrl", restMap: emptyIsNull},
	{name: "log_url", rest: "log_url", gql: "logUrl", restMap: emptyIsNull},
	{name: "creator", rest: "creator.login", gql: "creator.login"},
	{name: "created_at", rest: "created_at", gql: "createdAt"},
	{name: "updated_at", rest: "updated_at", gql: "updatedAt"},
	{name: "deployment", rest: "deployment_url", gql: "deployment.databaseId", restMap: lastID},
}

var deploymentStatusOnlyREST = []reasoned{
	{"id", "a status's database ID: GraphQL's DeploymentStatus has none"},
	{"url", "an API URL"},
	{"repository_url", "an API URL"},
	{"target_url", "log_url's older name: GraphQL has logUrl alone"},
}

// deployedBySHA: a deployment made by a SHA has that as its ref over REST,
// and no Ref over GraphQL ("if the deployment was created by ref"; believed).
var deployedBySHA = difference{
	reason: "A deployment made by a SHA, or by a ref since deleted, has what it was made by as REST's ref, where GraphQL's Deployment.ref, a Ref, is null.",
	reconcile: func(_ situation, rest, gql *result) bool {
		return eachRow(rest, gql, func(r, g fact) bool {
			if g["ref"] != nil || r["ref"] == nil {
				return false
			}
			g["ref"] = r["ref"]
			return true
		})
	},
}

// deploymentsUnseen: an installation without the deployments permission,
// asked of a repository it can't see.
var deploymentsUnseen = difference{
	reason: "REST checks the installation's permission before it looks the repository up; GraphQL never reaches the deployments of a repository it doesn't find.",
	reconcile: func(x situation, rest, gql *result) bool {
		if !isBot(x.viewer) || rest.outcome != forbidden || gql.outcome != notFound {
			return false
		}
		gql.outcome = forbidden
		return true
	},
}

func deployments(c cast) []string        { return c.deployments }
func deploymentStatuses(c cast) []string { return c.deploymentStatuses }

// deploymentWant is a deployment read's outcome by what the viewer sees of
// its repository: an App without deployments read is refused, but in a
// public repository, and a repository that is seen may lack the ID, as its
// owner finds: a deployment may have been deleted.
func deploymentWant(c *client, v world.Viewer, subject string) outcome {
	c.t.Helper()
	base, id, _ := strings.Cut(subject, "#")
	repo, _, _ := strings.Cut(base, "@")
	if isBot(v) && restOutcome(c.t, c.get(viewerNamed(""), "/repos/"+repo)) != answered {
		return forbidden
	}
	got := restOutcome(c.t, c.get(v, "/repos/"+repo))
	if got == answered && (strings.HasPrefix(id, missingCheckID) || restOutcome(c.t, c.get(viewerNamed(world.Owner), deploymentPath(subject))) == notFound) {
		return notFound
	}
	return got
}

func deploymentPath(subject string) string {
	repo, id, _ := strings.Cut(subject, "#")
	deployment, status, isStatus := strings.Cut(id, "/")
	p := "/repos/" + repo + "/deployments/" + deployment
	if isStatus {
		p += "/statuses/" + status
	}
	return p
}

var deploymentVariants = []variant{
	{name: "all"},
	{name: "staging", rest: "environment=staging", gql: `environments: ["staging"]`},
}

// newestFirst asks GraphQL for REST's order.
const newestFirst = "orderBy: {field: CREATED_AT, direction: DESC}"

func gqlDeployments(c *client, v world.Viewer, q checkQuery, vr variant) result {
	c.t.Helper()
	args := newestFirst
	if vr.gql != "" {
		args += ", " + vr.gql
	}
	return gqlCheckList(c, v, q, "deployments", args, deploymentCols)
}

func deploymentEntities() []entity {
	return slices.Concat(deploymentListEntities(), deploymentStatusEntities())
}

// deploymentListEntities compare a deployment by its ID and in each list.
func deploymentListEntities() []entity {
	return []entity{
		{
			name: "deployment", shard: shardChecks, ops: []string{"repos/get-deployment"},
			nodeType: "Deployment", columns: deploymentCols, restOnly: deploymentOnlyREST, subjects: deployments, restWant: deploymentWant,
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				return restOne(c, v, deploymentPath(s), deploymentCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				return gqlCheckDetail(c, v, s, ids.Deployment, "Deployment", deploymentCols)
			},
			differences: []difference{deployedBySHA},
		},
		{
			name: "deployments", shard: shardChecks, ops: []string{"repos/list-deployments"},
			nodeType: "Deployment", columns: deploymentCols, restOnly: deploymentOnlyREST,
			gqlCovers: append([]string{"Repository.deployments"}, checkConnectionCovers("Deployment")...),
			subjects:  func(c cast) []string { return c.repos }, variants: deploymentVariants,
			rest: func(c *client, v world.Viewer, s string, vr variant) result {
				return restMany(c, v, "/repos/"+s+"/deployments?"+vr.rest, deploymentCols)
			},
			graphql: func(c *client, v world.Viewer, s string, vr variant) result {
				return gqlDeployments(c, v, checkQuery{query: "{ " + gqlRepoRoot(s) + " { %s } }", path: []string{"repository"}}, vr)
			},
			differences: []difference{deployedBySHA, deploymentsUnseen},
		},
		{
			name: "commit deployments", shard: shardChecks, ops: []string{"repos/list-deployments"},
			nodeType: "Deployment", columns: deploymentCols, restOnly: deploymentOnlyREST,
			gqlCovers: []string{"Commit.deployments"},
			subjects:  gitSubjects("main", "rework-routes", "no-such-branch"),
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				repo, rev, _ := strings.Cut(s, "@")
				sha, failed := restRev(c, v, repo, rev)
				if failed != nil {
					return *failed
				}
				return restMany(c, v, "/repos/"+repo+"/deployments?sha="+sha, deploymentCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				return gqlDeployments(c, v, checkCommitQuery(s, ""), variant{})
			},
			differences: []difference{deployedBySHA},
		},
	}
}

// deploymentStatusEntities compare a deployment's statuses, and each by its ID.
func deploymentStatusEntities() []entity {
	return []entity{
		{
			name: "deployment statuses", shard: shardChecks, ops: []string{"repos/list-deployment-statuses"},
			nodeType: "DeploymentStatus", columns: deploymentStatusCols, restOnly: deploymentStatusOnlyREST,
			gqlCovers: append([]string{"Deployment.statuses"}, checkConnectionCovers("DeploymentStatus")...),
			subjects:  deployments, restWant: deploymentWant,
			// REST lists them newest first, and GraphQL's connection, which takes no order, oldest first.
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				out := restMany(c, v, deploymentPath(s)+"/statuses", deploymentStatusCols)
				slices.Reverse(out.rows)
				return out
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				return gqlCheckList(c, v, checkNodeQuery(c, s, ids.Deployment, "Deployment"), "statuses", "", deploymentStatusCols)
			},
		},
		{
			name: "deployment status", shard: shardChecks, ops: []string{"repos/get-deployment-status"},
			nodeType: "DeploymentStatus", columns: deploymentStatusCols, restOnly: deploymentStatusOnlyREST,
			subjects: deploymentStatuses, restWant: deploymentWant,
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				return restOne(c, v, deploymentPath(s), deploymentStatusCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				repo, id, _ := strings.Cut(s, "#")
				_, status, _ := strings.Cut(id, "/")
				return gqlCheckDetail(c, v, repo+"#"+status, ids.DeploymentStatus, "DeploymentStatus", deploymentStatusCols)
			},
		},
	}
}

// tellDeployments deploys in the checks shard, over REST as acme's owner:
// acme/api's main to staging twice, the second success making the first
// inactive; to production, with a payload and a description, in progress;
// rework-routes by its SHA to a transient review environment that nobody
// reports on; and the private acme/ops, queued.
func tellDeployments(en *env) {
	en.t.Helper()
	c := en.client(en.t, "", 100)
	owner := viewerNamed(world.Owner)
	send := func(path, body string) string {
		en.t.Helper()
		r := c.send(http.MethodPost, path, owner.Token, "", body)
		if r.status != http.StatusCreated {
			en.t.Fatalf("deployments fixture: POST %s: %d %s", path, r.status, trim(r.raw))
		}
		return fmt.Sprintf("%s/%.0f", path, num(obj(r.body)["id"]))
	}
	const quiet = `,"required_contexts":[],"auto_merge":false`
	api, ops := "/repos/"+world.RepoAPI+"/deployments", "/repos/"+world.RepoOps+"/deployments"
	send(send(api, `{"ref":"main","environment":"staging"`+quiet+`}`)+"/statuses", `{"state":"success"}`)
	second := send(api, `{"ref":"main","environment":"staging"`+quiet+`}`)
	send(second+"/statuses", `{"state":"in_progress","log_url":"https://deploy.acme.test/runs/2"}`)
	send(second+"/statuses", `{"state":"success","environment_url":"https://staging.acme.test","description":"Live"}`)
	prod := send(api, `{"ref":"main","task":"deploy:migrations","description":"Release 7","payload":{"release":7}`+quiet+`}`)
	send(prod+"/statuses", `{"state":"in_progress","environment":"production-eu"}`)
	routes, failed := restRev(c, owner, world.RepoAPI, "rework-routes")
	if failed != nil {
		en.t.Fatalf("deployments fixture: %s", trim(failed.detail))
	}
	send(api, `{"ref":"`+routes+`","environment":"review-11","transient_environment":true,"description":null,"payload":"plain"`+quiet+`}`)
	send(send(ops, `{"ref":"main"`+quiet+`}`)+"/statuses", `{"state":"queued"}`)
	// Staging is given a wait and its own name patterns.
	if r := c.send(http.MethodPut, "/repos/"+world.RepoAPI+"/environments/staging", owner.Token, "", `{"wait_timer":5,"deployment_branch_policy":{"protected_branches":false,"custom_branch_policies":true}}`); r.status != http.StatusOK {
		en.t.Fatalf("deployments fixture: an environment: %d %s", r.status, trim(r.raw))
	}
}

// Environments (card 375): REST's environment against GraphQL's Environment,
// one by its name and a repository's list.

// howMany reads a REST list as its length.
func howMany(v any, present bool) (any, bool) { return float64(len(list(v))), present }

var environmentCols = []column{
	{name: "id", rest: "id", gql: "databaseId"},
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "name", rest: "name", gql: "name"},
	{name: "rules", rest: "protection_rules", gql: "protectionRules(first: 1).totalCount", restMap: howMany},
}

var environmentOnlyREST = []reasoned{
	{"url", "an API URL"},
	{"html_url", "GraphQL's Environment has no URL"},
	{"created_at", "GraphQL's Environment has no times"},
	{"updated_at", "GraphQL's Environment has no times"},
	{"deployment_branch_policy", "GraphQL has the branch policy as a protection rule alone, which the rules column counts"},
}

func environments(c cast) []string { return c.environments }

func environmentEntities() []entity {
	return []entity{
		{
			name: "environment", shard: shardChecks, ops: []string{"repos/get-environment"},
			nodeType: "Environment", columns: environmentCols, restOnly: environmentOnlyREST, subjects: environments,
			gqlCovers: []string{"Repository.environment"},
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				repo, name, _ := strings.Cut(s, "#")
				return restOne(c, v, "/repos/"+repo+"/environments/"+name, environmentCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				repo, name, _ := strings.Cut(s, "#")
				q := checkQuery{query: fmt.Sprintf("{ %s { environment(name: %q) { %%s } } }", gqlRepoRoot(repo), name), path: []string{"repository", "environment"}}
				o, out := q.read(c, v, selection(environmentCols, false), false)
				if out.outcome == answered {
					out.rows = append(out.rows, gqlFact(environmentCols, o, nil))
				}
				return out
			},
			differences: []difference{deploymentsUnseen},
		},
		{
			name: "environments", shard: shardChecks, ops: []string{"repos/get-all-environments"},
			nodeType: "Environment", columns: environmentCols, restOnly: environmentOnlyREST,
			gqlCovers: append([]string{"Repository.environments"}, checkConnectionCovers("Environment")...),
			subjects:  func(c cast) []string { return c.repos },
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				return restList(c, v, "/repos/"+s+"/environments", "environments", environmentCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				return gqlCheckList(c, v, checkQuery{query: "{ " + gqlRepoRoot(s) + " { %s } }", path: []string{"repository"}}, "environments", "", environmentCols)
			},
			differences: []difference{deploymentsUnseen},
		},
	}
}
