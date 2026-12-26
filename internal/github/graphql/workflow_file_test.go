package graphql

import (
	"encoding/base64"
	"fmt"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestWorkflowFile: GraphQL's Workflow has its file's name and state, and a run the file
// it ran (docs/actions.md#which-workflows-there-are).
func TestWorkflowFile(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	const run = `{ repository(owner: "acme", name: "api") { pullRequest(number: 11) { commits(last: 1) { nodes { commit { checkSuites(first: 1) { nodes {
		workflowRun { id databaseId workflow { id name state createdAt updatedAt } } } } } } } } } }`
	at := func(r reply) any { return lookup(headCommit(r), "checkSuites", "nodes", 0, "workflowRun") }
	told := at(f.ask("dana", run))
	runID, workflowID := str(lookup(told, "id")), str(lookup(told, "workflow", "id"))
	file := func(name, sha string) {
		text := base64.StdEncoding.EncodeToString([]byte("name: " + name + "\non: push\njobs: {a: {runs-on: x, steps: [{run: a}]}}\n"))
		f.append(fmt.Sprintf(`{"actor":%q,"type":"file_committed","payload":{"repo":"acme/api","branch":"main","path":%q,"message":"m","content_base64":%q%s}}`, world.Alice, world.CIWorkflow, text, sha))
	}

	// The base world tells of runs of a file that its commits don't have.
	f.ask("dana", fmt.Sprintf(`{ node(id: %q) { ... on WorkflowRun { event file { path } } } }`, runID)).
		wantError(t, "NOT_IMPLEMENTED", `["node","file"]`, "not implemented: WorkflowRun.file of a run whose commit doesn't have its file, "+world.CIWorkflow)

	f.append(fmt.Sprintf(`{"actor":%q,"type":"branch_protection_rule_deleted","payload":{"repo":"acme/api","pattern":"main"}}`, world.Owner))
	const workflow = `{ node(id: %q) { ... on Workflow { name state } } }`
	file("Checks", "")
	f.ask("dana", fmt.Sprintf(workflow, workflowID)).want(t, `{"node":{"name":"Checks","state":"ACTIVE"}}`)
	now := lookup(at(f.ask("dana", run)), "workflow")
	if lookup(now, "createdAt") != lookup(told, "workflow", "createdAt") || lookup(now, "updatedAt") == lookup(now, "createdAt") {
		t.Errorf("once its file came: %v", now)
	}

	// A run of that file.
	sha := str(lookup(f.ask("dana", `{ repository(owner: "acme", name: "api") { ref(qualifiedName: "main") { target { oid } } } }`).Data, "repository", "ref", "target", "oid"))
	f.append(fmt.Sprintf(`{"actor":%q,"type":"workflow_run_requested","payload":{"repo":"acme/api","sha":%q,"branch":"main","path":%q,"name":"Checks","event":"push","title":"T","jobs":[{"key":"a","name":"a","labels":["x"]}]}}`,
		world.Alice, sha, world.CIWorkflow))
	r := f.ask("dana", fmt.Sprintf(`{ node(id: %q) { ... on Workflow { runs(first: 1) { nodes { id databaseId } } } } }`, workflowID))
	latest := lookup(r.Data, "node", "runs", "nodes", 0)
	page := fmt.Sprintf("/acme/api/actions/runs/%d/workflow", int64(num(lookup(latest, "databaseId"))))
	const fields = `{ node(id: %q) { ... on WorkflowRun { file { path repositoryFileUrl repositoryName resourcePath url viewerCanPushRepository viewerCanReadRepository run { id } } } } }`
	for viewer, push := range map[string]bool{world.Alice: true, world.Erin: false} {
		f.ask(viewer, fmt.Sprintf(fields, str(lookup(latest, "id")))).want(t, fmt.Sprintf(`{"node":{"file":{"path":%q,"repositoryFileUrl":%q,"repositoryName":"acme/api",
			"resourcePath":%q,"url":%q,"viewerCanPushRepository":%t,"viewerCanReadRepository":true,"run":{"id":%q}}}}`,
			world.CIWorkflow, "https://github.com/acme/api/blob/"+sha+"/"+world.CIWorkflow, page, "https://github.com"+page, push, str(lookup(latest, "id"))))
	}
	f.ask("dana", fmt.Sprintf(`{ node(id: %q) { ... on WorkflowRun { file { id } } } }`, str(lookup(latest, "id")))).
		wantError(t, "NOT_IMPLEMENTED", `["node","file","id"]`, "not implemented: WorkflowRunFile.id")

	// A name the twin can't tell is an error where it is asked for, and nowhere else.
	blob := func() string {
		r := f.ask("dana", fmt.Sprintf(`{ repository(owner: "acme", name: "api") { object(expression: "main:%s") { oid } } }`, world.CIWorkflow))
		return fmt.Sprintf(`,"sha":%q`, str(lookup(r.Data, "repository", "object", "oid")))
	}
	file("Odd\nnope: 1", blob())
	f.ask("dana", fmt.Sprintf(`{ node(id: %q) { ... on Workflow { state } } }`, workflowID)).want(t, `{"node":{"state":"ACTIVE"}}`)
	if r := f.ask("dana", fmt.Sprintf(workflow, workflowID)); len(r.Errors) != 1 || r.Errors[0]["type"] != "NOT_IMPLEMENTED" {
		t.Errorf("a name that can't be told: %s", r.Raw)
	}
	f.append(fmt.Sprintf(`{"actor":%q,"type":"file_deleted","payload":{"repo":"acme/api","branch":"main","path":%q,"message":"m"%s}}`, world.Alice, world.CIWorkflow, blob()))
	f.ask("dana", fmt.Sprintf(`{ node(id: %q) { ... on Workflow { state } } }`, workflowID)).want(t, `{"node":{"state":"DELETED"}}`)
}
