package server

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const actionsHooks = `["workflow_run","workflow_job","check_run","check_suite"]`

// actionsHook is acme/ledger with the reviewer App, a webhook of the repository's own
// and one of the organisation's, each told of GitHub Actions' runs and jobs.
type actionsHook struct {
	*orgHooks
	app *hookApp
}

func newActionsHook(t *testing.T) *actionsHook {
	t.Helper()
	app := newHookApp(t)
	h := &actionsHook{orgHooks: newOrgHooks(t, app, `"workflow_run","workflow_job"`), app: app}
	covers(t, h.f, `"ledger"`, "actions")
	h.owner(http.MethodPatch, h.path(""), `{"events":["workflow_run","workflow_job"]}`, http.StatusOK, nil)
	tell(t, h.f, ownerEvent("app_webhook_changed", `{"app":"reviewer","events":`+actionsHooks+`}`))
	h.token = issuerOn(t, h.f).Token(world.Reviewer, world.Org, apptest.Ask{}).Token
	h.settle()
	return h
}

// settle sends what is owed and forgets it.
func (h *actionsHook) settle() {
	h.t.Helper()
	deliver(h.t, h.f, "")
	for _, a := range []*hookApp{h.app, h.ci, h.all} {
		a.received()
	}
}

// plan has alice trigger a run of a workflow on a branch of a repository.
func (h *actionsHook) plan(repo, event, sha, branch, jobs string) {
	h.t.Helper()
	tell(h.t, h.f, fmt.Sprintf(`{"actor":"alice","type":"workflow_run_requested","payload":{"repo":%q,"path":".github/workflows/ci.yml","name":"CI","event":%q,"sha":%q,"branch":%q,"title":"CI","jobs":[%s]}}`,
		repo, event, sha, branch, jobs))
}

// job is a planned job on a runner, with more of its members.
func job(key, more string) string {
	return fmt.Sprintf(`{"key":%q,"name":%q,"labels":["self-hosted"]%s}`, key, key, more)
}

// jobRunner is the member of a report that starts a job.
const jobRunner = `"runner":{"id":4,"name":"arm-4","group_id":1,"group_name":"Default"}`

// report has a runner report on the job with the name on a commit of acme/ledger.
func (h *actionsHook) report(sha, name, members string) {
	h.t.Helper()
	runs, _ := h.rest(world.Alice, http.MethodGet, ledgerAPI+"/commits/"+sha+"/check-runs?check_name="+name, "")["check_runs"].([]any)
	if len(runs) != 1 {
		h.t.Fatalf("%d jobs named %s", len(runs), name)
	}
	tell(h.t, h.f, fmt.Sprintf(`{"actor":"github-actions[bot]","type":"check_run_updated","payload":{"repo":"acme/ledger","run":%s,%s}}`, idOf(asObject(runs[0])), members))
}

// told runs a step and is what it owes a webhook, by the App's slug or "" for the
// repository's own and "org" for the organisation's.
func (h *actionsHook) told(to string, step func()) []deliveryJSON {
	h.t.Helper()
	seq := h.f.twin.Status().Seq
	step()
	return slices.DeleteFunc(owedAfter(h.t, h.f, seq), func(d deliveryJSON) bool { return h.recipient(d) != to })
}

func (h *actionsHook) recipient(d deliveryJSON) string {
	switch {
	case d.App != "":
		return d.App
	case d.Hook.ID == h.hook:
		return "org"
	}
	return ""
}

// shown are deliveries as "event action", with "withheld" for one that is.
func shown(ds []deliveryJSON) []string {
	out := make([]string, 0, len(ds))
	for _, d := range ds {
		name := d.Event + " " + d.Action
		if d.State == "withheld" {
			name += " withheld"
		}
		out = append(out, name)
	}
	return out
}

// sameAsREST checks that a payload's run or job is what the installation's token
// reads now, and the run's workflow too.
func (h *actionsHook) sameAsREST(d deliveryJSON) {
	h.t.Helper()
	body := decodeBody(h.t, d)
	paths := map[string]string{"workflow_job": "jobs", "workflow_run": "runs", "workflow": "workflows"}
	for _, member := range []string{"workflow_job", "workflow_run", "workflow"} {
		got := asObject(body[member])
		if got == nil {
			continue
		}
		var want map[string]any
		readerDecode(h.t, h.f.do(http.MethodGet, ledgerAPI+"/actions/"+paths[member]+"/"+idOf(got), h.token, ""), http.StatusOK, &want)
		all := maps.Clone(want)
		maps.Copy(all, got)
		for k := range all {
			if !reflect.DeepEqual(got[k], want[k]) {
				h.t.Errorf("%s %s: %s.%s is %v, and REST's %v", d.Event, d.Action, member, k, got[k], want[k])
			}
		}
	}
	if want := d.Event == "workflow_run"; (body["workflow"] != nil) != want {
		h.t.Errorf("%s %s has the workflow %v", d.Event, d.Action, body["workflow"])
	}
	if login := asObject(body["sender"])["login"]; login != world.Alice {
		h.t.Errorf("%s %s sent by %v, want who triggered the run", d.Event, d.Action, login)
	}
}

// TestActionsWebhooks: an analytics backend keeps a pipeline's times from its
// webhooks alone. A workflow of a build and a deploy that needs it is triggered, a
// runner takes each job, and an App, a repository's own webhook and an organisation's
// each hear of the run three times and of each job three times, in the order it
// happened, and an App of its checks in between. Each run and job is what REST
// answers at that moment. Offline and believed, not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#workflow_job
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#workflow_run
func TestActionsWebhooks(t *testing.T) { //nolint:funlen // one run, step by step
	t.Parallel()
	h := newActionsHook(t)
	const branch = "skip-voided"
	sha := h.tip(branch)
	start := h.f.twin.Status().Seq
	var own []string // what a webhook that hears only of runs and jobs is sent
	for _, step := range []struct {
		name string
		do   func()
		want []string
	}{
		{"the run is triggered", func() {
			h.plan(world.RepoLedger, "pull_request", sha, branch, job("build", "")+","+job("deploy", `,"needs":["build"]`))
		}, []string{"workflow_run requested", "workflow_job queued", "check_run created"}},
		{"a runner takes the build", func() { h.report(sha, "build", `"status":"in_progress",`+jobRunner) },
			[]string{"workflow_job in_progress", "workflow_run in_progress"}},
		{"it reports a step", func() {
			h.report(sha, "build", `"steps":[{"name":"make","number":1,"status":"in_progress"}]`)
		}, nil},
		{"the build passes", func() { h.report(sha, "build", `"conclusion":"success"`) },
			[]string{"workflow_job completed", "check_run completed", "workflow_job queued", "check_run created"}},
		{"a runner takes the deploy", func() { h.report(sha, "deploy", `"status":"in_progress",`+jobRunner) },
			[]string{"workflow_job in_progress"}},
		{"the deploy passes", func() { h.report(sha, "deploy", `"conclusion":"success"`) },
			[]string{"workflow_job completed", "check_run completed", "check_suite completed", "workflow_run completed"}},
	} {
		got := h.told(world.Reviewer, step.do)
		if !slices.Equal(shown(got), step.want) {
			t.Fatalf("%s: owed %q\nwant %q", step.name, shown(got), step.want)
		}
		for i, d := range got {
			if !strings.HasPrefix(d.Event, "workflow_") {
				continue
			}
			own = append(own, d.Event+" "+d.Action)
			// Only of the last event of the step: the ones before it were of a
			// moment that is gone.
			if d.Seq == got[len(got)-1].Seq {
				h.sameAsREST(got[i])
			}
		}
	}

	var states []string
	for _, d := range ofEvents(owedAfter(t, h.f, start), eventSet("workflow_run", "workflow_job")) {
		if h.recipient(d) != world.Reviewer {
			continue
		}
		o := asObject(decodeBody(t, d)[d.Event])
		states = append(states, fmt.Sprintf("%v %s: %v/%v", o["name"], d.Action, o["status"], o["conclusion"]))
	}
	if want := []string{
		"CI requested: queued/<nil>", "build queued: queued/<nil>", "build in_progress: in_progress/<nil>", "CI in_progress: in_progress/<nil>",
		"build completed: completed/success", "deploy queued: queued/<nil>", "deploy in_progress: in_progress/<nil>", "deploy completed: completed/success",
		"CI completed: completed/success",
	}; !slices.Equal(states, want) {
		t.Errorf("a consumer reads %q\nwant %q", states, want)
	}

	checkWebhookReplayStates(t, h.f)
	out := deliver(t, h.f, "")
	app := slices.DeleteFunc(h.app.received(), func(name string) bool { return !strings.HasPrefix(name, "workflow_") })
	if repo, org := h.ci.received(), h.all.received(); !out.Settled || !slices.Equal(app, own) || !slices.Equal(repo, own) || !slices.Equal(org, own) {
		t.Errorf("sent the App %q, the repository's webhook %q and the organisation's %q, want %q (settled %v)", app, repo, org, own, out.Settled)
	}
	// An own webhook's payload is the App's, but for the installation and what is
	// written in its reader's time zone.
	var bodies []map[string]any
	for _, d := range ofEvents(owedAfter(t, h.f, start), eventSet("workflow_run")) {
		if d.Action == "completed" {
			body := decodeBody(t, d)
			delete(body, "installation")
			delete(body, "workflow")
			bodies = append(bodies, body)
		}
	}
	if len(bodies) != 3 || !reflect.DeepEqual(bodies[0], bodies[1]) || !reflect.DeepEqual(bodies[1], bodies[2]) {
		t.Errorf("the three told of the run's end read %v", bodies)
	}
}

// TestActionsWebhookCounts: how many of each a run sends, whatever becomes of its
// jobs: in_progress once, from its first job's start and not from its status, and
// never for one no runner took. Offline and believed, not a recording.
func TestActionsWebhookCounts(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	h := newActionsHook(t)
	needs := func(key string) string { return fmt.Sprintf(`,"needs":[%q]`, key) }
	type report struct{ job, members string }
	starts := func(name string) report { return report{name, `"status":"in_progress",` + jobRunner} }
	ends := func(name, conclusion string) report { return report{name, fmt.Sprintf(`"conclusion":%q`, conclusion)} }
	atOnce := func(name string) report { return report{name, `"conclusion":"success",` + jobRunner} }
	matrix := func(name, label string) string {
		return fmt.Sprintf(`{"key":"test","name":"test (%s)","matrix_name":"test (${{ matrix.os }})","labels":[%q],"needs":["build"]}`, name, label)
	}
	for i, tc := range []struct {
		name, jobs string
		reports    []report
		want       []string // events and actions, "job" and "run" for short
	}{
		{"two side by side", job("a", "") + "," + job("b", ""), []report{starts("a"), starts("b"), ends("a", "success"), ends("b", "failure")}, []string{
			"run requested", "job queued", "job queued", "job in_progress", "run in_progress", "job in_progress", "job completed", "job completed", "run completed",
		}},
		{"queued again after it started", job("a", "") + "," + job("b", "") + "," + job("c", needs("a")), []report{starts("a"), starts("b"), ends("a", "success"), starts("c"), ends("b", "success"), ends("c", "success")}, []string{
			"run requested", "job queued", "job queued", "job in_progress", "run in_progress", "job in_progress", "job completed", "job queued", "job in_progress",
			"job completed", "job completed", "run completed",
		}},
		{"a failure that skips the rest", job("a", "") + "," + job("b", needs("a")) + "," + job("c", needs("b")), []report{starts("a"), ends("a", "failure")}, []string{
			"run requested", "job queued", "job in_progress", "run in_progress", "job completed", "job completed", "job completed", "run completed",
		}},
		{"nothing but skips", job("a", `,"when":"never"`) + "," + job("b", needs("a")), nil, []string{
			"run requested", "job completed", "job completed", "run completed",
		}},
		{"a skip, then a job", job("a", `,"when":"never"`) + "," + job("b", needs("a")+`,"when":"always"`), []report{starts("b"), ends("b", "success")}, []string{
			"run requested", "job completed", "job queued", "job in_progress", "run in_progress", "job completed", "run completed",
		}},
		{"cancelled before a runner took it", job("a", ""), []report{ends("a", "cancelled")}, []string{
			"run requested", "job queued", "job completed", "run completed",
		}},
		{"started and ended by one report", job("a", ""), []report{atOnce("a")}, []string{
			"run requested", "job queued", "job in_progress withheld", "job completed", "run in_progress withheld", "run completed",
		}},
		{"the first of two so", job("a", "") + "," + job("b", needs("a")), []report{atOnce("a"), starts("b"), ends("b", "success")}, []string{
			"run requested", "job queued", "job in_progress withheld", "job completed", "run in_progress", "job queued", "job in_progress", "job completed", "run completed",
		}},
		{"a skipped matrix over runners", job("build", "") + "," + matrix("linux", "ubuntu-latest") + "," + matrix("mac", "macos-latest"), []report{starts("build"), ends("build", "failure")}, []string{
			"run requested", "job queued", "job in_progress", "run in_progress", "job completed", "job completed withheld", "run completed",
		}},
	} {
		branch := fmt.Sprintf("counted-%d", i)
		h.branch(branch, "main")
		h.put(world.Alice, branch, "x.txt")
		sha := h.tip(branch)
		var got []string
		var runs, withheld []string
		for _, d := range h.told("", func() {
			h.plan(world.RepoLedger, "push", sha, branch, tc.jobs)
			for _, r := range tc.reports {
				h.report(sha, r.job, r.members)
			}
		}) {
			got = append(got, strings.TrimPrefix(shown([]deliveryJSON{d})[0], "workflow_"))
			if d.State == "withheld" {
				withheld = append(withheld, d.Reason)
				continue
			}
			if d.Event == "workflow_run" {
				runs = append(runs, fmt.Sprint(asObject(decodeBody(t, d)["workflow_run"])["status"]))
			}
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q\nwant %q", tc.name, got, tc.want)
		}
		if runs[len(runs)-1] != "completed" {
			t.Errorf("%s: the run reads %q", tc.name, runs)
		}
		for _, reason := range withheld {
			if !strings.Contains(reason, "report its start first") && !strings.Contains(reason, "(A21)") {
				t.Errorf("%s: withheld as %s", tc.name, reason)
			}
		}
	}
	checkWebhookReplayStates(t, h.f)
}

// TestActionsWebhooksOfOtherChecks: another App's check run is no job, and an App
// without the permission can't ask to hear of any.
func TestActionsWebhooksOfOtherChecks(t *testing.T) {
	t.Parallel()
	h := newActionsHook(t)
	if got := h.told("", func() {
		sha := h.tip("skip-voided")
		for _, step := range []struct{ method, path, body string }{
			{http.MethodPost, "", fmt.Sprintf(`{"name":"review","head_sha":%q,"status":"in_progress"}`, sha)},
			{http.MethodPatch, "/%s", `{"conclusion":"success"}`},
		} {
			path := ledgerAPI + "/check-runs"
			if step.method == http.MethodPatch {
				runs, _ := h.rest(world.Alice, http.MethodGet, ledgerAPI+"/commits/"+sha+"/check-runs?check_name=review", "")["check_runs"].([]any)
				path += fmt.Sprintf(step.path, idOf(asObject(runs[0])))
			}
			if r := h.f.do(step.method, path, h.token, step.body); r.status >= http.StatusBadRequest {
				t.Fatalf("%s %s: %d %s", step.method, path, r.status, r.body)
			}
		}
	}); len(got) != 0 {
		t.Errorf("another App's run: %q", shown(got))
	}

	f, _ := newAppReviewer(t, "http://127.0.0.1:1/hook")
	r := f.do(http.MethodPost, "/_twin/events", "", ownerEvent("app_webhook_changed", `{"app":"reviewer","events":["workflow_job"]}`))
	if r.status != http.StatusUnprocessableEntity || !strings.Contains(r.body, `needs actions: read`) {
		t.Errorf("subscribing without actions: %d %s", r.status, r.body)
	}
}

// TestActionsWebhooksKeepPrivateRepositories: what a run has of other repositories,
// the one its branch is in and those its pull requests are to, is told to nobody who
// can't see them. An App reads what its installation covers. A webhook of a
// repository's or an organisation's own is read as an owner, who here can read a
// private fork of bob's, and whoever receives it may not. Offline, a choice of the
// twin's.
func TestActionsWebhooksKeepPrivateRepositories(t *testing.T) { //nolint:funlen // one world
	t.Parallel()
	h := newActionsHook(t)
	const fork, inside = "bobs-secret", "acmes-secret"
	tell(t, h.f, fmt.Sprintf(`{"actor":"bob","type":"repo_forked","payload":{"source":"acme/ledger","owner":"bob","name":%q}}`, fork))
	h.rest(world.Bob, http.MethodPut, "/repos/bob/"+fork+"/collaborators/"+world.Owner, `{"permission":"push"}`)
	invitations := h.f.do(http.MethodGet, "/user/repository_invitations", world.Token(world.Owner), "")
	var asked []struct{ ID int64 }
	readerDecode(t, invitations, http.StatusOK, &asked)
	for _, i := range asked {
		h.rest(world.Owner, http.MethodPatch, fmt.Sprintf("/user/repository_invitations/%d", i.ID), "")
	}
	tell(t, h.f, ownerEvent("repo_forked", fmt.Sprintf(`{"source":"bob/%s","owner":"acme","name":%q}`, fork, inside)))
	for _, name := range []string{"bob/" + fork, world.Org + "/" + inside} {
		if h.rest(world.Owner, http.MethodGet, "/repos/"+name, "")["private"] != true {
			t.Fatalf("%s isn't private, or its owner can't see it", name)
		}
	}

	// main goes into both forks, and into neither where a receiver can't see it.
	h.put(world.Alice, "main", "news.txt")
	into := make([]string, 0, 2)
	for _, repo := range []string{"bob/" + fork, world.Org + "/" + inside} {
		tell(t, h.f, ownerEvent("pr_opened", fmt.Sprintf(`{"repo":%q,"title":"Take main","head":"main","head_repo":"acme/ledger","base":"main"}`, repo)))
		into = append(into, fmt.Sprint(h.rest(world.Owner, http.MethodGet, "/repos/"+repo+"/pulls/1", "")["url"]))
	}
	sha := h.tip("main")
	run := h.told("", func() { h.plan(world.RepoLedger, "push", sha, "main", job("a", "")) })[0]
	id := idOf(asObject(decodeBody(t, run)["workflow_run"]))
	if all, _ := h.rest(world.Owner, http.MethodGet, ledgerAPI+"/actions/runs/"+id, "")["pull_requests"].([]any); len(all) != 2 {
		t.Fatalf("the owner reads %d pull requests of the run, want both", len(all))
	}
	seen := map[string][]string{}
	for _, d := range ofEvents(owedAfter(t, h.f, run.Seq-1), eventSet("workflow_run")) {
		urls := []string{}
		pulls, _ := asObject(decodeBody(t, d)["workflow_run"])["pull_requests"].([]any)
		for _, p := range pulls {
			urls = append(urls, fmt.Sprint(asObject(p)["url"]))
		}
		seen[h.recipient(d)] = urls
		if strings.Contains(d.Body, fork) || h.recipient(d) != "org" && strings.Contains(d.Body, inside) {
			t.Errorf("%q is told of a private fork: %s", h.recipient(d), d.Body)
		}
	}
	if want := map[string][]string{world.Reviewer: {}, "": {}, "org": into[1:]}; !reflect.DeepEqual(seen, want) {
		t.Errorf("each is told of %v, want %v", seen, want)
	}

	// A run for a pull request from bob's fork: its run can't be told without the
	// fork, and its jobs can.
	h.rest(world.Bob, http.MethodPut, "/repos/bob/"+fork+"/contents/f.go", `{"message":"Add a file","content":"Zg==","branch":"main"}`)
	h.rest(world.Bob, http.MethodPost, "/repos/bob/"+fork+"/git/refs", fmt.Sprintf(`{"ref":"refs/heads/topic","sha":%q}`,
		asObject(h.rest(world.Bob, http.MethodGet, "/repos/bob/"+fork+"/git/ref/heads/main", "")["object"])["sha"]))
	head := asObject(h.rest(world.Bob, http.MethodPost, ledgerAPI+"/pulls", `{"title":"From a fork","head":"bob:topic","base":"main","maintainer_can_modify":true}`)["head"])["sha"]
	from := h.f.twin.Status().Seq
	h.plan(world.RepoLedger, "pull_request", fmt.Sprint(head), "topic", job("a", ""))
	got := map[string][]string{}
	for _, d := range ofEvents(owedAfter(t, h.f, from), eventSet("workflow_run", "workflow_job")) {
		got[h.recipient(d)] = append(got[h.recipient(d)], shown([]deliveryJSON{d})...)
		line, err := json.Marshal(d)
		if err != nil || strings.Contains(string(line), fork) {
			t.Errorf("%q is told of a private fork (%v): %s", h.recipient(d), err, line)
		}
		if d.State == "withheld" && !strings.Contains(d.Reason, "head_repository") {
			t.Errorf("withheld as %s", d.Reason)
		}
	}
	each := []string{"workflow_run requested withheld", "workflow_job queued"}
	if want := map[string][]string{world.Reviewer: each, "": each, "org": each}; !reflect.DeepEqual(got, want) {
		t.Errorf("each is owed %v, want %v", got, want)
	}

	// A public fork is named to whoever is told of the run.
	tell(t, h.f, `{"actor":"bob","type":"repo_forked","payload":{"source":"acme/api","owner":"bob","name":"api"}}`)
	h.rest(world.Bob, http.MethodPut, "/repos/bob/api/contents/f.go", `{"message":"Add a file","content":"Zg==","branch":"main"}`)
	open := asObject(h.rest(world.Bob, http.MethodPost, "/repos/acme/api/pulls", `{"title":"From a fork","head":"bob:main","base":"main","maintainer_can_modify":true}`)["head"])["sha"]
	public := h.told("org", func() { h.plan(world.RepoAPI, "pull_request", fmt.Sprint(open), "main", job("a", "")) })
	if name := asObject(asObject(decodeBody(t, public[0])["workflow_run"])["head_repository"])["full_name"]; name != "bob/api" {
		t.Errorf("a run from a public fork has the head repository %v: %s", name, public[0].Reason)
	}
	checkWebhookReplayStates(t, h.f)
}

// TestActionsWebhookPermission: an installation without Actions: read hears of no run,
// though its App is subscribed.
func TestActionsWebhookPermission(t *testing.T) {
	t.Parallel()
	h := newActionsHook(t)
	permissions, err := json.Marshal(world.ReviewerPermissions())
	if err != nil {
		t.Fatal(err)
	}
	tell(t, h.f, ownerEvent("app_installation_changed", `{"app":"reviewer","org":"acme","repository_selection":"selected","repositories":["ledger"],"permissions":`+string(permissions)+`}`))
	got := h.told(world.Reviewer, func() {
		h.plan(world.RepoLedger, "push", h.tip("skip-voided"), "skip-voided", job("a", ""))
	})
	if want := []string{"check_run created"}; !slices.Equal(shown(got), want) {
		t.Errorf("owed %q, want %q", shown(got), want)
	}
	if sender := asObject(decodeBody(t, got[0])["sender"])["login"]; sender != orgdomain.ActionsBot {
		t.Errorf("the job's check run is sent by %v", sender)
	}
}
