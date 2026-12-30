package rest

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// deploymentsOf are a repository's deployments as listed, each as
// "environment/state of its latest status".
func deploymentsOf(t *testing.T, f *fixture, login, repo, query string) ([]map[string]any, []string) {
	t.Helper()
	r := f.get(login, "/repos/"+repo+"/deployments"+query)
	wantStatus(t, r, http.StatusOK, "")
	all := r.list(t)
	got := make([]string, 0, len(all))
	for _, d := range all {
		state := "none"
		if statuses := f.get(login, fmt.Sprintf("/repos/%s/deployments/%.0f/statuses", repo, d["id"])).list(t); len(statuses) > 0 {
			state = str(t, statuses[0], "state")
		}
		got = append(got, str(t, d, "environment")+"/"+state)
	}
	return all, got
}

// tellDeployments deploys acme/api's main: to staging twice, bob's and then
// alice's, whose success makes bob's inactive; to production, with a payload
// and a description, still in progress; and to a review environment of
// acme/api#11's branch, a transient one that nobody has reported on. The
// private acme/ops has one, queued.
func tellDeployments(t *testing.T, f *fixture) {
	t.Helper()
	send := func(login, path, body string) string {
		t.Helper()
		r := f.send(http.MethodPost, login, path, body)
		wantStatus(t, r, http.StatusCreated, "")
		_, made, _ := strings.Cut(str(t, r.object(t), "url"), "/repos/")
		return "/repos/" + made
	}
	const quiet = `,"required_contexts":[],"auto_merge":false`
	api := "/repos/acme/api/deployments"
	send(world.Bob, send(world.Bob, api, `{"ref":"main","environment":"staging"`+quiet+`}`)+"/statuses", `{"state":"success"}`)
	second := send(alice, api, `{"ref":"main","environment":"staging"`+quiet+`}`)
	send(alice, second+"/statuses", `{"state":"in_progress","log_url":"https://deploy.acme.test/runs/2"}`)
	send(alice, second+"/statuses", `{"state":"success","environment_url":"https://staging.acme.test"}`)
	prod := send(alice, api, `{"ref":"main","task":"deploy:migrations","description":"Release 7","payload":{"release":7}`+quiet+`}`)
	send(alice, prod+"/statuses", `{"state":"in_progress","description":"Deploying"}`)
	send(world.Bob, api, `{"ref":"rework-routes","environment":"review-11","transient_environment":true,"description":null`+quiet+`}`)
	send(world.Bob, send(world.Bob, "/repos/acme/ops/deployments", `{"ref":"main"`+quiet+`}`)+"/statuses", `{"state":"queued"}`)
}

// Deployments read back over REST (card 370): newest first,
// bob's first deployment to staging made inactive by alice's, the filters,
// one by its ID with its statuses, and a private repository's hidden.
func TestDeploymentReads(t *testing.T) { //nolint:funlen // one world of deployments, read part by part
	t.Parallel()
	f := newBase(t)
	tellDeployments(t, f)
	all, got := deploymentsOf(t, f, dana, world.RepoAPI, "")
	if want := "review-11/none production/in_progress staging/success staging/inactive"; strings.Join(got, " ") != want {
		t.Fatalf("deployments %q, want %q", got, want)
	}
	main := f.branchSHA(alice, "acme/api", "main")
	prod := all[1]
	for key, want := range map[string]any{
		"sha": main, "ref": "main", "task": "deploy:migrations", "description": "Release 7", "original_environment": "production",
		"transient_environment": false, "production_environment": true,
	} {
		if prod[key] != want {
			t.Errorf("production's %s is %v, want %v", key, prod[key], want)
		}
	}
	if payload, _ := prod["payload"].(map[string]any); payload["release"] != float64(7) {
		t.Errorf("payload %v", prod["payload"])
	}
	if u, _ := prod["creator"].(map[string]any); u["login"] != world.Alice {
		t.Errorf("creator %v", prod["creator"])
	}
	url := str(t, prod, "url")
	if !strings.HasSuffix(url, fmt.Sprintf("/repos/acme/api/deployments/%.0f", prod["id"])) || prod["statuses_url"] != url+"/statuses" || !strings.HasSuffix(str(t, prod, "repository_url"), "/repos/acme/api") {
		t.Errorf("URLs of %v", prod)
	}
	if prod["updated_at"] == prod["created_at"] {
		t.Errorf("a status didn't move updated_at: %v", prod)
	}
	// One without a payload has an empty object, and a transient one says so.
	review := all[0]
	if payload, ok := review["payload"].(map[string]any); !ok || len(payload) != 0 || review["transient_environment"] != true || review["production_environment"] != false || review["description"] != nil {
		t.Errorf("review deployment %v", review)
	}
	one := f.get(dana, fmt.Sprintf("/repos/acme/api/deployments/%.0f", prod["id"]))
	if one.Status != http.StatusOK || one.object(t)["node_id"] != prod["node_id"] {
		t.Errorf("by ID: %d %s", one.Status, one.Raw)
	}

	// The staging deployment alice made: in progress with a log, then successful with a page.
	statuses := f.get(dana, fmt.Sprintf("/repos/acme/api/deployments/%.0f/statuses", all[2]["id"])).list(t)
	if len(statuses) != 2 {
		t.Fatalf("statuses %v", statuses)
	}
	done, started := statuses[0], statuses[1]
	if done["state"] != "success" || done["environment_url"] != "https://staging.acme.test" || done["log_url"] != "" || done["target_url"] != "" || done["description"] != "" || done["environment"] != "staging" {
		t.Errorf("the success: %v", done)
	}
	if started["state"] != "in_progress" || started["log_url"] != "https://deploy.acme.test/runs/2" || started["target_url"] != started["log_url"] || started["environment_url"] != "" {
		t.Errorf("the start: %v", started)
	}
	if !strings.HasSuffix(str(t, done, "url"), fmt.Sprintf("/deployments/%.0f/statuses/%.0f", all[2]["id"], done["id"])) || done["deployment_url"] != all[2]["url"] {
		t.Errorf("URLs of %v", done)
	}
	byID := f.get(dana, fmt.Sprintf("/repos/acme/api/deployments/%.0f/statuses/%.0f", all[2]["id"], done["id"]))
	if byID.Status != http.StatusOK || byID.object(t)["node_id"] != done["node_id"] {
		t.Errorf("a status by ID: %d %s", byID.Status, byID.Raw)
	}
	// The inactive status that alice's success brought on is hers.
	inactive := f.get(dana, fmt.Sprintf("/repos/acme/api/deployments/%.0f/statuses", all[3]["id"])).list(t)
	if u, _ := inactive[0]["creator"].(map[string]any); len(inactive) != 2 || inactive[0]["state"] != "inactive" || u["login"] != world.Alice {
		t.Errorf("the first staging deployment's statuses: %v", inactive)
	}

	for query, want := range map[string]string{
		"?environment=staging":    "staging/success staging/inactive",
		"?task=deploy:migrations": "production/in_progress",
		"?ref=rework-routes":      "review-11/none",
		"?sha=" + main:            "production/in_progress staging/success staging/inactive",
		"?environment=nowhere":    "",
		"?per_page=1&page=2":      "production/in_progress",
	} {
		if _, got := deploymentsOf(t, f, dana, world.RepoAPI, query); strings.Join(got, " ") != want {
			t.Errorf("%s: %q, want %q", query, got, want)
		}
	}
	page := f.get(dana, "/repos/acme/api/deployments?per_page=1")
	if link := page.Header.Get("Link"); !strings.Contains(link, "/repositories/") || !strings.Contains(link, `/deployments?per_page=1&page=2>; rel="next"`) {
		t.Errorf("Link: %q", link)
	}

	// What isn't there, or is another's, is a 404, and so is a private repository to who can't see it.
	wantStatus(t, f.get(dana, "/repos/acme/api/deployments/1"), http.StatusNotFound, "Not Found")
	wantStatus(t, f.get(dana, fmt.Sprintf("/repos/acme/api/deployments/%.0f/statuses/%.0f", all[3]["id"], done["id"])), http.StatusNotFound, "Not Found")
	wantStatus(t, f.get(world.Erin, "/repos/acme/ops/deployments"), http.StatusNotFound, "Not Found")
	if _, got := deploymentsOf(t, f, dana, world.RepoOps, ""); strings.Join(got, " ") != "production/queued" {
		t.Errorf("acme/ops: %q", got)
	}
	wantStatus(t, f.get("", "/repos/acme/api/deployments"), http.StatusOK, "")
}

// Creating a deployment (card 370): GitHub's defaults, the commit's contexts
// verified, and each refusal appending nothing.
func TestCreateDeployment(t *testing.T) { //nolint:funlen // each default and each refusal of one operation
	t.Parallel()
	f := newBase(t)
	main, head := f.branchSHA(alice, "acme/api", "main"), statusHead(t, f)
	post := func(login, body string) reply {
		return f.send(http.MethodPost, login, "/repos/acme/api/deployments", body)
	}
	// main has no status and no check run, so nothing holds a deployment of it.
	r := post(alice, `{"ref":"main"}`)
	wantStatus(t, r, http.StatusCreated, "")
	d := r.object(t)
	for key, want := range map[string]any{
		"sha": main, "ref": "main", "task": "deploy", "environment": "production", "original_environment": "production", "description": "",
		"transient_environment": false, "production_environment": true,
	} {
		if d[key] != want {
			t.Errorf("a deployment by default: %s is %v, want %v", key, d[key], want)
		}
	}
	if payload, ok := d["payload"].(map[string]any); !ok || len(payload) != 0 || d["created_at"] != d["updated_at"] {
		t.Errorf("a deployment by default: %v", d)
	}
	r = post(alice, `{"ref":"`+main+`","environment":"qa","task":"deploy:assets","description":null,"payload":"{\"a\": 1}","transient_environment":true,"production_environment":true}`)
	wantStatus(t, r, http.StatusCreated, "")
	if d = r.object(t); d["ref"] != main || d["environment"] != "qa" || d["task"] != "deploy:assets" || d["description"] != nil || d["payload"] != `{"a": 1}` ||
		d["transient_environment"] != true || d["production_environment"] != true {
		t.Errorf("a deployment that says everything: %v", d)
	}

	// acme/api#3's head has ci/build passing and ci/lint failing: every
	// context is verified unless the request names some, or none. It is behind
	// main, which GitHub would first merge into it.
	var conflict reply
	twintest.WantNothingAppended(t, f.tw, func() { conflict = post(alice, `{"ref":"rework-config","auto_merge":false}`) })
	wantStatus(t, conflict, http.StatusConflict, "Conflict: Commit status checks failed for rework-config.")
	errs, _ := conflict.object(t)["errors"].([]any)
	if len(errs) != 1 {
		t.Fatalf("409: %s", conflict.Raw)
	}
	e, _ := errs[0].(map[string]any)
	if fmt.Sprint(e["contexts"]) != "[map[context:ci/build state:success] map[context:ci/lint state:failure]]" || e["resource"] != "Deployment" || e["field"] != "required_contexts" || e["code"] != "invalid" {
		t.Errorf("409's error: %v", e)
	}
	twintest.WantNothingAppended(t, f.tw, func() {
		conflict = post(alice, `{"ref":"rework-config","auto_merge":false,"required_contexts":["CI/Lint"]}`)
	})
	wantStatus(t, conflict, http.StatusConflict, "")
	wantStatus(t, post(alice, `{"ref":"rework-config","auto_merge":false,"required_contexts":["ci/build"]}`), http.StatusCreated, "")
	r = post(alice, `{"ref":"`+head+`","auto_merge":false,"required_contexts":[]}`)
	wantStatus(t, r, http.StatusCreated, "")
	if r.object(t)["sha"] != head {
		t.Errorf("a deployment of a SHA: %s", r.Raw)
	}

	// A commit that main has since left behind: GitHub would merge main into it.
	old := str(t, f.get(alice, "/repos/acme/api/commits?sha=main&per_page=2").list(t)[1], "sha")
	cases := []struct {
		name, login, body string
		status            int
	}{
		{"anonymous", "", `{"ref":"main"}`, http.StatusUnauthorized},
		{"the read-only App", world.AppBot, `{"ref":"main"}`, http.StatusForbidden},
		{"a reader of a public repository", dana, `{"ref":"main"}`, http.StatusNotImplemented},
		{"a ref that isn't there", alice, `{"ref":"nope"}`, http.StatusUnprocessableEntity},
		{"no ref", alice, `{}`, http.StatusUnprocessableEntity},
		{"a ref with its prefix", alice, `{"ref":"refs/heads/main"}`, http.StatusNotImplemented},
		{"an abbreviated SHA", alice, `{"ref":"` + main[:10] + `"}`, http.StatusNotImplemented},
		{"a commit behind main, to be merged", alice, `{"ref":"` + old + `","required_contexts":[]}`, http.StatusNotImplemented},
		{"a required context the commit hasn't", alice, `{"ref":"main","required_contexts":["ci/never"]}`, http.StatusNotImplemented},
		{"an empty environment", alice, `{"ref":"main","environment":""}`, http.StatusNotImplemented},
	}
	for _, c := range cases {
		var r reply
		twintest.WantNothingAppended(t, f.tw, func() { r = post(c.login, c.body) })
		if r.Status != c.status {
			t.Errorf("%s: %d, want %d: %s", c.name, r.Status, c.status, r.Raw)
		}
	}
	wantStatus(t, post(alice, `{"ref":"`+old+`","required_contexts":[],"auto_merge":false}`), http.StatusCreated, "")
	var hidden reply
	twintest.WantNothingAppended(t, f.tw, func() {
		hidden = f.send(http.MethodPost, dana, "/repos/acme/ops/deployments", `{"ref":"main"}`)
	})
	wantStatus(t, hidden, http.StatusNotFound, "Not Found")
}

// A deployment's statuses and its end (card 370): a status moves the
// deployment's environment and time, a success makes the earlier successful
// deployments to the environment inactive unless told not to, and only a
// deployment that isn't active is deleted while there are others.
func TestDeploymentStatusesAndDelete(t *testing.T) { //nolint:funlen // the life of a few deployments, step by step
	t.Parallel()
	f := newBase(t)
	deploy := func(body string) string {
		t.Helper()
		r := f.send(http.MethodPost, alice, "/repos/acme/api/deployments", body)
		wantStatus(t, r, http.StatusCreated, "")
		return fmt.Sprintf("/repos/acme/api/deployments/%.0f", r.object(t)["id"])
	}
	status := func(path, body string) map[string]any {
		t.Helper()
		r := f.send(http.MethodPost, world.Bob, path+"/statuses", body)
		wantStatus(t, r, http.StatusCreated, "")
		o := r.object(t)
		if r.Header.Get("Location") != o["url"] {
			t.Errorf("Location %q of %v", r.Header.Get("Location"), o["url"])
		}
		return o
	}
	latest := func(path string) string {
		t.Helper()
		all := f.get(alice, path+"/statuses").list(t)
		if len(all) == 0 {
			return "none"
		}
		return str(t, all[0], "state")
	}
	first := deploy(`{"ref":"main","environment":"qa"}`)
	st := status(first, `{"state":"success","description":"Done","log_url":"https://deploy.test/1","target_url":"https://deploy.test/old","environment_url":"https://qa.test"}`)
	if st["description"] != "Done" || st["log_url"] != "https://deploy.test/1" || st["target_url"] != "https://deploy.test/1" || st["environment_url"] != "https://qa.test" || st["environment"] != "qa" {
		t.Errorf("a status: %v", st)
	}
	if u, _ := st["creator"].(map[string]any); u["login"] != world.Bob {
		t.Errorf("creator %v", st["creator"])
	}
	// A second deployment's success with auto_inactive off leaves the first as it is; the next one's doesn't.
	second := deploy(`{"ref":"main","environment":"qa"}`)
	status(second, `{"state":"success","auto_inactive":false}`)
	if latest(first) != "success" {
		t.Errorf("auto_inactive off: the first is %s", latest(first))
	}
	third := deploy(`{"ref":"main","environment":"qa"}`)
	for _, state := range []string{"queued", "in_progress", "pending", "failure", "error"} {
		status(third, `{"state":"`+state+`"}`)
	}
	if latest(first) != "success" || latest(second) != "success" {
		t.Errorf("before the third succeeds: %s %s", latest(first), latest(second))
	}
	status(third, `{"state":"success"}`)
	if latest(first) != "inactive" || latest(second) != "inactive" || latest(third) != "success" {
		t.Errorf("after the third succeeds: %s %s %s", latest(first), latest(second), latest(third))
	}
	// A production deployment, and a transient one, stay as they are.
	prod, review := deploy(`{"ref":"main","environment":"live","production_environment":true}`), deploy(`{"ref":"main","environment":"live","transient_environment":true}`)
	status(prod, `{"state":"success"}`)
	status(review, `{"state":"success"}`)
	status(deploy(`{"ref":"main","environment":"live"}`), `{"state":"success"}`)
	if latest(prod) != "success" || latest(review) != "success" {
		t.Errorf("a production and a transient deployment: %s %s", latest(prod), latest(review))
	}
	// A status may rename the environment, for the statuses after it too.
	moved := status(third, `{"state":"success","environment":"qa-2"}`)
	again := status(third, `{"state":"in_progress"}`)
	d := f.get(alice, third).object(t)
	if moved["environment"] != "qa-2" || again["environment"] != "qa-2" || d["environment"] != "qa-2" || d["original_environment"] != "qa" || d["updated_at"] != again["created_at"] {
		t.Errorf("renamed: %v %v %v", moved, again, d)
	}

	refused := []struct {
		name, login, path, body string
		status                  int
	}{
		{"anonymous", "", third, `{"state":"success"}`, http.StatusUnauthorized},
		{"the read-only App", world.AppBot, third, `{"state":"success"}`, http.StatusForbidden},
		{"a reader", dana, third, `{"state":"success"}`, http.StatusNotImplemented},
		{"no deployment", world.Bob, "/repos/acme/api/deployments/1", `{"state":"success"}`, http.StatusNotFound},
		{"no state", world.Bob, third, `{}`, http.StatusUnprocessableEntity},
		{"a long description", world.Bob, third, `{"state":"success","description":"` + strings.Repeat("x", 141) + `"}`, http.StatusNotImplemented},
	}
	for _, c := range refused {
		var r reply
		twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPost, c.login, c.path+"/statuses", c.body) })
		if r.Status != c.status {
			t.Errorf("%s: %d, want %d: %s", c.name, r.Status, c.status, r.Raw)
		}
	}

	// Deleting: an active one is refused, one without a status isn't modelled, an inactive one goes.
	var r reply
	status(third, `{"state":"success"}`)
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodDelete, alice, prod, "") })
	wantStatus(t, r, http.StatusUnprocessableEntity, "Validation Failed")
	if errs, _ := r.object(t)["errors"].([]any); len(errs) != 1 || errs[0] != msgDeploymentActive {
		t.Errorf("422: %s", r.Raw)
	}
	fresh := deploy(`{"ref":"main","environment":"qa"}`)
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodDelete, alice, fresh, "") })
	wantStatus(t, r, http.StatusNotImplemented, "")
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodDelete, dana, first, "") })
	wantStatus(t, r, http.StatusNotImplemented, "")
	wantStatus(t, f.send(http.MethodDelete, alice, first, ""), http.StatusNoContent, "")
	wantStatus(t, f.get(alice, first), http.StatusNotFound, "Not Found")
	wantStatus(t, f.get(alice, first+"/statuses"), http.StatusNotFound, "Not Found")
	wantStatus(t, f.send(http.MethodDelete, alice, first, ""), http.StatusNotFound, "Not Found")
}

// An App's installation with deployments write may deploy and report, as its
// bot; one without may not (card 370).
func TestAppDeploys(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("owen", orgdomain.AppRegistered{Slug: "shipit", Name: "Ship it", Owner: "acme"}),
		eventlog.By("owen", orgdomain.AppInstalled{App: "shipit", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"deployments": "write", "metadata": "read"}}),
		eventlog.By("twin", orgdomain.TokenIssued{Token: "ship-token", Login: "shipit[bot]"}))
	r := f.send(http.MethodPost, "token:ship-token", "/repos/acme/ops/deployments", `{"ref":"main","environment":"qa"}`)
	wantStatus(t, r, http.StatusCreated, "")
	d := r.object(t)
	if u, _ := d["creator"].(map[string]any); u["login"] != "shipit[bot]" || u["type"] != "Bot" {
		t.Errorf("an App's deployment: %v", d)
	}
	path := fmt.Sprintf("/repos/acme/ops/deployments/%.0f", d["id"])
	wantStatus(t, f.send(http.MethodPost, "token:ship-token", path+"/statuses", `{"state":"failure"}`), http.StatusCreated, "")
	wantStatus(t, f.get("token:ship-token", path+"/statuses"), http.StatusOK, "")
	// The CI App has statuses and checks, and no deployments.
	var refused reply
	twintest.WantNothingAppended(t, f.tw, func() {
		refused = f.send(http.MethodPost, "token:"+world.CIAppToken, "/repos/acme/api/deployments", `{"ref":"main"}`)
	})
	wantStatus(t, refused, http.StatusForbidden, "Resource not accessible by integration")
	wantStatus(t, f.get("token:"+world.CIAppToken, "/repos/acme/ops/deployments"), http.StatusForbidden, "Resource not accessible by integration")
}
