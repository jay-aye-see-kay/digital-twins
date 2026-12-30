package agreement

import (
	"fmt"
	"net/http"
	"reflect"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestEnvironmentMutationsReadBackAcrossAPIs (card 375): an environment made,
// changed and deleted over GraphQL reads back the same through both APIs, as
// the environment entities compare it.
func TestEnvironmentMutationsReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newRefWriter(t)
	entities := map[string]entity{}
	for _, e := range environmentEntities() {
		entities[e.name] = e
	}
	agrees := func() {
		t.Helper()
		entityAgrees(w.t, w.en, entities["environments"], world.RepoAPI, w.viewers...)
		entityAgrees(w.t, w.en, entities["environment"], world.RepoAPI+"#qa", w.viewers...)
	}
	gql := func(query string) map[string]any {
		t.Helper()
		r := w.cl.graphql(w.owen, query)
		if out := gqlOutcome(t, r); out != answered {
			t.Fatalf("%s: %s", query, r.raw)
		}
		return r.data
	}
	agrees()
	repo := str(obj(gql(`{ ` + gqlRepoRoot(world.RepoAPI) + ` { id } }`)["repository"])["id"])
	made := gql(fmt.Sprintf(`mutation { createEnvironment(input: {repositoryId: %q, name: "qa"}) { environment { id } } }`, repo))
	id := str(obj(obj(made["createEnvironment"])["environment"])["id"])
	agrees()
	gql(fmt.Sprintf(`mutation { updateEnvironment(input: {environmentId: %q, waitTimer: 10}) { environment { id } } }`, id))
	agrees()
	gql(fmt.Sprintf(`mutation { deleteEnvironment(input: {id: %q}) { clientMutationId } }`, id))
	agrees()
}

// TestEnvironmentWritesReadBack (card 371): an environment made, said anew
// and deleted over REST, and its name patterns added, renamed and removed,
// each read back as the list has it and by itself, in each REST version, as
// every kind of viewer who can see the repository. The environment entities
// hold the reads against GraphQL; a name pattern GraphQL hasn't got.
func TestEnvironmentWritesReadBack(t *testing.T) { //nolint:funlen // the life of an environment, in each version
	t.Parallel()
	w := newRefWriter(t)
	w.en.prepareRESTVersions()
	base := "/repos/" + world.RepoAPI + "/environments"
	send := func(method, path, version, body string, want int) {
		t.Helper()
		if r := w.cl.send(method, base+path, w.owen.Token, version, body); r.status != want {
			t.Fatalf("%s %s %s: %d %s", method, path, body, r.status, r.raw)
		}
	}
	// listed reads a list and each of its items by itself, as a viewer, and is the items.
	listed := func(login, path, key string, item func(map[string]any) string) []any {
		t.Helper()
		v := viewerNamed(login)
		list := list(obj(w.cl.get(v, base+path).body)[key])
		for _, it := range list {
			if one := w.cl.get(v, base+item(obj(it))); one.status != http.StatusOK || !reflect.DeepEqual(one.body, it) {
				t.Errorf("%s as %q: listed %v, and by itself %d %s", path, login, it, one.status, one.raw)
			}
		}
		return list
	}
	agrees := func(environments, patterns int) {
		t.Helper()
		for _, login := range []string{"owen", "alice", "dana", "erin", ""} {
			got := listed(login, "", "environments", func(e map[string]any) string { return "/" + str(e["name"]) })
			if len(got) != environments {
				t.Errorf("as %q: %d environments, want %d", login, len(got), environments)
			}
			if patterns < 0 {
				continue
			}
			named := listed(login, "/qa/deployment-branch-policies", "branch_policies", func(p map[string]any) string {
				return fmt.Sprintf("/qa/deployment-branch-policies/%.0f", num(p["id"]))
			})
			if len(named) != patterns {
				t.Errorf("as %q: %d name patterns, want %d", login, len(named), patterns)
			}
		}
	}
	for i, version := range []string{"2022-11-28", "2026-03-10"} {
		agrees(i, -1)
		send(http.MethodPut, "/qa", version, `{"wait_timer":10,"deployment_branch_policy":{"protected_branches":false,"custom_branch_policies":true}}`, http.StatusOK)
		agrees(i+1, 0)
		send(http.MethodPost, "/qa/deployment-branch-policies", version, `{"name":"release/*"}`, http.StatusOK)
		send(http.MethodPost, "/qa/deployment-branch-policies", version, `{"name":"v*","type":"tag"}`, http.StatusOK)
		agrees(i+1, 2)
		first := num(obj(list(obj(w.cl.get(w.owen, base+"/qa/deployment-branch-policies").body)["branch_policies"])[0])["id"])
		send(http.MethodPut, fmt.Sprintf("/qa/deployment-branch-policies/%.0f", first), version, `{"name":"releases/*"}`, http.StatusOK)
		agrees(i+1, 2)
		send(http.MethodDelete, fmt.Sprintf("/qa/deployment-branch-policies/%.0f", first), version, "", http.StatusNoContent)
		agrees(i+1, 1)
		send(http.MethodDelete, "/qa", version, "", http.StatusNoContent)
		// One that stays, for the next version to find.
		send(http.MethodPut, "/kept-"+version, version, "", http.StatusOK)
		agrees(i+1, -1)
	}
}

// TestDeploymentReviewsReadBack (card 393): a job that waits for its environment's
// reviewer is approved over REST, in each REST version, and what waits and the reviews
// there were read back as the review left them, to every viewer alike. GraphQL has
// neither yet.
func TestDeploymentReviewsReadBack(t *testing.T) {
	t.Parallel()
	w := newRefWriter(t)
	w.en.prepareRESTVersions()
	repo := "/repos/" + world.RepoAPI
	owner := obj(w.cl.get(w.owen, "/users/owen").body)
	if r := w.cl.send(http.MethodPut, repo+"/environments/gate", w.owen.Token, "", fmt.Sprintf(`{"reviewers":[{"type":"User","id":%.0f}]}`, num(owner["id"]))); r.status != http.StatusOK {
		t.Fatalf("the environment: %d %s", r.status, r.raw)
	}
	env := num(obj(w.cl.get(w.owen, repo+"/environments/gate").body)["id"])
	main := str(obj(obj(w.cl.get(w.owen, repo+"/git/ref/heads/main").body)["object"])["sha"])
	for i, version := range []string{"2022-11-28", "2026-03-10"} {
		w.en.appendEvents(eventlog.By("alice", prdomain.WorkflowRunRequested{Repo: world.RepoAPI, Path: fmt.Sprintf(".github/workflows/gate%d.yml", i), Name: "Gate", Event: "workflow_dispatch", SHA: main, Branch: "main", Title: "Gate", Jobs: prdomain.Plan{{Key: "ship", Name: "ship", Labels: []string{"x"}, Environment: &prdomain.JobEnvironment{Name: "gate"}}}}))
		runs := list(obj(w.cl.get(w.owen, fmt.Sprintf("%s/actions/workflows/gate%d.yml/runs", repo, i)).body)["workflow_runs"])
		if len(runs) != 1 || obj(runs[0])["status"] != "waiting" {
			t.Fatalf("the run that waits: %v", runs)
		}
		run := fmt.Sprintf("%s/actions/runs/%.0f", repo, num(obj(runs[0])["id"]))
		same := func(path string, want int) {
			t.Helper()
			for _, login := range []string{"owen", "alice", "dana", "erin", ""} {
				if got := list(w.cl.get(viewerNamed(login), run+path).body); len(got) != want {
					t.Errorf("%s as %q: %v, want %d", path, login, got, want)
				}
			}
		}
		same("/pending_deployments", 1)
		same("/approvals", 0)
		if r := w.cl.send(http.MethodPost, run+"/pending_deployments", w.owen.Token, version, fmt.Sprintf(`{"environment_ids":[%.0f],"state":"approved","comment":"go"}`, env)); r.status != http.StatusOK || len(list(r.body)) != 1 {
			t.Fatalf("the review: %d %s", r.status, r.raw)
		}
		same("/pending_deployments", 0)
		same("/approvals", 1)
		if got := obj(w.cl.get(w.owen, run).body)["status"]; got != "queued" {
			t.Errorf("the run once approved: %v", got)
		}
	}
}
