package agreement

import (
	"fmt"
	"net/http"
	"testing"
)

// TestDeploymentWritesReadBackAcrossAPIs (card 370): deployments and statuses
// made over REST and over GraphQL, and a deployment deleted over each, read
// back the same through both APIs, as the deployment entities compare them.
func TestDeploymentWritesReadBackAcrossAPIs(t *testing.T) { //nolint:funlen // one life of two deployments, step by step
	t.Parallel()
	w := newRefWriter(t)
	entities := map[string]entity{}
	for _, e := range deploymentEntities() {
		entities[e.name] = e
	}
	agrees := func(deployments ...float64) {
		t.Helper()
		entityAgrees(w.t, w.en, entities["deployments"], refRepo, w.viewers...)
		for _, id := range deployments {
			sub := fmt.Sprintf("%s#%.0f", refRepo, id)
			entityAgrees(w.t, w.en, entities["deployment"], sub, w.viewers...)
			entityAgrees(w.t, w.en, entities["deployment statuses"], sub, w.viewers...)
		}
	}
	rest := func(method, path, body string, want int) map[string]any {
		t.Helper()
		r := w.cl.send(method, "/repos/"+refRepo+"/deployments"+path, w.owen.Token, "", body)
		if r.status != want {
			t.Fatalf("%s %s %s: %d %s", method, path, body, r.status, r.raw)
		}
		return obj(r.body)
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
	first := rest(http.MethodPost, "", `{"ref":"main","environment":"qa","payload":{"n":1},"required_contexts":[]}`, http.StatusCreated)
	one := num(first["id"])
	agrees(one)
	rest(http.MethodPost, fmt.Sprintf("/%.0f/statuses", one), `{"state":"success","log_url":"https://deploy.test/1"}`, http.StatusCreated)
	agrees(one)

	// The same over GraphQL: a second deployment whose success makes the first inactive.
	ids := obj(gql(`{ ` + gqlRepoRoot(refRepo) + ` { id ref(qualifiedName: "main") { id } } }`)["repository"])
	made := gql(fmt.Sprintf(`mutation { createDeployment(input: {repositoryId: %q, refId: %q, environment: "qa", description: "Again", requiredContexts: []}) { deployment { id databaseId } } }`,
		str(ids["id"]), str(obj(ids["ref"])["id"])))
	second := obj(obj(made["createDeployment"])["deployment"])
	two := num(second["databaseId"])
	agrees(one, two)
	gql(fmt.Sprintf(`mutation { createDeploymentStatus(input: {deploymentId: %q, state: SUCCESS, environmentUrl: "https://qa.test"}) { deploymentStatus { id } } }`, str(second["id"])))
	agrees(one, two)
	if got := str(obj(list(w.cl.get(w.owen, fmt.Sprintf("/repos/%s/deployments/%.0f/statuses", refRepo, one)).body)[0])["state"]); got != "inactive" {
		t.Errorf("the first deployment's latest status is %q, want inactive", got)
	}

	// The inactive one deleted over REST, and the other, once it failed, over GraphQL.
	rest(http.MethodDelete, fmt.Sprintf("/%.0f", one), "", http.StatusNoContent)
	agrees(one, two)
	gql(fmt.Sprintf(`mutation { createDeploymentStatus(input: {deploymentId: %q, state: FAILURE}) { deploymentStatus { id } } }`, str(second["id"])))
	gql(fmt.Sprintf(`mutation { deleteDeployment(input: {id: %q}) { clientMutationId } }`, str(second["id"])))
	agrees(one, two)
}
