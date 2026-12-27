package server

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const botCI = `name: CI
run-name: "${{ inputs.suite }} for #${{ inputs.pull }} by ${{ github.actor }}"
on:
  workflow_dispatch:
    inputs:
      pull: {type: number, required: true}
      suite: {type: choice, options: [quick, full], default: quick}
      report: {type: boolean, default: true}
jobs:
  test: {runs-on: [self-hosted, arm64], steps: [{run: make test}]}
  report: {runs-on: [self-hosted, arm64], needs: test, if: inputs.report, steps: [{run: make report}]}
`

const botDeploy = `name: Deploy
run-name: deploy ${{ github.event.client_payload.sha || inputs.sha }}
on:
  repository_dispatch: {types: [deploy]}
  workflow_dispatch: {inputs: {sha: {required: true}}}
jobs: {ship: {runs-on: x, steps: [{run: make ship}]}}
`

// TestBotStartsCI: a bot, an App with nothing but its installation's token, hears of a pull
// request, starts CI on its head by a workflow_dispatch, and knows the run by the answer. It
// is told of the dispatch, then of the run and of each job, by the run's ID, and reads how it
// ended, while a runner that is a program of its own runs the jobs. A job then starts a
// deployment with its own token, by either dispatch. The
// repository's own webhook hears of the runs, and not of the dispatches. The log saved loads
// as the same world.
//
// Documented: what the two operations answer, whose file and which commit a run has, that a
// job's token starts runs by these alone, and who can subscribe to the webhooks. Believed:
// their order, and a run's title. No recording.
// https://docs.github.com/en/rest/actions/workflows#create-a-workflow-dispatch-event
// https://docs.github.com/en/rest/repos/repos#create-a-repository-dispatch-event
// https://docs.github.com/en/actions/concepts/security/github_token
func TestBotStartsCI(t *testing.T) { //nolint:funlen,cyclop // one story, step by step
	t.Parallel()
	app := newHookApp(t)
	w, err := world.AppReviewer(app.srv.URL + "/bot")
	if err != nil {
		t.Fatal(err)
	}
	seed, err := w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	clk, err := clock.NewStep(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	blobs := newLogStore(t, t.TempDir())
	f := serveTwin(t, "", seed, twin.Config{Clock: clk, Blobs: blobs})
	covers(t, f, `"ledger"`, "actions")
	permissions := `{"actions":"write","checks":"write","contents":"write","metadata":"read","pull_requests":"write"}`
	tell(t, f, ownerEvent("app_permissions_changed", `{"app":"reviewer","permissions":`+permissions+`}`))
	tell(t, f, ownerEvent("app_installation_changed", `{"app":"reviewer","org":"acme","repository_selection":"selected","repositories":["ledger"],"permissions":`+permissions+`}`))
	tell(t, f, ownerEvent("app_webhook_changed", `{"app":"reviewer","events":["pull_request","workflow_dispatch","repository_dispatch","workflow_job","workflow_run"]}`))
	bot := issuerOn(t, f).Token(world.Reviewer, world.Org, apptest.Ask{}).Token
	runner := &aRunner{app: app, origin: f.srv.URL, token: bot, labels: []string{"self-hosted", "arm64"}}
	deliver(t, f, "")
	app.on(runner.hears)
	j := jobTokens{t, f}
	alice, owner := world.Token(world.Alice), world.Token(world.Owner)
	j.call(owner, http.MethodPost, ledgerAPI+"/hooks", `{"config":{"url":"http://127.0.0.1:9/","content_type":"json"},"events":["*"]}`, http.StatusCreated)
	put := func(token, branch, file, text string) {
		t.Helper()
		j.call(token, http.MethodPut, ledgerAPI+"/contents/"+file, fmt.Sprintf(`{"message":"Add %s","branch":%q,"content":%q}`, file, branch, base64.StdEncoding.EncodeToString([]byte(text))), http.StatusCreated)
	}
	put(alice, "main", ".github/workflows/ci.yml", botCI)
	put(alice, "main", ".github/workflows/deploy.yml", botDeploy)
	j.call(alice, http.MethodPost, ledgerAPI+"/git/refs", fmt.Sprintf(`{"ref":"refs/heads/fix","sha":%q}`, j.head(world.RepoLedger, "main")), http.StatusCreated)
	put(alice, "fix", "fix.txt", "x")
	began := f.twin.Status().Seq
	pull := j.call(alice, http.MethodPost, ledgerAPI+"/pulls", `{"title":"Fix it","head":"fix","base":"main"}`, http.StatusCreated)
	number := fmt.Sprintf("%.0f", pull["number"])

	// owed are the deliveries since an event, as `event action`, to the App or to the
	// repository's own webhook, and their bodies.
	owed := func(app bool, since int64) (names []string, bodies map[string]map[string]any) {
		t.Helper()
		bodies = map[string]map[string]any{}
		for _, d := range owedAfter(t, f, since) {
			if (d.App != "") != app || d.Event == "check_run" { // each App hears of the jobs' checks too
				continue
			}
			name := strings.TrimSpace(d.Event + " " + d.Action)
			if d.State == "withheld" {
				t.Errorf("%s is withheld: %s", name, d.Reason)
				continue
			}
			names, bodies[name] = append(names, name), decodeBody(t, d)
		}
		return names, bodies
	}
	if names, _ := owed(true, began); !slices.Equal(names, []string{"pull_request opened"}) {
		t.Fatalf("no workflow is for a pull request, and the bot hears of %q", names)
	}

	began = f.twin.Status().Seq
	made := j.call(bot, http.MethodPost, ledgerAPI+"/actions/workflows/ci.yml/dispatches", `{"ref":"fix","return_run_details":true,"inputs":{"pull":"`+number+`"}}`, http.StatusOK)
	names, bodies := owed(true, began)
	if want := []string{"workflow_dispatch", "workflow_run requested", "workflow_job queued"}; !slices.Equal(names, want) {
		t.Errorf("the bot is told %q, want %q", names, want)
	}
	told := bodies["workflow_dispatch"]
	if got := fmt.Sprint(told["ref"], " ", told["workflow"], " ", told["inputs"], " ", asObject(told["sender"])["login"]); got != "refs/heads/fix .github/workflows/ci.yml map[pull:"+number+" report:true suite:quick] reviewer[bot]" {
		t.Errorf("workflow_dispatch says %s", got)
	}
	if asObject(bodies["workflow_run requested"]["workflow_run"])["id"] != made["workflow_run_id"] {
		t.Errorf("another run than %v", made)
	}
	if names, _ := owed(false, began); slices.Contains(names, "workflow_dispatch") || !slices.Contains(names, "workflow_run requested") {
		t.Errorf("a repository's own webhook is told %q", names)
	}
	deliver(t, f, "")
	path := fmt.Sprintf("%s/actions/runs/%.0f", ledgerAPI, made["workflow_run_id"])
	run := j.call(bot, http.MethodGet, path, "", http.StatusOK)
	if got := fmt.Sprint(run["display_title"], ": ", run["conclusion"], " at ", run["head_sha"]); got != "quick for #"+number+" by reviewer[bot]: success at "+j.head(world.RepoLedger, "fix") {
		t.Errorf("the run is %s", got)
	}
	if want := []string{"test success", "report success"}; !slices.Equal(runner.took, want) {
		t.Errorf("the runner ran %q", runner.took)
	}
	if r := f.query(bot, `{ repository(owner: "acme", name: "ledger") { pullRequest(number: `+number+`) { commits(last: 1) { nodes { commit { checkSuites(first: 5) { nodes { conclusion branch { name } workflowRun { event databaseId workflow { name } } } } } } } } } }`); !strings.Contains(r.body,
		fmt.Sprintf(`"conclusion":"SUCCESS","branch":{"name":"fix"},"workflowRun":{"event":"workflow_dispatch","databaseId":%.0f,"workflow":{"name":"CI"}}`, made["workflow_run_id"])) {
		t.Errorf("over GraphQL: %s", r.body)
	}

	// A job of its own deploys: either dispatch starts a run, though a job's token did it.
	id := j.run(world.Alice, world.RepoLedger, "workflow_dispatch", j.head(world.RepoLedger, "main"), "main", `,"permissions":{"actions":"write","contents":"write"}`)
	token := j.starts(world.RepoLedger, id).Token
	began = f.twin.Status().Seq
	j.call(token, http.MethodPost, ledgerAPI+"/dispatches", `{"event_type":"deploy","client_payload":{"sha":"abc"}}`, http.StatusNoContent)
	j.call(token, http.MethodPost, ledgerAPI+"/actions/workflows/deploy.yml/dispatches", `{"ref":"main","inputs":{"sha":"def"}}`, http.StatusNoContent)
	names, bodies = owed(true, began)
	started := []string{"workflow_run requested", "workflow_job queued"}
	if want := slices.Concat([]string{"repository_dispatch deploy"}, started, []string{"workflow_dispatch"}, started); !slices.Equal(names, want) {
		t.Errorf("the bot is told %q, want %q", names, want)
	}
	if told := bodies["repository_dispatch deploy"]; told["branch"] != "main" || asObject(told["client_payload"])["sha"] != "abc" || asObject(told["sender"])["login"] != actionsBot {
		t.Errorf("repository_dispatch says %v", told)
	}
	titles := make([]string, 0, 2)
	for _, r := range list(j.call(alice, http.MethodGet, ledgerAPI+"/actions/runs?per_page=2", "", http.StatusOK)["workflow_runs"]) {
		r := asObject(r)
		titles = append(titles, fmt.Sprint(r["event"], " ", r["display_title"], " by ", asObject(r["actor"])["login"]))
	}
	if want := []string{"workflow_dispatch deploy def by " + actionsBot, "repository_dispatch deploy abc by " + actionsBot}; !slices.Equal(titles, want) {
		t.Errorf("the job started %q, want %q", titles, want)
	}
	weak := j.starts(world.RepoLedger, j.run(world.Alice, world.RepoLedger, "push", j.head(world.RepoLedger, "main"), "main", `,"permissions":{"contents":"read"}`)).Token
	j.call(weak, http.MethodPost, ledgerAPI+"/dispatches", `{"event_type":"deploy"}`, http.StatusForbidden)
	j.call(weak, http.MethodPost, ledgerAPI+"/actions/workflows/deploy.yml/dispatches", `{"ref":"main","inputs":{"sha":"def"}}`, http.StatusForbidden)

	saved := f.do(http.MethodGet, "/_twin/events", "", "").body
	clk, err = clock.NewStep(clk.Now(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	again, err := twintest.Seeded(twin.Config{Clock: clk, Rand: rng.New(1), Blobs: blobs}, []byte(saved))
	if err != nil {
		t.Fatal(err)
	}
	var same strings.Builder
	if err := errors.Join(again.Save(&same), again.Close()); err != nil || same.String() != saved {
		t.Errorf("the saved log loads as another (%v)", err)
	}
}

// TestDispatchesToOtherApps: an App without contents: read hears of neither dispatch, though
// it is subscribed, and one that is told of a workflow without inputs is told null, and of no
// client_payload null (the schemas allow both; which it is, believed).
func TestDispatchesToOtherApps(t *testing.T) {
	t.Parallel()
	h := newActionsHook(t)
	h.rest(world.Alice, http.MethodPut, ledgerAPI+"/contents/.github/workflows/a.yml", `{"message":"Add","branch":"main","content":"`+
		base64.StdEncoding.EncodeToString([]byte("on: [workflow_dispatch, repository_dispatch]\njobs: {a: {runs-on: x, steps: [{run: a}]}}\n"))+`"}`)
	tell(t, h.f, ownerEvent("app_webhook_changed", `{"app":"reviewer","events":["workflow_dispatch","repository_dispatch"]}`))
	sends := func() {
		h.rest(world.Alice, http.MethodPost, ledgerAPI+"/actions/workflows/a.yml/dispatches", `{"ref":"main","inputs":{}}`)
		h.rest(world.Alice, http.MethodPost, ledgerAPI+"/dispatches", `{"event_type":"any thing"}`)
	}
	got := ofEvents(h.told(world.Reviewer, sends), eventSet("workflow_dispatch", "repository_dispatch"))
	if want := []string{"workflow_dispatch ", "repository_dispatch any thing"}; !slices.Equal(shown(got), want) {
		t.Fatalf("owed %q, want %q", shown(got), want)
	}
	for i, member := range []string{"inputs", "client_payload"} {
		if v, there := decodeBody(t, got[i])[member]; !there || v != nil {
			t.Errorf("%s is %v (%t)", member, v, there)
		}
	}
	tell(t, h.f, ownerEvent("app_installation_changed", `{"app":"reviewer","org":"acme","repository_selection":"selected","repositories":["ledger"],"permissions":{"actions":"read","metadata":"read"}}`))
	if got := ofEvents(h.told(world.Reviewer, sends), eventSet("workflow_dispatch", "repository_dispatch")); len(got) != 0 {
		t.Errorf("without contents: read it is owed %q", shown(got))
	}
}

// TestDispatchedChecksAreNotRequired: isRequired, which gh pr checks asks, agrees with the
// merge gate on a job that was dispatched: it isn't required, though it has the name and
// passed. The pull request's own is, and stays so by its name once a newer run is there,
// which the gate then reads. A dispatched run that waits for its group is
// in the answer, `pending`.
func TestDispatchedChecksAreNotRequired(t *testing.T) { //nolint:funlen // one commit, step by step
	t.Parallel()
	j := newJobTokens(t, world.BaseJSONL(), jobTokensStart())
	alice, owner := world.Token(world.Alice), world.Token(world.Owner)
	const api = "/repos/" + world.RepoAPI
	branch := func(name, from string) {
		t.Helper()
		j.call(owner, http.MethodPost, api+"/git/refs", fmt.Sprintf(`{"ref":"refs/heads/%s","sha":%q}`, name, j.head(world.RepoAPI, from)), http.StatusCreated)
	}
	branch("ruled", "main")
	j.call(owner, http.MethodPost, api+"/rulesets", `{"name":"build","enforcement":"active","conditions":{"ref_name":{"include":["refs/heads/ruled"],"exclude":[]}},"rules":[
		{"type":"required_status_checks","parameters":{"strict_required_status_checks_policy":false,"required_status_checks":[{"context":"build"}]}}]}`, http.StatusCreated)
	branch("change", "main")
	text := "name: Lane\non: {pull_request: , workflow_dispatch: }\nconcurrency: {group: 'lane-${{ github.event_name }}'}\njobs: {build: {runs-on: x, steps: [{run: make}]}}\n"
	j.call(alice, http.MethodPut, api+"/contents/.github/workflows/lane.yml", fmt.Sprintf(`{"message":"Add","branch":"change","content":%q}`, base64.StdEncoding.EncodeToString([]byte(text))), http.StatusCreated)
	number := j.call(alice, http.MethodPost, api+"/pulls", `{"title":"Change","head":"change","base":"ruled"}`, http.StatusCreated)["number"]
	want := func(when, state string, want ...string) {
		t.Helper()
		var out struct {
			Data struct {
				Repository struct {
					PullRequest struct {
						MergeStateStatus string
						Commits          struct {
							Nodes []struct {
								Commit struct {
									StatusCheckRollup struct {
										Contexts struct {
											Nodes []struct {
												Status, Conclusion string
												IsRequired         bool
												CheckSuite         struct{ WorkflowRun struct{ Event string } }
											}
										}
									}
								}
							}
						}
					}
				}
			}
		}
		readerDecode(t, j.f.query(alice, fmt.Sprintf(`{ repository(owner: "acme", name: "api") { pullRequest(number: %.0f) { mergeStateStatus commits(last: 1) { nodes { commit { statusCheckRollup { contexts(first: 20) { nodes { ... on CheckRun { status conclusion isRequired(pullRequestNumber: %[1]v) checkSuite { workflowRun { event } } } } } } } } } } } }`, number)), http.StatusOK, &out)
		pull := out.Data.Repository.PullRequest
		contexts := pull.Commits.Nodes[0].Commit.StatusCheckRollup.Contexts.Nodes
		got := make([]string, 0, len(contexts))
		for _, c := range contexts {
			got = append(got, fmt.Sprintf("%s %s%s %t", c.CheckSuite.WorkflowRun.Event, c.Status, c.Conclusion, c.IsRequired))
		}
		slices.Sort(got)
		if !slices.Equal(got, want) || pull.MergeStateStatus != state {
			t.Errorf("%s: %s %q, want %s %q", when, pull.MergeStateStatus, got, state, want)
		}
	}
	jobOf := func(run any) int64 {
		t.Helper()
		return int64(child(t, j.call(alice, http.MethodGet, fmt.Sprintf("%s/actions/runs/%.0f/jobs", api, run), "", http.StatusOK), "jobs")["id"].(float64)) //nolint:forcetypeassert // a test's
	}
	passes := func(run any) { t.Helper(); j.report(world.RepoAPI, jobOf(run), `"conclusion":"success",`+jobRunner) }
	own := child(t, j.call(alice, http.MethodGet, api+"/actions/runs?event=pull_request&branch=change", "", http.StatusOK), "workflow_runs")["id"]
	want("opened", "BLOCKED", "pull_request QUEUED true")
	asks := func() any {
		t.Helper()
		return j.call(alice, http.MethodPost, api+"/actions/workflows/lane.yml/dispatches", `{"ref":"change","return_run_details":true}`, http.StatusOK)["workflow_run_id"]
	}
	first, second := asks(), asks()
	if run := j.call(alice, http.MethodGet, fmt.Sprintf("%s/actions/runs/%.0f", api, second), "", http.StatusOK); run["status"] != "pending" {
		t.Errorf("the run that waits is %v", run["status"])
	}
	want("two dispatched", "BLOCKED", "pull_request QUEUED true", "workflow_dispatch PENDING false", "workflow_dispatch QUEUED false")
	passes(first)
	want("one passed", "BLOCKED", "pull_request QUEUED true", "workflow_dispatch COMPLETEDSUCCESS false", "workflow_dispatch QUEUED false")
	passes(second)
	passes(own)
	want("its own passed", "CLEAN", "pull_request COMPLETEDSUCCESS true", "workflow_dispatch COMPLETEDSUCCESS false", "workflow_dispatch COMPLETEDSUCCESS false")
	tell(t, j.f, fmt.Sprintf(`{"actor":"alice","type":"workflow_run_requested","payload":{"repo":%q,"path":".github/workflows/lane.yml","name":"Lane","event":"push","sha":%q,"branch":"change","title":"Newer","jobs":[%s]}}`,
		world.RepoAPI, j.head(world.RepoAPI, "change"), job("build", "")))
	want("a newer one is there", "BLOCKED", "pull_request COMPLETEDSUCCESS true", "push QUEUED true", "workflow_dispatch COMPLETEDSUCCESS false", "workflow_dispatch COMPLETEDSUCCESS false")
}
