package rest

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// environmentsOf are a repository's environments as listed, each as its name
// and the types of its protection rules.
func environmentsOf(t *testing.T, f *fixture, login, repo string) string {
	t.Helper()
	r := f.get(login, "/repos/"+repo+"/environments")
	wantStatus(t, r, http.StatusOK, "")
	o := r.object(t)
	all, _ := o["environments"].([]any)
	got := make([]string, 0, len(all))
	for _, e := range all {
		e, _ := e.(map[string]any)
		got = append(got, str(t, e, "name")+ruleTypes(e))
	}
	if o["total_count"] != float64(len(all)) {
		t.Errorf("total_count %v of %d", o["total_count"], len(all))
	}
	return strings.Join(got, " ")
}

func ruleTypes(e map[string]any) string {
	rules, _ := e["protection_rules"].([]any)
	types := make([]string, 0, len(rules))
	for _, rule := range rules {
		rule, _ := rule.(map[string]any)
		types = append(types, fmt.Sprint(rule["type"]))
	}
	return "[" + strings.Join(types, ",") + "]"
}

// Environments over REST (card 371): those that deployments made, one that
// an administrator configures and configures anew, its name patterns, and who
// may do which.
func TestEnvironments(t *testing.T) { //nolint:funlen // the life of a few environments, step by step
	t.Parallel()
	f := newBase(t)
	tellDeployments(t, f)
	const api = "/repos/acme/api/environments"
	if got, want := environmentsOf(t, f, dana, world.RepoAPI), "production[] review-11[] staging[]"; got != want {
		t.Fatalf("environments %q, want %q", got, want)
	}
	made := f.get(dana, api+"/STAGING").object(t)
	if made["name"] != "staging" || made["deployment_branch_policy"] != nil || !strings.HasSuffix(str(t, made, "url"), api+"/staging") ||
		made["html_url"] != "https://github.com/acme/api/deployments/activity_log?environments_filter=staging" || made["created_at"] != made["updated_at"] {
		t.Errorf("an environment a deployment made: %v", made)
	}

	// Owen gives it a wait, two reviewers and its own name patterns: the same environment, by any case of its name.
	aliceID, team := f.userID(world.Alice), f.get(world.Owner, "/orgs/acme/teams/engineering").object(t)["id"]
	body := fmt.Sprintf(`{"wait_timer":30,"prevent_self_review":true,"reviewers":[{"type":"User","id":%d},{"type":"Team","id":%.0f}],"deployment_branch_policy":{"protected_branches":false,"custom_branch_policies":true}}`, aliceID, team)
	r := f.send(http.MethodPut, world.Owner, api+"/Staging", body)
	wantStatus(t, r, http.StatusOK, "")
	e := r.object(t)
	if e["id"] != made["id"] || e["name"] != "staging" || ruleTypes(e) != "[wait_timer,required_reviewers,branch_policy]" || e["updated_at"] == e["created_at"] ||
		fmt.Sprint(e["deployment_branch_policy"]) != "map[custom_branch_policies:true protected_branches:false]" {
		t.Errorf("configured: %v", e)
	}
	rules, _ := e["protection_rules"].([]any)
	wait, _ := rules[0].(map[string]any)
	reviewed, _ := rules[1].(map[string]any)
	reviewers, _ := reviewed["reviewers"].([]any)
	if wait["wait_timer"] != float64(30) || reviewed["prevent_self_review"] != true || len(reviewers) != 2 {
		t.Fatalf("its rules: %v", rules)
	}
	first, _ := reviewers[0].(map[string]any)
	second, _ := reviewers[1].(map[string]any)
	if u, _ := first["reviewer"].(map[string]any); first["type"] != "User" || u["login"] != world.Alice {
		t.Errorf("the first reviewer: %v", first)
	}
	if tm, _ := second["reviewer"].(map[string]any); second["type"] != "Team" || tm["slug"] != "engineering" {
		t.Errorf("the second reviewer: %v", second)
	}
	if got := f.get(dana, api+"/staging"); got.Raw != r.Raw {
		t.Errorf("read back:\n%s\nwritten:\n%s", got.Raw, r.Raw)
	}

	// Its name patterns.
	policies := api + "/staging/deployment-branch-policies"
	branch := f.send(http.MethodPost, world.Owner, policies, `{"name":"release/*"}`)
	wantStatus(t, branch, http.StatusOK, "")
	tag := f.send(http.MethodPost, world.Owner, policies, `{"name":"v*","type":"tag"}`)
	wantStatus(t, tag, http.StatusOK, "")
	if b, g := branch.object(t), tag.object(t); b["name"] != "release/*" || b["type"] != "branch" || g["type"] != "tag" || !strings.HasPrefix(str(t, b, "node_id"), "GBP_") {
		t.Errorf("patterns: %v %v", b, g)
	}
	one := fmt.Sprintf("%s/%.0f", policies, branch.object(t)["id"])
	wantStatus(t, f.send(http.MethodPut, world.Owner, one, `{"name":"releases/*"}`), http.StatusOK, "")
	list := f.get(dana, policies).object(t)
	if all, _ := list["branch_policies"].([]any); list["total_count"] != float64(2) || fmt.Sprint(all[0].(map[string]any)["name"], " ", all[1].(map[string]any)["name"]) != "releases/* v*" { //nolint:forcetypeassert // a failed assertion fails the test
		t.Errorf("listed: %v", list)
	}
	if got := f.get(dana, one).object(t); got["name"] != "releases/*" {
		t.Errorf("by ID: %v", got)
	}
	wantStatus(t, f.send(http.MethodDelete, world.Owner, one, ""), http.StatusNoContent, "")
	wantStatus(t, f.get(dana, one), http.StatusNotFound, "Not Found")

	// Said anew with nothing, it has nothing left, its patterns neither; and a new one is made the same way.
	r = f.send(http.MethodPut, world.Owner, api+"/staging", `{}`)
	wantStatus(t, r, http.StatusOK, "")
	if e = r.object(t); ruleTypes(e) != "[]" || e["deployment_branch_policy"] != nil {
		t.Errorf("said anew: %v", e)
	}
	wantStatus(t, f.send(http.MethodPost, world.Owner, policies, `{"name":"main"}`), http.StatusNotFound, "Not Found")
	wantStatus(t, f.send(http.MethodPut, world.Owner, api+"/QA", ""), http.StatusOK, "")
	wantStatus(t, f.send(http.MethodPut, world.Owner, api+"/prod%2Feu", `{"deployment_branch_policy":{"protected_branches":true,"custom_branch_policies":false}}`), http.StatusOK, "")
	if got, want := environmentsOf(t, f, "", world.RepoAPI), "prod/eu[branch_policy] production[] QA[] review-11[] staging[]"; got != want {
		t.Errorf("environments %q, want %q", got, want)
	}
	wantStatus(t, f.send(http.MethodDelete, world.Owner, api+"/qa", ""), http.StatusNoContent, "")
	wantStatus(t, f.get(dana, api+"/QA"), http.StatusNotFound, "Not Found")
	// A deployment to a name that is gone makes it again, as new.
	wantStatus(t, f.send(http.MethodPost, world.Alice, "/repos/acme/api/deployments", `{"ref":"main","environment":"qa","required_contexts":[]}`), http.StatusCreated, "")
	if again := f.get(dana, api+"/qa").object(t); again["name"] != "qa" {
		t.Errorf("made again: %v", again)
	}

	refused := []struct {
		name, method, login, path, body string
		status                          int
	}{
		{"anonymous", http.MethodPut, "", api + "/x", `{}`, http.StatusUnauthorized},
		{"the read-only App", http.MethodPut, world.AppBot, api + "/x", `{}`, http.StatusForbidden},
		{"a writer who doesn't administer", http.MethodPut, world.Alice, api + "/x", `{}`, http.StatusNotImplemented},
		{"a reader", http.MethodDelete, dana, api + "/staging", ``, http.StatusNotImplemented},
		{"both policies", http.MethodPut, world.Owner, api + "/x", `{"deployment_branch_policy":{"protected_branches":true,"custom_branch_policies":true}}`, http.StatusNotImplemented},
		{"a wait of more than 30 days", http.MethodPut, world.Owner, api + "/x", `{"wait_timer":43201}`, http.StatusNotImplemented},
		{"a reviewer who is nobody", http.MethodPut, world.Owner, api + "/x", `{"reviewers":[{"type":"User","id":999999}]}`, http.StatusNotImplemented},
		{"a reviewer who can't read the repository", http.MethodPut, world.Owner, "/repos/acme/ops/environments/x", fmt.Sprintf(`{"reviewers":[{"type":"User","id":%d}]}`, f.userID(world.Erin)), http.StatusNotImplemented},
		{"a private repository on the Free plan", http.MethodPut, world.Owner, "/repos/acme/ops/environments/x", `{}`, http.StatusNotImplemented},
		{"an environment that isn't there", http.MethodDelete, world.Owner, api + "/nowhere", ``, http.StatusNotFound},
		{"a pattern of one that isn't there", http.MethodPost, world.Owner, api + "/nowhere/deployment-branch-policies", `{"name":"main"}`, http.StatusNotFound},
	}
	for _, c := range refused {
		var r reply
		twintest.WantNothingAppended(t, f.tw, func() { r = f.send(c.method, c.login, c.path, c.body) })
		if r.Status != c.status {
			t.Errorf("%s: %d, want %d: %s", c.name, r.Status, c.status, r.Raw)
		}
	}
	// A private repository's are its readers' to see.
	if got := environmentsOf(t, f, dana, world.RepoOps); got != "production[]" {
		t.Errorf("acme/ops: %q", got)
	}
	wantStatus(t, f.get(world.Erin, "/repos/acme/ops/environments"), http.StatusNotFound, "Not Found")
	wantStatus(t, f.get(world.Erin, "/repos/acme/ops/environments/production"), http.StatusNotFound, "Not Found")
}
