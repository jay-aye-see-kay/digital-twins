package agreement

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/sealedbox"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// actionsWriter tells of workflow runs on acme/api, writes to them over REST and reads
// each back through both APIs, as the entities of card 300 compare them.
type actionsWriter struct {
	refWriter

	entities map[string]entity
}

func newActionsWriter(t *testing.T) actionsWriter {
	t.Helper()
	w := actionsWriter{refWriter: newRefWriter(t), entities: map[string]entity{}}
	w.en.prepareRESTVersions()
	for _, e := range actionsEntities() {
		w.entities[e.name] = e
	}
	return w
}

// run requests a run of a build, and a report that runs always(), on main of acme/api,
// and is its ID.
func (w actionsWriter) run() int64 {
	w.t.Helper()
	main := str(obj(obj(w.cl.get(w.owen, "/repos/"+world.RepoAPI+"/git/ref/heads/main").body)["object"])["sha"])
	w.en.appendEvents(eventlog.By("alice", prdomain.WorkflowRunRequested{Repo: world.RepoAPI, Path: ".github/workflows/w.yml", Name: "W", Event: "push", SHA: main, Branch: "main", Title: "W", Jobs: prdomain.Plan{{Key: "build", Name: "build", Labels: []string{"ubuntu-latest"}}, {Key: "report", Name: "report", Labels: []string{"ubuntu-latest"}, When: prdomain.WhenAlways}}}))
	runs := list(obj(w.cl.get(w.owen, "/repos/"+world.RepoAPI+"/actions/runs").body)["workflow_runs"])
	return int64(num(obj(runs[0])["id"]))
}

func (w actionsWriter) send(method, path, version string, want int) {
	w.t.Helper()
	if r := w.cl.send(method, "/repos/"+world.RepoAPI+"/actions/"+path, w.owen.Token, version, ""); r.status != want {
		w.t.Fatalf("%s %s: %d %s", method, path, r.status, r.raw)
	}
}

// reads checks a run, its jobs and its state in both APIs, for every viewer.
func (w actionsWriter) reads(run int64, status string, conclusion any) {
	w.t.Helper()
	path := fmt.Sprintf("/repos/%s/actions/runs/%d", world.RepoAPI, run)
	got := obj(w.cl.get(w.owen, path).body)
	if got["status"] != status || got["conclusion"] != conclusion {
		w.t.Errorf("run %d is %v %v, want %s %v", run, got["status"], got["conclusion"], status, conclusion)
	}
	entityAgrees(w.t, w.en, w.entities["workflow run"], fmt.Sprintf("%s#%d", world.RepoAPI, run), w.viewers...)
	entityAgrees(w.t, w.en, w.entities["workflow run's jobs"], fmt.Sprintf("%s#%d", world.RepoAPI, run), w.viewers...)
	for _, j := range list(obj(w.cl.get(w.owen, path+"/jobs").body)["jobs"]) {
		entityAgrees(w.t, w.en, w.entities["workflow job"], fmt.Sprintf("%s#%.0f", world.RepoAPI, num(obj(j)["id"])), w.viewers...)
	}
}

// TestActionsCancelsReadBackAcrossAPIs (card 308): a run cancelled, whose job that runs
// always() is left, and then by force, in each REST version.
func TestActionsCancelsReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newActionsWriter(t)
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		run := w.run()
		w.reads(run, "queued", nil)
		w.send(http.MethodPost, fmt.Sprintf("runs/%d/cancel", run), version, http.StatusAccepted)
		w.reads(run, "queued", nil)
		w.send(http.MethodPost, fmt.Sprintf("runs/%d/force-cancel", run), version, http.StatusAccepted)
		w.reads(run, "completed", "cancelled")
	}
}

// TestActionsDeletesReadBackAcrossAPIs (cards 309 and 317): a run whose logs are deleted
// reads the same in both APIs, a run deleted is found by neither, alone or in its workflow's list, and a workflow turned off and on reads the same
// in both, in each REST version.
func TestActionsDeletesReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newActionsWriter(t)
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		run := w.run()
		at := fmt.Sprintf("%s#%d", world.RepoAPI, run)
		id := num(obj(w.cl.get(w.owen, "/repos/"+world.RepoAPI+"/actions/workflows/w.yml").body)["id"])
		workflow := fmt.Sprintf("%s#%.0f", world.RepoAPI, id)
		for _, step := range [][2]string{{"disable", "disabled_manually"}, {"enable", "active"}} {
			w.send(http.MethodPut, "workflows/w.yml/"+step[0], version, http.StatusNoContent)
			if got := obj(w.cl.get(w.owen, "/repos/"+world.RepoAPI+"/actions/workflows/w.yml").body)["state"]; got != step[1] {
				t.Errorf("%s: %v", step[0], got)
			}
			entityAgrees(t, w.en, w.entities["workflow"], workflow, w.viewers...)
		}
		w.send(http.MethodPost, fmt.Sprintf("runs/%d/force-cancel", run), version, http.StatusAccepted)
		entityAgrees(t, w.en, w.entities["workflow's runs"], workflow, w.viewers...)
		w.send(http.MethodDelete, fmt.Sprintf("runs/%d/logs", run), version, http.StatusNoContent)
		w.reads(run, "completed", "cancelled")
		w.send(http.MethodDelete, fmt.Sprintf("runs/%d", run), version, http.StatusNoContent)
		for _, name := range []string{"workflow run", "workflow run's jobs"} {
			gone := w.entities[name]
			gone.restWant = func(*client, world.Viewer, string) outcome { return notFound }
			entityAgrees(t, w.en, gone, at, w.viewers...)
		}
		entityAgrees(t, w.en, w.entities["workflow's runs"], workflow, w.viewers...)
	}
}

// TestActionsArtifactDeletionReadsBack (card 331): an artifact deleted is gone from REST's
// lists, and the run that left it reads the same in both APIs, in each REST version. GraphQL
// has no artifacts.
func TestActionsArtifactDeletionReadsBack(t *testing.T) {
	t.Parallel()
	w := newActionsWriter(t)
	left := func() []any {
		return list(obj(w.cl.get(w.owen, "/repos/"+world.RepoAPI+"/actions/artifacts").body)["artifacts"])
	}
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		before := left()
		first := obj(before[0])
		w.send(http.MethodDelete, fmt.Sprintf("artifacts/%.0f", num(first["id"])), version, http.StatusNoContent)
		if after := left(); len(after) != len(before)-1 {
			t.Errorf("%d artifacts are left of %d", len(after), len(before))
		}
		entityAgrees(t, w.en, w.entities["workflow run"], fmt.Sprintf("%s#%.0f", world.RepoAPI, num(obj(first["workflow_run"])["id"])), w.viewers...)
	}
}

// TestActionsRerunsReadBackAcrossAPIs (card 313): a run again, all of it, its cancelled
// jobs and one job beside a copy, in each REST version: both APIs have the latest attempt.
func TestActionsRerunsReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newActionsWriter(t)
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		run := w.run()
		runs := fmt.Sprintf("runs/%d/", run)
		w.send(http.MethodPost, runs+"force-cancel", version, http.StatusAccepted)
		for _, again := range []string{"rerun", "rerun-failed-jobs", "job"} {
			if again == "job" {
				jobs := list(obj(w.cl.get(w.owen, "/repos/"+world.RepoAPI+"/actions/"+runs+"jobs").body)["jobs"])
				if len(jobs) == 0 {
					t.Fatal("the run has no jobs")
				}
				first := obj(jobs[0])
				w.send(http.MethodPost, fmt.Sprintf("jobs/%.0f/rerun", num(first["id"])), version, http.StatusCreated)
			} else {
				w.send(http.MethodPost, runs+again, version, http.StatusCreated)
			}
			w.reads(run, "queued", nil)
			w.send(http.MethodPost, runs+"force-cancel", version, http.StatusAccepted)
			w.reads(run, "completed", "cancelled")
		}
	}
}

// TestDispatchesReadBackAcrossAPIs (card 338): the run that each of the two dispatches starts
// reads the same in both APIs, in each REST version.
func TestDispatchesReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newActionsWriter(t)
	// on: [workflow_dispatch, repository_dispatch], with one job.
	w.en.appendEvents(eventlog.By("owen", prdomain.FileCommitted{Repo: world.RepoAPI, Branch: "main", Path: ".github/workflows/hand.yml", ContentBase64: "b246IFt3b3JrZmxvd19kaXNwYXRjaCwgcmVwb3NpdG9yeV9kaXNwYXRjaF0Kam9iczoge2E6IHtydW5zLW9uOiB4LCBzdGVwczogW3tydW46IGF9XX19Cg==", Message: "By hand"}))
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		for path, sent := range map[string]struct {
			body string
			want int
		}{
			"/actions/workflows/hand.yml/dispatches": {`{"ref":"main","return_run_details":true}`, http.StatusOK},
			"/dispatches":                            {`{"event_type":"go"}`, http.StatusNoContent},
		} {
			if r := w.cl.send(http.MethodPost, "/repos/"+world.RepoAPI+path, w.owen.Token, version, sent.body); r.status != sent.want {
				t.Fatalf("POST %s: %d %s", path, r.status, r.raw)
			}
			latest := obj(list(obj(w.cl.get(w.owen, "/repos/"+world.RepoAPI+"/actions/runs").body)["workflow_runs"])[0])
			w.reads(int64(num(latest["id"])), "queued", nil)
		}
	}
}

// TestWorkflowPermissionsReadBack (card 325): what a workflow's token may do by default, set
// of an organisation and then of a repository, in each REST version. GraphQL has none of it.
func TestWorkflowPermissionsReadBack(t *testing.T) {
	t.Parallel()
	w := newActionsWriter(t)
	w.en.appendEvents(eventlog.By("owen", orgdomain.TokenIssued{Token: "owen-org", Login: "owen", Scopes: []string{"admin:org", "repo"}}))
	owner := world.Viewer{Kind: "an owner with admin:org", Login: world.Owner, Token: "owen-org"}
	for i, version := range []string{"2022-11-28", "2026-03-10"} {
		body := []string{`{"default_workflow_permissions":"write","can_approve_pull_request_reviews":true}`, `{"default_workflow_permissions":"read","can_approve_pull_request_reviews":false}`}[i]
		for _, of := range []string{"/orgs/" + world.Org, "/repos/" + world.RepoAPI} {
			path := of + "/actions/permissions/workflow"
			if r := w.cl.send(http.MethodPut, path, owner.Token, version, body); r.status != http.StatusNoContent {
				t.Fatalf("PUT %s: %d %s", path, r.status, r.raw)
			}
			got := obj(w.cl.get(owner, path).body)
			if want := i == 0; got["can_approve_pull_request_reviews"] != want || (got["default_workflow_permissions"] == "write") != want {
				t.Errorf("%s in %s: %v after %s", path, version, got, body)
			}
		}
	}
}

// TestVariablesReadBack (card 379): the configuration variables of a repository and of an
// organisation, each write followed by the read that shows it, in each REST version.
// GraphQL has none of it.
func TestVariablesReadBack(t *testing.T) {
	t.Parallel()
	w := newActionsWriter(t)
	w.en.appendEvents(eventlog.By("owen", orgdomain.TokenIssued{Token: "owen-vars", Login: "owen", Scopes: []string{"admin:org", "repo"}}))
	owner := world.Viewer{Kind: "an owner with admin:org", Login: world.Owner, Token: "owen-vars"}
	repoID := num(obj(w.cl.get(owner, "/repos/"+world.RepoAPI).body)["id"])
	for i, version := range []string{"2022-11-28", "2026-03-10"} {
		name := fmt.Sprintf("TIER_%d", i)
		send := func(method, path, body string, status int) {
			t.Helper()
			if r := w.cl.send(method, path, owner.Token, version, body); r.status != status {
				t.Fatalf("%s %s: %d %s", method, path, r.status, r.raw)
			}
		}
		value := func(path string) any { return obj(w.cl.get(owner, path).body)["value"] }
		repo, org := "/repos/"+world.RepoAPI+"/actions/variables", "/orgs/"+world.Org+"/actions/variables"
		send(http.MethodPost, repo, fmt.Sprintf(`{"name":%q,"value":"one"}`, name), http.StatusCreated)
		send(http.MethodPatch, repo+"/"+name, `{"value":"two"}`, http.StatusNoContent)
		if got := value(repo + "/" + name); got != "two" {
			t.Errorf("%s: the repository's variable reads %v", version, got)
		}
		send(http.MethodDelete, repo+"/"+name, "", http.StatusNoContent)
		if n := num(obj(w.cl.get(owner, repo).body)["total_count"]); n != 0 {
			t.Errorf("%s: %v variables after the deletion", version, n)
		}
		send(http.MethodPost, org, fmt.Sprintf(`{"name":%q,"value":"one","visibility":"all"}`, name), http.StatusCreated)
		send(http.MethodPatch, org+"/"+name, `{"value":"two","visibility":"selected"}`, http.StatusNoContent)
		send(http.MethodPut, fmt.Sprintf("%s/%s/repositories/%.0f", org, name, repoID), "", http.StatusNoContent)
		selected := func() float64 { return num(obj(w.cl.get(owner, org+"/"+name+"/repositories").body)["total_count"]) }
		shared := func() float64 {
			return num(obj(w.cl.get(owner, "/repos/"+world.RepoAPI+"/actions/organization-variables").body)["total_count"])
		}
		if value(org+"/"+name) != "two" || selected() != 1 || shared() != 1 {
			t.Errorf("%s: the organisation's variable reads %v, for %v repositories, and the repository reads %v", version, value(org+"/"+name), selected(), shared())
		}
		send(http.MethodDelete, fmt.Sprintf("%s/%s/repositories/%.0f", org, name, repoID), "", http.StatusNoContent)
		if selected() != 0 || shared() != 0 {
			t.Errorf("%s: %v repositories selected after the removal, and the repository reads %v", version, selected(), shared())
		}
		send(http.MethodPut, org+"/"+name+"/repositories", fmt.Sprintf(`{"selected_repository_ids":[%.0f]}`, repoID), http.StatusNoContent)
		if selected() != 1 {
			t.Errorf("%s: %v repositories selected after the set", version, selected())
		}
		send(http.MethodDelete, org+"/"+name, "", http.StatusNoContent)
		if n := num(obj(w.cl.get(owner, org).body)["total_count"]); n != 0 {
			t.Errorf("%s: %v variables of the organisation after the deletion", version, n)
		}
	}
}

// TestSecretsReadBack (card 381): the secrets of a repository and of an organisation,
// sealed for the key that the API gives, each write followed by the read that shows it, in
// each REST version. GraphQL has none of it.
func TestSecretsReadBack(t *testing.T) { //nolint:funlen // every write of a secret, and the read after it
	t.Parallel()
	w := newActionsWriter(t)
	w.en.appendEvents(eventlog.By("owen", orgdomain.TokenIssued{Token: "owen-secrets", Login: "owen", Scopes: []string{"admin:org", "repo"}}))
	owner := world.Viewer{Kind: "an owner with admin:org", Login: world.Owner, Token: "owen-secrets"}
	repoID := num(obj(w.cl.get(owner, "/repos/"+world.RepoAPI).body)["id"])
	sealed := func(under, value, more string) string {
		t.Helper()
		got := obj(w.cl.get(owner, under+"/public-key").body)
		key, err := sealedbox.ForPublic(fmt.Sprint(got["key"]))
		if err != nil {
			t.Fatal(err)
		}
		box, err := key.Seal([]byte(value), bytes.NewReader(make([]byte, 32)))
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf(`{"encrypted_value":%q,"key_id":%q%s}`, base64.StdEncoding.EncodeToString(box), fmt.Sprint(got["key_id"]), more)
	}
	for i, version := range []string{"2022-11-28", "2026-03-10"} {
		name := fmt.Sprintf("TOKEN_%d", i)
		send := func(method, path, body string, status int) {
			t.Helper()
			if r := w.cl.send(method, path, owner.Token, version, body); r.status != status {
				t.Fatalf("%s %s: %d %s", method, path, r.status, r.raw)
			}
		}
		count := func(path string) float64 { return num(obj(w.cl.get(owner, path).body)["total_count"]) }
		repo, org := "/repos/"+world.RepoAPI+"/actions/secrets", "/orgs/"+world.Org+"/actions/secrets"
		send(http.MethodPut, repo+"/"+name, sealed(repo, "one", ""), http.StatusCreated)
		send(http.MethodPut, repo+"/"+name, sealed(repo, "two", ""), http.StatusNoContent)
		if got := obj(w.cl.get(owner, repo+"/"+name).body); got["name"] != name || got["value"] != nil || count(repo) != 1 {
			t.Errorf("%s: the repository's secret reads %v", version, got)
		}
		send(http.MethodDelete, repo+"/"+name, "", http.StatusNoContent)
		if n := count(repo); n != 0 {
			t.Errorf("%s: %v secrets after the deletion", version, n)
		}
		send(http.MethodPut, org+"/"+name, sealed(org, "one", `,"visibility":"selected"`), http.StatusCreated)
		send(http.MethodPut, fmt.Sprintf("%s/%s/repositories/%.0f", org, name, repoID), "", http.StatusNoContent)
		shared := "/repos/" + world.RepoAPI + "/actions/organization-secrets"
		if count(org+"/"+name+"/repositories") != 1 || count(shared) != 1 {
			t.Errorf("%s: %v repositories selected, and the repository reads %v", version, count(org+"/"+name+"/repositories"), count(shared))
		}
		send(http.MethodDelete, fmt.Sprintf("%s/%s/repositories/%.0f", org, name, repoID), "", http.StatusNoContent)
		if count(org+"/"+name+"/repositories") != 0 || count(shared) != 0 {
			t.Errorf("%s: %v repositories selected after the removal, and the repository reads %v", version, count(org+"/"+name+"/repositories"), count(shared))
		}
		send(http.MethodPut, org+"/"+name+"/repositories", fmt.Sprintf(`{"selected_repository_ids":[%.0f]}`, repoID), http.StatusNoContent)
		if n := count(org + "/" + name + "/repositories"); n != 1 {
			t.Errorf("%s: %v repositories selected after the set", version, n)
		}
		send(http.MethodDelete, org+"/"+name, "", http.StatusNoContent)
		if n := count(org); n != 0 {
			t.Errorf("%s: %v secrets of the organisation after the deletion", version, n)
		}
	}
}

// TestActionsEnabledReadBack (card 382): whether Actions is on, set of a repository and by
// its organisation's policy, each write followed by the read that shows it, in each REST
// version. GraphQL has none of it.
func TestActionsEnabledReadBack(t *testing.T) {
	t.Parallel()
	w := newActionsWriter(t)
	w.en.appendEvents(eventlog.By("owen", orgdomain.TokenIssued{Token: "owen-policy", Login: "owen", Scopes: []string{"admin:org", "repo"}}))
	owner := world.Viewer{Kind: "an owner with admin:org", Login: world.Owner, Token: "owen-policy"}
	repoID := num(obj(w.cl.get(owner, "/repos/"+world.RepoAPI).body)["id"])
	repo, org := "/repos/"+world.RepoAPI+"/actions/permissions", "/orgs/"+world.Org+"/actions/permissions"
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		send := func(method, path, body string) {
			t.Helper()
			if r := w.cl.send(method, path, owner.Token, version, body); r.status != http.StatusNoContent {
				t.Fatalf("%s %s: %d %s", method, path, r.status, r.raw)
			}
		}
		enabled := func(want bool, after string) {
			t.Helper()
			if got := obj(w.cl.get(owner, repo).body)["enabled"]; got != want {
				t.Errorf("%s: Actions enabled in the repository reads %v after %s", version, got, after)
			}
		}
		send(http.MethodPut, repo, `{"enabled":false}`)
		enabled(false, "turning it off")
		send(http.MethodPut, repo, `{"enabled":true,"allowed_actions":"all"}`)
		enabled(true, "turning it on")
		send(http.MethodPut, org, `{"enabled_repositories":"selected"}`)
		enabled(false, "the organisation selecting none")
		send(http.MethodPut, fmt.Sprintf("%s/repositories/%.0f", org, repoID), "")
		enabled(true, "the organisation selecting it")
		send(http.MethodDelete, fmt.Sprintf("%s/repositories/%.0f", org, repoID), "")
		enabled(false, "the organisation selecting it no more")
		send(http.MethodPut, org+"/repositories", fmt.Sprintf(`{"selected_repository_ids":[%.0f]}`, repoID))
		if n := num(obj(w.cl.get(owner, org+"/repositories").body)["total_count"]); n != 1 {
			t.Errorf("%s: %v repositories selected after the set", version, n)
		}
		send(http.MethodPut, org+"/repositories", `{"selected_repository_ids":[]}`)
		send(http.MethodPut, org, `{"enabled_repositories":"all"}`)
		if got := obj(w.cl.get(owner, org).body)["enabled_repositories"]; got != "all" {
			t.Errorf("%s: the organisation's policy reads %v", version, got)
		}
	}
}

// TestActionsSettingsReadBack (card 383): for how long artifacts and logs are kept and
// whose fork pull requests wait, set of an organisation and then of a repository, in each
// REST version. GraphQL has none of it.
func TestActionsSettingsReadBack(t *testing.T) {
	t.Parallel()
	w := newActionsWriter(t)
	w.en.appendEvents(eventlog.By("owen", orgdomain.TokenIssued{Token: "owen-settings", Login: "owen", Scopes: []string{"admin:org", "repo"}}))
	owner := world.Viewer{Kind: "an owner with admin:org", Login: world.Owner, Token: "owen-settings"}
	for i, version := range []string{"2022-11-28", "2026-03-10"} {
		days := float64(40 - 10*i)
		policy := []string{"all_external_contributors", "first_time_contributors"}[i]
		for _, of := range []string{"/orgs/" + world.Org, "/repos/" + world.RepoAPI} {
			kept, waits := of+"/actions/permissions/artifact-and-log-retention", of+"/actions/permissions/fork-pr-contributor-approval"
			for path, body := range map[string]string{kept: fmt.Sprintf(`{"days":%.0f}`, days), waits: fmt.Sprintf(`{"approval_policy":%q}`, policy)} {
				if r := w.cl.send(http.MethodPut, path, owner.Token, version, body); r.status != http.StatusNoContent {
					t.Fatalf("PUT %s: %d %s", path, r.status, r.raw)
				}
			}
			if got := obj(w.cl.get(owner, kept).body)["days"]; got != days {
				t.Errorf("%s in %s: %v days, want %v", kept, version, got, days)
			}
			if got := obj(w.cl.get(owner, waits).body)["approval_policy"]; got != policy {
				t.Errorf("%s in %s: %v, want %s", waits, version, got, policy)
			}
		}
	}
}
