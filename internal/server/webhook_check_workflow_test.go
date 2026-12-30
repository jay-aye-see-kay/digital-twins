package server

import (
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/appkey"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const (
	checkRuns   = ledgerAPI + "/check-runs"
	checkSuites = ledgerAPI + "/check-suites"

	builderApp = "builder" // writes checks, and subscribed to nothing
	watcherApp = "watcher" // reads checks, and subscribed to them
)

// checkHooks is acme/ledger with three Apps on it that hear of checks: the
// reviewer, builder and watcher.
type checkHooks struct {
	*pullHooks
	builder string // its installation's token
}

func newCheckHooks(t *testing.T, hookURL string) *checkHooks {
	t.Helper()
	h := newPullHooks(t, hookURL)
	for _, app := range []struct{ slug, permissions, events string }{
		{builderApp, `{"checks":"write","metadata":"read"}`, `[]`},
		{watcherApp, `{"checks":"read","metadata":"read"}`, `["check_run","check_suite"]`},
	} {
		h.f.tell(eventlog.By("owen", orgdomain.AppRegistered{Slug: app.slug, Name: app.slug, Owner: "acme", ClientID: world.WriterClientID(app.slug), URL: "https://acme.test/" + app.slug, PublicKey: appkey.PublicPEM(appkey.For(app.slug)), Permissions: twintest.JSON[map[string]string](t, app.permissions), Webhook: &orgdomain.Webhook{URL: hookURL, ContentType: orgdomain.HookJSON, Secret: world.ReviewerHookSecret}, Events: twintest.JSON[[]string](t, app.events)}))
		h.f.tell(eventlog.By("owen", orgdomain.AppInstalled{App: app.slug, Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{"ledger"}, Permissions: twintest.JSON[map[string]string](t, app.permissions)}))
	}
	return &checkHooks{pullHooks: h, builder: issuerOn(t, h.f).Token(builderApp, world.Org, apptest.Ask{}).Token}
}

// as sends a request with a token and is its answer's object.
func (h *checkHooks) as(token, method, path, body string) map[string]any {
	h.t.Helper()
	var out map[string]any
	r := h.f.do(method, path, token, body)
	want := http.StatusOK
	if method == http.MethodPost {
		want = http.StatusCreated
	}
	readerDecode(h.t, r, want, &out)
	return out
}

func (h *checkHooks) run(token, body string) string {
	h.t.Helper()
	return idOf(h.as(token, http.MethodPost, checkRuns, body))
}

// press has bob press a run's button, which only github.com has.
func (h *checkHooks) press(run, identifier string) {
	h.t.Helper()
	h.f.tell(eventlog.By("bob", prdomain.CheckRunActionRequested{Repo: "acme/ledger", Run: twintest.JSON[int64](h.t, run), Identifier: identifier}))
}

// told runs a step and is the check_run and check_suite deliveries it owes.
func (h *checkHooks) told(step func()) []deliveryJSON {
	h.t.Helper()
	seq := h.f.twin.Status().Seq
	step()
	return slices.DeleteFunc(owedAfter(h.t, h.f, seq), func(d deliveryJSON) bool { return !strings.HasPrefix(d.Event, "check_") })
}

// checkNames are deliveries as "app: event action", or for a withheld one with
// the open question it names.
func checkNames(ds []deliveryJSON) []string {
	out := make([]string, 0, len(ds))
	for _, d := range ds {
		name := d.App + ": " + d.Event + " " + d.Action
		if d.State == "withheld" {
			_, question, _ := strings.Cut(d.Reason, "(open question ")
			name += " " + strings.TrimSuffix(question, ")")
		}
		out = append(out, name)
	}
	return out
}

// checkBody is what a payload's check run and suite have in REST's words now:
// GET's run, with GET's suite in it.
func (h *checkHooks) checkBody(d deliveryJSON) map[string]any {
	h.t.Helper()
	get := func(path string) map[string]any { h.t.Helper(); return h.as(h.token, http.MethodGet, path, "") }
	suite := func(id string, without ...string) map[string]any {
		h.t.Helper()
		s := get(checkSuites + "/" + id)
		delete(s, "repository") // beside it in a payload
		for _, k := range without {
			delete(s, k)
		}
		return s
	}
	body := decodeBody(h.t, d)
	if d.Event == "check_suite" {
		return suite(idOf(asObject(body["check_suite"])))
	}
	run := get(checkRuns + "/" + idOf(asObject(body["check_run"])))
	run["check_suite"] = suite(idOf(asObject(run["check_suite"])), "head_commit", "latest_check_runs_count", "check_runs_url")
	if run["external_id"] == nil {
		run["external_id"] = "" // W37
	}
	return run
}

func sameCheck(t *testing.T, d deliveryJSON, want map[string]any) {
	t.Helper()
	got := asObject(decodeBody(t, d)[d.Event])
	all := maps.Clone(got)
	maps.Copy(all, want)
	for _, k := range slices.Sorted(maps.Keys(all)) {
		if !reflect.DeepEqual(got[k], want[k]) {
			t.Errorf("%s %s to %s: %s is %v, and REST's %v", d.Event, d.Action, d.App, k, got[k], want[k])
		}
	}
}

// TestCheckWebhooks is a head's checks as three Apps are told of them: a push,
// a run that starts and completes, a person who asks for it again, for the
// whole suite, and who presses its button, and another App's run. Each run and
// suite is what REST answers at that moment. Offline and believed, not a
// recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#check_run
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#check_suite
func TestCheckWebhooks(t *testing.T) { //nolint:funlen // one head's checks, step by step
	t.Parallel()
	app := newHookApp(t)
	h := newCheckHooks(t, app.srv.URL)
	const branch = "skip-voided"
	everyone := func(what string) []string {
		return []string{world.Reviewer + ": " + what, builderApp + ": " + what, watcherApp + ": " + what}
	}
	var first, again string
	var all []deliveryJSON
	for _, step := range []struct {
		name   string
		do     func()
		want   []string
		before string // a suite's rerequest is told as it was before it: its run
	}{
		{"a push", func() { h.put(world.Alice, branch, "a.go") }, []string{"reviewer: check_suite requested", "builder: check_suite requested"}, ""},
		{"a run starts", func() {
			first = h.run(h.token, fmt.Sprintf(`{"name":"review","head_sha":%q,"status":"in_progress","external_id":"job-1"}`, h.tip(branch)))
		}, everyone("check_run created"), ""},
		{"it reports", func() {
			h.as(h.token, http.MethodPatch, checkRuns+"/"+first, `{"output":{"title":"Reading","summary":"One file"}}`)
		}, nil, ""},
		{"it completes", func() {
			h.as(h.token, http.MethodPatch, checkRuns+"/"+first, `{"conclusion":"failure","actions":[{"label":"Fix","description":"Fix it","identifier":"fix"}]}`)
		}, slices.Concat(everyone("check_run completed"), everyone("check_suite completed")), ""},
		{"its button", func() { h.press(first, "fix") }, []string{"reviewer: check_run requested_action"}, ""},
		{"the run again", func() { h.rest(world.Bob, http.MethodPost, checkRuns+"/"+first+"/rerequest", "") }, []string{"reviewer: check_run rerequested"}, "run"},
		{"a new run", func() {
			again = h.run(h.token, fmt.Sprintf(`{"name":"review","head_sha":%q}`, h.tip(branch)))
		}, everyone("check_run created"), ""},
		{"it starts", func() { h.as(h.token, http.MethodPatch, checkRuns+"/"+again, `{"status":"in_progress"}`) }, nil, ""},
		{"and completes", func() { h.as(h.token, http.MethodPatch, checkRuns+"/"+again, `{"conclusion":"success"}`) },
			slices.Concat(everyone("check_run completed"), everyone("check_suite completed")), ""},
		{"the suite again", func() {
			h.rest(world.Bob, http.MethodPost, checkSuites+"/"+h.suiteOf(first)+"/rerequest", "")
		}, []string{"reviewer: check_suite rerequested"}, "suite"},
		{"by its App", func() {
			h.as(h.token, http.MethodPatch, checkRuns+"/"+again, `{"output":{"title":"Same","summary":"Again"}}`) // clears the rerequest
			h.as(h.token, http.MethodPost, checkSuites+"/"+h.suiteOf(first)+"/rerequest", "")
		}, slices.Concat(everyone("check_suite completed"), []string{"reviewer: check_suite rerequested"}), "-"},
		{"another App's run", func() {
			h.run(h.builder, fmt.Sprintf(`{"name":"build","head_sha":%q}`, h.tip(branch)))
		}, everyone("check_run created"), ""},
		{"preferences", func() {
			h.rest(world.Owner, http.MethodPatch, checkSuites+"/preferences", fmt.Sprintf(`{"auto_trigger_checks":[{"app_id":%s,"setting":false}]}`, h.appOf(first)))
		}, nil, ""},
		{"a push it asked not to hear of", func() { h.put(world.Alice, branch, "b.go") }, []string{"builder: check_suite requested"}, ""},
	} {
		var was map[string]any
		switch step.before {
		case "run":
			was = h.checkBody(deliveryJSON{Event: "check_run", Body: fmt.Sprintf(`{"check_run":{"id":%s}}`, first)})
		case "suite":
			was = h.checkBody(deliveryJSON{Event: "check_suite", Body: fmt.Sprintf(`{"check_suite":{"id":%s}}`, h.suiteOf(first))})
		}
		got := h.told(step.do)
		if !slices.Equal(checkNames(got), step.want) {
			t.Fatalf("%s: owed %q\nwant %q", step.name, checkNames(got), step.want)
		}
		for _, d := range got {
			want := was
			if step.before == "" {
				want = h.checkBody(d)
			}
			if step.before != "-" {
				sameCheck(t, d, want)
			}
		}
		all = append(all, got...)
	}
	checkCheckMembers(t, all, first)

	app.received()
	out := deliver(t, h.f, "")
	sent := slices.DeleteFunc(app.received(), func(name string) bool { return !strings.HasPrefix(name, "check_") })
	want := make([]string, 0, len(all))
	for _, d := range all {
		want = append(want, d.Event+" "+d.Action)
	}
	if !out.Settled || !slices.Equal(sent, want) {
		t.Errorf("sent %q, want %q (settled %v)", sent, want, out.Settled)
	}
}

func (h *checkHooks) suiteOf(run string) string {
	h.t.Helper()
	return idOf(asObject(h.as(h.token, http.MethodGet, checkRuns+"/"+run, "")["check_suite"]))
}

func (h *checkHooks) appOf(run string) string {
	h.t.Helper()
	return idOf(asObject(h.as(h.token, http.MethodGet, checkRuns+"/"+run, "")["app"]))
}

// checkCheckMembers checks what the comparison with REST doesn't: the states a
// consumer acts on, the button, and who did it.
func checkCheckMembers(t *testing.T, all []deliveryJSON, first string) {
	t.Helper()
	var got []string
	for _, d := range all {
		if d.App != world.Reviewer {
			continue
		}
		body := decodeBody(t, d)
		o := asObject(body[d.Event])
		line := fmt.Sprintf("%v: %s %v/%v", asObject(body["sender"])["login"], d.Action, o["status"], o["conclusion"])
		if suite := asObject(o["check_suite"]); suite != nil {
			line += fmt.Sprintf(" in %v/%v", suite["status"], suite["conclusion"])
			o = suite
		}
		if o["head_branch"] != "skip-voided" || len(o["pull_requests"].([]any)) != 1 { //nolint:forcetypeassert // the schema was checked
			t.Errorf("%s: on %v, with %v", line, o["head_branch"], o["pull_requests"])
		}
		if asked := asObject(body["requested_action"]); asked != nil {
			line += fmt.Sprintf(" by %v", asked["identifier"])
			if idOf(asObject(body["check_run"])) != first {
				t.Errorf("the button of run %v", asObject(body["check_run"])["id"])
			}
		}
		if asObject(body["repository"])["full_name"] != world.RepoLedger || asObject(body["organization"])["login"] != world.Org {
			t.Errorf("%s: %v", line, body["repository"])
		}
		got = append(got, line)
	}
	if want := []string{
		"alice: requested queued/<nil>",
		"reviewer[bot]: created in_progress/<nil> in in_progress/<nil>",
		"reviewer[bot]: completed completed/failure in completed/failure", "reviewer[bot]: completed completed/failure",
		"bob: requested_action completed/failure in completed/failure by fix",
		"bob: rerequested completed/failure in completed/failure",
		"reviewer[bot]: created queued/<nil> in queued/<nil>",
		"reviewer[bot]: completed completed/success in completed/success", "reviewer[bot]: completed completed/success",
		"bob: rerequested completed/success",
		"reviewer[bot]: completed completed/success", "reviewer[bot]: rerequested completed/success",
		"builder[bot]: created queued/<nil> in queued/<nil>",
	}; !slices.Equal(got, want) {
		t.Errorf("the reviewer reads %q\nwant %q", got, want)
	}
}

// TestAppChecksAHead is the App of GitHub's own tutorial, driven by its webhook
// alone: a push asks it for a suite, it makes a run, starts and completes it as
// it hears of it, runs again when asked, and its button has it run once more
// and pass. (The tutorial's button pushes a fix, a write the twin doesn't take
// from an App.) Offline and believed, not a recording:
// https://docs.github.com/en/apps/creating-github-apps/writing-code-for-a-github-app/building-ci-checks-with-a-github-app
func TestAppChecksAHead(t *testing.T) {
	t.Parallel()
	app := newHookApp(t)
	h := newPullHooks(t, app.srv.URL)
	const branch = "skip-voided"
	origin, verdict := h.f.srv.URL, "failure"
	app.on(func(_ http.ResponseWriter, _ *http.Request, name string, p hookPayload) {
		post := func(sha string) {
			app.call(http.MethodPost, origin+checkRuns, h.token, fmt.Sprintf(`{"name":"review","head_sha":%q}`, sha), http.StatusCreated, nil)
		}
		switch name {
		case "check_suite requested", "check_suite rerequested":
			post(p.CheckSuite.HeadSHA)
		case "check_run rerequested":
			post(p.CheckRun.HeadSHA)
		case "check_run created":
			run := fmt.Sprintf("%s%s/%d", origin, checkRuns, p.CheckRun.ID)
			app.call(http.MethodPatch, run, h.token, `{"status":"in_progress"}`, http.StatusOK, nil)
			app.call(http.MethodPatch, run, h.token, fmt.Sprintf(`{"conclusion":%q,"actions":[{"label":"Fix this","description":"Fix it","identifier":"fix"}]}`, verdict), http.StatusOK, nil)
		case "check_run requested_action":
			verdict = map[string]string{"fix": "success"}[p.RequestedAction.Identifier]
			post(p.CheckRun.HeadSHA)
		}
	})
	latest := func() (string, any) {
		t.Helper()
		list, _ := h.rest(world.Bob, http.MethodGet, ledgerAPI+"/commits/"+branch+"/check-runs", "")["check_runs"].([]any)
		if len(list) != 1 {
			t.Fatalf("%d runs on the head", len(list))
		}
		return idOf(asObject(list[0])), asObject(list[0])["conclusion"]
	}
	checked := []string{"check_run created", "check_run completed", "check_suite completed"}
	for _, step := range []struct {
		name string
		do   func()
		want []string
		ends string
	}{
		{"a push", func() { h.put(world.Alice, branch, "a.go") }, slices.Concat([]string{"check_suite requested"}, checked), "failure"},
		{"run again", func() {
			id, _ := latest()
			h.rest(world.Bob, http.MethodPost, checkRuns+"/"+id+"/rerequest", "")
		}, slices.Concat([]string{"check_run rerequested"}, checked), "failure"},
		{"its button", func() {
			id, _ := latest()
			h.f.tell(eventlog.By("bob", prdomain.CheckRunActionRequested{Repo: "acme/ledger", Run: twintest.JSON[int64](t, id), Identifier: "fix"}))
		}, slices.Concat([]string{"check_run requested_action"}, checked), "success"},
	} {
		step.do()
		out := deliver(t, h.f, "")
		got := slices.DeleteFunc(app.received(), func(name string) bool { return !strings.HasPrefix(name, "check_") })
		if !out.Settled || !slices.Equal(got, step.want) {
			t.Errorf("%s: the App got %q, want %q (settled %v)", step.name, got, step.want, out.Settled)
		}
		if _, conclusion := latest(); conclusion != step.ends {
			t.Errorf("%s: the head's check ends %v, want %s", step.name, conclusion, step.ends)
		}
	}
}

// TestCheckWebhooksWithheld: what no document settles is owed by name. Not a
// recording.
func TestCheckWebhooksWithheld(t *testing.T) {
	t.Parallel()
	h := newCheckHooks(t, world.ReviewerHookURL)
	const branch = "skip-voided"
	all := func(what string) []string {
		return []string{"reviewer: " + what, "builder: " + what, "watcher: " + what}
	}
	var run string
	h.put(world.Alice, branch, "a.go")
	for _, step := range []struct {
		name string
		do   func()
		want []string
	}{
		{"a run born complete", func() {
			run = h.run(h.token, fmt.Sprintf(`{"name":"review","head_sha":%q,"conclusion":"success"}`, h.tip(branch)))
		}, slices.Concat(all("check_run created"), all("check_run completed"), all("check_suite completed"))},
		{"completed again", func() { h.as(h.token, http.MethodPatch, checkRuns+"/"+run, `{"conclusion":"neutral"}`) },
			slices.Concat(all("check_run completed W35"), all("check_suite completed W35"))},
		{"a report on it", func() {
			h.as(h.token, http.MethodPatch, checkRuns+"/"+run, `{"output":{"title":"Read","summary":"All"}}`)
		}, nil},
		{"a suite asked for", func() {
			h.as(h.token, http.MethodPost, checkSuites, fmt.Sprintf(`{"head_sha":%q}`, h.tip("main")))
		}, []string{"reviewer: check_suite requested W13"}},
		{"a run that makes one", func() {
			h.run(h.builder, fmt.Sprintf(`{"name":"build","head_sha":%q}`, h.tip("main")))
		}, slices.Concat(all("check_run created"), []string{"builder: check_suite requested W13"})},
		{"a branch where they have suites", func() { h.branch("same", "main") }, nil},
		{"a commit from the API", func() {
			tree := fmt.Sprint(asObject(h.rest(world.Alice, http.MethodGet, ledgerAPI+"/git/commits/"+h.tip("main"), "")["tree"])["sha"])
			sha := h.rest(world.Alice, http.MethodPost, ledgerAPI+"/git/commits", fmt.Sprintf(`{"message":"Empty","tree":%q,"parents":[%q]}`, tree, h.tip("main")))["sha"]
			h.rest(world.Alice, http.MethodPatch, ledgerAPI+"/git/refs/heads/same", fmt.Sprintf(`{"sha":%q}`, sha))
		}, []string{"reviewer: check_suite requested W36", "builder: check_suite requested W36"}},
		{"a tag", func() {
			h.rest(world.Alice, http.MethodPost, ledgerAPI+"/git/refs", fmt.Sprintf(`{"ref":"refs/tags/v1","sha":%q}`, h.tip("same")))
		}, nil},
		{"GitHub Actions", func() {
			h.f.tell(eventlog.By("alice", prdomain.WorkflowRunRequested{Repo: "acme/ledger", Path: ".github/workflows/ci.yml", Name: "CI", Event: "push", SHA: h.tip(branch), Branch: branch, Title: "CI", Jobs: prdomain.Plan{{Key: "build", Name: "build", Labels: []string{"ubuntu-latest"}}, {Key: "ship", Name: "ship", Labels: []string{"ubuntu-latest"}, Needs: []string{"build"}}}}))
		}, all("check_run created")},
		{"its job fails, and the one that needs it is skipped", func() {
			h.f.tell(eventlog.By("github-actions[bot]", prdomain.CheckRunUpdated{Repo: "acme/ledger", Run: h.f.twin.Status().Seq, Conclusion: prdomain.ConclusionFailure, Runner: &prdomain.JobRunner{ID: 1, Name: "r", GroupID: 1, GroupName: "g"}})) // the job made last
		}, slices.Concat(all("check_run completed"), all("check_run created"), all("check_run completed"), all("check_suite completed"))},
	} {
		if got := checkNames(h.told(step.do)); !slices.Equal(got, step.want) {
			t.Errorf("%s: %q\nwant %q", step.name, got, step.want)
		}
	}
}

// TestCheckWebhookFork: the checks API doesn't see a fork's pushes, so the
// repository its pull request is to is asked for no suite, and a run its App
// makes there anyway is on no branch and no pull request. Offline and believed,
// not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#check_run
func TestCheckWebhookFork(t *testing.T) {
	t.Parallel()
	h := &checkHooks{pullHooks: newPullHooks(t, world.ReviewerHookURL)}
	covers(t, h.f, `"api"`)
	h.token = issuerOn(t, h.f).Token(world.Reviewer, world.Org, apptest.Ask{}).Token
	var head any
	if got := h.told(func() {
		h.f.tell(eventlog.By("bob", orgdomain.RepoForked{Source: "acme/api", Owner: "bob", Name: "api"}))
		h.rest(world.Bob, http.MethodPut, "/repos/bob/api/contents/f.go", `{"message":"Add a file","content":"Zg==","branch":"main"}`)
		head = asObject(h.rest(world.Bob, http.MethodPost, "/repos/acme/api/pulls", `{"title":"From a fork","head":"bob:main","base":"main","maintainer_can_modify":true}`)["head"])["sha"]
	}); len(got) != 0 {
		t.Errorf("a fork's push: %q", checkNames(got))
	}
	got := h.told(func() {
		h.as(h.token, http.MethodPost, "/repos/acme/api/check-runs", fmt.Sprintf(`{"name":"review","head_sha":%q}`, head))
	})
	if want := []string{"reviewer: check_run created", "reviewer: check_suite requested W13"}; !slices.Equal(checkNames(got), want) {
		t.Fatalf("a run on it: %q, want %q", checkNames(got), want)
	}
	run := asObject(decodeBody(t, got[0])["check_run"])
	suite := asObject(run["check_suite"])
	for _, o := range []map[string]any{run, suite} {
		if !reflect.DeepEqual(o["pull_requests"], []any{}) || o["head_sha"] != head {
			t.Errorf("pull requests %v on %v, want none on %v", o["pull_requests"], o["head_sha"], head)
		}
	}
	if branch, there := suite["head_branch"]; !there || branch != nil {
		t.Errorf("head_branch %v (there: %v), want null", branch, there)
	}
}
