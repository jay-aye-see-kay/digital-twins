package main

import (
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// savedLog is the twin's log as it would save it.
func (g *ghViewer) savedLog() string {
	g.t.Helper()
	req, err := http.NewRequestWithContext(g.t.Context(), http.MethodGet, "http://"+g.addr+"/__control/events", nil)
	if err != nil {
		g.t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		g.t.Fatal(err)
	}
	defer res.Body.Close() //nolint:errcheck // a test's response body
	b, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != http.StatusOK {
		g.t.Fatalf("the saved log: %d %v", res.StatusCode, err)
	}
	return string(b)
}

// TestConsumerConfiguresActionsWithGh drives the real CLI against a local twin: `gh
// variable set`, `list`, `get` and `delete`, and `gh secret set`, `list` and `delete`, of a
// repository and of an organisation. gh seals a secret with the key that the twin gives it,
// and the twin has the value that gh was told, and shows it to nobody. A workflow that reads
// the variable in a job's `if` runs the job or skips it.
//
// Sources: https://cli.github.com/manual/gh_variable_set and
// https://cli.github.com/manual/gh_secret_set. Nothing is captured.
func TestConsumerConfiguresActionsWithGh(t *testing.T) { //nolint:funlen // one repository and its organisation, command by command
	t.Parallel()
	gh, git := ghTools(t)
	addr, stderr, stop := runInBackground(t, "--seed-file", "../../internal/world/base.jsonl", "--clock-step", "0")
	t.Cleanup(func() {
		if err := stop(); err != nil {
			t.Errorf("the twin: %v\n%s", err, stderr)
		}
	})
	issueGhTokens(t, addr)
	alice := newGhViewer(t, gh, git, addr, world.Viewer{Login: world.Alice})
	owner := newGhViewer(t, gh, git, addr, world.Viewer{Login: world.Owner})
	names := func(g *ghViewer, what string, where ...string) string {
		g.t.Helper()
		out, errOut, err := g.run(gh, append([]string{what, "list", "--json", "name", "--jq", ".[].name"}, where...)...)
		if err != nil {
			g.t.Fatalf("gh %s list %v: %v\n%s", what, where, err, errOut)
		}
		return strings.Join(strings.Fields(out), " ")
	}
	in := []string{"-R", world.RepoAPI}

	// A repository's variable: made, then set again, which gh does by the 409 of the first.
	ghCase{args: append([]string{"variable", "set", "deploy", "--body", "true"}, in...)}.verify(alice)
	ghCase{args: append([]string{"variable", "set", "REGION", "--body", "eu"}, in...)}.verify(alice)
	ghCase{args: append([]string{"variable", "set", "DEPLOY", "--body", "false"}, in...)}.verify(alice)
	ghCase{args: append([]string{"variable", "get", "DEPLOY"}, in...), check: func(g *ghViewer, out string) {
		equal(g, "the variable that was set twice", strings.TrimSpace(out), "false")
	}}.verify(alice)
	equal(alice, "the repository's variables", names(alice, "variable", in...), "DEPLOY REGION")
	ghCase{args: append([]string{"variable", "set", "GITHUB_X", "--body", "x"}, in...), fails: "Variable names must not start with GITHUB_."}.verify(alice)

	// A workflow that reads it: the job that hangs on DEPLOY is skipped, and runs once it is true.
	const file = "name: Ship\non: push\njobs:\n  ship: {if: \"vars.DEPLOY == 'true'\", runs-on: x, steps: [{run: make}]}\n  tell: {runs-on: x, steps: [{run: \"echo ${{ vars.REGION }}\"}]}\n"
	conclusions := func() string {
		t.Helper()
		var runs struct {
			WorkflowRuns []struct{ ID int64 } `json:"workflow_runs"`
		}
		alice.restJSON("/repos/"+world.RepoAPI+"/actions/workflows/ship.yml/runs?per_page=1", &runs)
		if len(runs.WorkflowRuns) != 1 {
			t.Fatalf("the workflow's runs: %+v", runs)
		}
		var jobs struct {
			Jobs []struct {
				Name, Status string
				Conclusion   *string
			}
		}
		alice.restJSON(fmt.Sprintf("/repos/%s/actions/runs/%d/jobs", world.RepoAPI, runs.WorkflowRuns[0].ID), &jobs)
		out := make([]string, 0, len(jobs.Jobs))
		for _, j := range jobs.Jobs {
			if j.Conclusion != nil {
				j.Status = *j.Conclusion
			}
			out = append(out, j.Name+" "+j.Status)
		}
		return strings.Join(out, ", ")
	}
	push := func(path, text string) {
		t.Helper()
		alice.postFixture("/__control/events", http.StatusOK, fmt.Sprintf(`{"actor":"owen","type":"file_committed","payload":{"repo":%q,"branch":"main","path":%q,"message":"Add","content_base64":%q}}`,
			world.RepoAPI, path, base64.StdEncoding.EncodeToString([]byte(text))))
	}
	push(".github/workflows/ship.yml", file)
	equal(alice, "the jobs with DEPLOY false", conclusions(), "ship skipped, tell queued")
	ghCase{args: append([]string{"variable", "set", "DEPLOY", "--body", "true"}, in...)}.verify(alice)
	push("more.txt", "more\n")
	equal(alice, "the jobs with DEPLOY true", conclusions(), "ship queued, tell queued")
	ghCase{args: append([]string{"variable", "delete", "REGION"}, in...)}.verify(alice)
	equal(alice, "the repository's variables", names(alice, "variable", in...), "DEPLOY")

	// A repository's secret: gh reads the key, seals the value, and sends it.
	ghCase{args: append([]string{"secret", "set", "deploy_key", "--body", "hunter2"}, in...)}.verify(alice)
	ghCase{args: append([]string{"secret", "set", "DEPLOY_KEY", "--body", "correct horse"}, in...)}.verify(alice)
	alice.stdin = "from standard input\n"
	ghCase{args: append([]string{"secret", "set", "NPM_TOKEN"}, in...)}.verify(alice)
	equal(alice, "the repository's secrets", names(alice, "secret", in...), "DEPLOY_KEY NPM_TOKEN")
	ghCase{args: append([]string{"secret", "delete", "NPM_TOKEN"}, in...)}.verify(alice)
	equal(alice, "the repository's secrets", names(alice, "secret", in...), "DEPLOY_KEY")

	// The organisation's, by its owner: for all, and for selected repositories by name.
	ghCase{args: []string{"variable", "set", "TIER", "--org", world.Org, "--visibility", "all", "--body", "1"}}.verify(owner)
	ghCase{args: []string{"variable", "set", "LANE", "--org", world.Org, "--repos", "api", "--body", "fast"}}.verify(owner)
	ghCase{args: []string{"secret", "set", "ORG_TOKEN", "--org", world.Org, "--visibility", "private", "--body", "s3cret"}}.verify(owner)
	ghCase{args: []string{"secret", "set", "PICKED", "--org", world.Org, "--repos", "api", "--body", "p1cked"}}.verify(owner)
	equal(owner, "the organisation's variables", names(owner, "variable", "--org", world.Org), "LANE TIER")
	equal(owner, "the organisation's secrets", names(owner, "secret", "--org", world.Org), "ORG_TOKEN PICKED")
	ghCase{args: []string{"variable", "get", "LANE", "--org", world.Org, "--json", "visibility", "--jq", ".visibility"}, check: func(g *ghViewer, out string) {
		equal(g, "the visibility of a variable set with --repos", strings.TrimSpace(out), "selected")
	}}.verify(owner)
	ghCase{args: []string{"secret", "set", "X", "--org", world.Org, "--body", "x"}, fails: "HTTP 404"}.verify(alice)

	// The twin has what gh was told, in its log alone: no answer of the API has it.
	log := owner.savedLog()
	for _, want := range []string{
		`"type":"actions_secret_set","payload":{"repo":"acme/api","name":"deploy_key","value":"hunter2"}`,
		`"payload":{"repo":"acme/api","name":"DEPLOY_KEY","value":"correct horse"}`,
		`"payload":{"repo":"acme/api","name":"NPM_TOKEN","value":"from standard input"}`,
		`"payload":{"org":"acme","name":"ORG_TOKEN","value":"s3cret","visibility":"private"}`,
		`"payload":{"org":"acme","name":"PICKED","value":"p1cked","visibility":"selected","selected_repositories":["acme/api"]}`,
		`"payload":{"org":"acme","name":"LANE","value":"fast","visibility":"selected","selected_repositories":["acme/api"]}`,
	} {
		if !strings.Contains(log, want) {
			t.Errorf("the log lacks %s", want)
		}
	}
	for _, path := range []string{"/repos/" + world.RepoAPI + "/actions/secrets", "/repos/" + world.RepoAPI + "/actions/secrets/DEPLOY_KEY", "/orgs/" + world.Org + "/actions/secrets", "/repos/" + world.RepoAPI + "/actions/organization-secrets"} {
		if status, body := owner.rest(path, ""); status != http.StatusOK || strings.Contains(string(body), "correct horse") || strings.Contains(string(body), "s3cret") || strings.Contains(string(body), "p1cked") {
			t.Errorf("GET %s: %d %s", path, status, body)
		}
	}
}
