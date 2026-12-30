package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerDeploysBehindAGate is an ordinary client workflow over the real
// HTTP server (not a fidelity recording): a deploy tool asks for a commit to
// be deployed once CI has passed on it, as GitHub's documentation of
// deployments describes (octokit's repos.createDeployment and
// repos.createDeploymentStatus), and a dashboard reads which deployment each
// environment has. CI is still running, so the first request is a 409 that
// names the context; once CI passes the deployment is made, the tool reports
// on it, and a second deployment's success makes the first inactive. A
// webhook of the repository's hears each deployment and each status, the
// one GitHub adds too. REST and GraphQL say the same throughout.
//
// Source: "REST API endpoints for deployments",
// https://docs.github.com/en/rest/deployments/deployments (believed: no
// capture has a deployment; docs/domain-deployments.md).
func TestConsumerDeploysBehindAGate(t *testing.T) {
	t.Parallel()
	f := serveEvents(t, twintest.Base(t), time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC))
	d := deployTool{t: t, f: f}
	d.as(world.Owner, http.MethodPost, "/hooks", `{"config":{"url":"http://127.0.0.1:9/","content_type":"json"},"events":["deployment","deployment_status"]}`, http.StatusCreated)
	main := fmt.Sprint(asObject(d.as(world.Alice, http.MethodGet, "/git/ref/heads/main", "", http.StatusOK)["object"])["sha"])
	ci := func(state string) {
		d.as(world.Bob, http.MethodPost, "/statuses/"+main, `{"state":"`+state+`","context":"ci/build"}`, http.StatusCreated)
	}
	const ask = `{"ref":"main","environment":"staging","description":"Release 7","payload":{"release":7}}`

	ci("pending")
	var held map[string]any
	if got := d.heard(func() { held = d.as(world.Alice, http.MethodPost, "/deployments", ask, http.StatusConflict) }); len(got) != 0 {
		t.Errorf("a refused deployment was announced: %q", got)
	}
	errs, _ := held["errors"].([]any)
	if len(errs) != 1 {
		t.Fatalf("409: %v", held)
	}
	if contexts := fmt.Sprint(asObject(errs[0])["contexts"]); held["message"] != "Conflict: Commit status checks failed for main." || contexts != "[map[context:ci/build state:pending]]" {
		t.Errorf("409: %v", held)
	}
	ci("success")
	var first map[string]any
	if got := d.heard(func() { first = d.as(world.Alice, http.MethodPost, "/deployments", ask, http.StatusCreated) }); strings.Join(got, ", ") != "deployment created staging" {
		t.Errorf("a deployment: %q", got)
	}
	one := fmt.Sprintf("/deployments/%.0f", first["id"])
	if got := d.heard(func() {
		d.as(world.Alice, http.MethodPost, one+"/statuses", `{"state":"in_progress","log_url":"https://deploy.acme.test/1"}`, http.StatusCreated)
		d.as(world.Alice, http.MethodPost, one+"/statuses", `{"state":"success","environment_url":"https://staging.acme.test"}`, http.StatusCreated)
	}); strings.Join(got, ", ") != "deployment_status created staging in_progress, deployment_status created staging success" {
		t.Errorf("its statuses: %q", got)
	}
	if got := d.active("staging"); got != (deployed{ID: first["id"], State: "ACTIVE", Status: "SUCCESS", URL: "https://staging.acme.test", Description: "Release 7", Payload: `{"release":7}`}) {
		t.Errorf("staging after the first: %+v", got)
	}

	// The next release: its success makes the first inactive, which GitHub says in a status of its own.
	second := d.as(world.Alice, http.MethodPost, "/deployments", `{"ref":"main","environment":"staging","description":"Release 8"}`, http.StatusCreated)
	two := fmt.Sprintf("/deployments/%.0f", second["id"])
	if got := d.heard(func() { d.as(world.Alice, http.MethodPost, two+"/statuses", `{"state":"success"}`, http.StatusCreated) }); strings.Join(got, ", ") != "deployment_status created staging success, deployment_status created staging inactive" {
		t.Errorf("the second's success: %q", got)
	}
	if got := d.active("staging"); got.ID != second["id"] || got.State != "ACTIVE" || got.Description != "Release 8" {
		t.Errorf("staging after the second: %+v", got)
	}
	var statuses []map[string]any
	readerDecode(t, f.do(http.MethodGet, "/repos/acme/api"+one+"/statuses", world.Token(world.Dana), ""), http.StatusOK, &statuses)
	if len(statuses) != 3 || statuses[0]["state"] != "inactive" || asObject(statuses[0]["creator"])["login"] != world.Alice {
		t.Errorf("the first deployment's statuses: %v", statuses)
	}
	// The dashboard prunes what is no longer deployed, and may not prune what is.
	d.as(world.Alice, http.MethodDelete, two, "", http.StatusUnprocessableEntity)
	d.as(world.Alice, http.MethodDelete, one, "", http.StatusNoContent)
}

type deployTool struct {
	t *testing.T
	f *fixture
}

// as sends a request about acme/api as a base world user, and is the answer's object.
func (d deployTool) as(login, method, path, body string, want int) map[string]any {
	d.t.Helper()
	r := d.f.do(method, "/repos/acme/api"+path, world.Token(login), body)
	if r.status != want {
		d.t.Fatalf("%s %s: %d, want %d: %s", method, path, r.status, want, r.body)
	}
	var out any
	if r.body != "" {
		if err := json.Unmarshal([]byte(r.body), &out); err != nil {
			d.t.Fatal(err)
		}
	}
	return asObject(out)
}

// heard are the deliveries a step made, each as "event action environment",
// and for a status its state, checked against what REST says of the same.
func (d deployTool) heard(step func()) []string {
	d.t.Helper()
	seq := d.f.twin.Status().Seq
	step()
	owed := owedAfter(d.t, d.f, seq)
	got := make([]string, 0, len(owed))
	for _, delivery := range owed {
		body := decodeBody(d.t, delivery)
		dep := asObject(body["deployment"])
		line := fmt.Sprintf("%s %s %v", delivery.Event, delivery.Action, dep["environment"])
		same := d.as(world.Dana, http.MethodGet, fmt.Sprintf("/deployments/%.0f", dep["id"]), "", http.StatusOK)
		if dep["node_id"] != same["node_id"] || dep["sha"] != same["sha"] || fmt.Sprint(dep["payload"]) != fmt.Sprint(same["payload"]) {
			d.t.Errorf("%s: its deployment %v, and REST's %v", line, dep, same)
		}
		if workflow, has := body["workflow"]; !has || workflow != nil || body["workflow_run"] != nil || asObject(body["repository"])["full_name"] != "acme/api" {
			d.t.Errorf("%s: %s", line, delivery.Body)
		}
		if st := asObject(body["deployment_status"]); st != nil {
			line += fmt.Sprintf(" %v", st["state"])
			if st["deployment_url"] != dep["url"] || asObject(body["sender"])["login"] != asObject(st["creator"])["login"] {
				d.t.Errorf("%s: %s", line, delivery.Body)
			}
		}
		got = append(got, line)
	}
	return got
}

// deployed is what a dashboard reads of an environment's newest deployment.
type deployed struct {
	ID                                       any
	State, Status, URL, Description, Payload string
}

// active is the environment's newest deployment over GraphQL, checked against REST's list.
func (d deployTool) active(environment string) deployed { //nolint:unparam // both workflows deploy to staging
	d.t.Helper()
	var data struct {
		Repository struct {
			Deployments struct {
				Nodes []struct {
					DatabaseID   float64 `json:"databaseId"`
					State        string  `json:"state"`
					Description  string  `json:"description"`
					Payload      string  `json:"payload"`
					LatestStatus struct {
						State          string `json:"state"`
						EnvironmentURL string `json:"environmentUrl"`
					} `json:"latestStatus"`
				} `json:"nodes"`
			} `json:"deployments"`
		} `json:"repository"`
	}
	query := fmt.Sprintf(`{ repository(owner: "acme", name: "api") { deployments(first: 1, environments: [%q], orderBy: {field: CREATED_AT, direction: DESC}) {
		nodes { databaseId state description payload latestStatus { state environmentUrl } } } } }`, environment)
	r := d.f.query(world.Token(world.Dana), query)
	var out struct {
		Data   any   `json:"data"`
		Errors []any `json:"errors"`
	}
	out.Data = &data
	if err := json.Unmarshal([]byte(r.body), &out); err != nil || len(out.Errors) != 0 || len(data.Repository.Deployments.Nodes) != 1 {
		d.t.Fatalf("%s: %s", query, r.body)
	}
	n := data.Repository.Deployments.Nodes[0]
	var list []map[string]any
	readerDecode(d.t, d.f.do(http.MethodGet, "/repos/acme/api/deployments?per_page=1&environment="+environment, world.Token(world.Dana), ""), http.StatusOK, &list)
	if len(list) == 0 {
		d.t.Fatalf("REST has no deployment to %s", environment)
	}
	if description, _ := list[0]["description"].(string); len(list) != 1 || list[0]["id"] != n.DatabaseID || description != n.Description {
		d.t.Errorf("REST's newest deployment to %s is %v, and GraphQL's %+v", environment, list, n)
	}
	return deployed{ID: n.DatabaseID, State: n.State, Status: n.LatestStatus.State, URL: n.LatestStatus.EnvironmentURL, Description: n.Description, Payload: n.Payload}
}
