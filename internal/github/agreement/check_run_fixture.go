package agreement

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const (
	checkBuildRef    = "rework-config"
	checkRunStaleAge = 14 * 24 * time.Hour
	opsCheckPull     = world.RepoOps + "#2"
	actionsCheckRef  = world.RepoAPI + "@rework-routes"
	actionsCheckPull = world.RepoAPI + "#11"
)

// checkRunFixture lives only in the checks shard and its writes test. The
// rest of agreement sees the unmodified base world. Two attempts of the
// same name exercise latest vs. all; two annotations exercise pagination
// and append-on-update; runs on a private branch and PR head exercise visibility.
type checkRunFixture struct {
	head                       string
	build, retry, ops          string
	suiteID, opsSuiteID, appID float64
}

func (f checkRunFixture) suiteSubjects() []string {
	if f.head == "" {
		return nil // this shard has no check fixture
	}
	return []string{
		fmt.Sprintf("%s@%s#%.0f", world.RepoAPI, checkBuildRef, f.suiteID),
		fmt.Sprintf("%s@main#%.0f", world.RepoOps, f.opsSuiteID),
		world.RepoAPI + "#" + missingCheckID,
		missingRepo + "#" + missingCheckID,
	}
}

func writeCheckRun(c *client, method, path, body string, want int) map[string]any {
	c.t.Helper()
	r := c.send(method, path, world.CIAppToken, "", body)
	if r.status != want {
		c.t.Fatalf("fixture %s %s: got %d, want %d: %s", method, path, r.status, want, trim(r.raw))
	}
	return obj(r.body)
}

func createCheckRun(c *client, repo, body string) (string, map[string]any) {
	c.t.Helper()
	o := writeCheckRun(c, http.MethodPost, "/repos/"+repo+"/check-runs", body, http.StatusCreated)
	id := num(o["id"])
	if id == 0 {
		c.t.Fatalf("fixture %s: create returned no run ID: %v", repo, o)
	}
	return fmt.Sprintf("%s#%.0f", repo, id), o
}

func queueCheckRun(c *client, repo, name, sha string) (string, map[string]any) {
	c.t.Helper()
	return createCheckRun(c, repo, fmt.Sprintf(`{"name":%q,"head_sha":%q,"status":"queued"}`, name, sha))
}

func tellCheckRuns(t *testing.T, en *env) checkRunFixture {
	t.Helper()
	c := en.client(t, "", 100)
	owner := viewerNamed(world.Owner)
	sha := func(repo, branch string) string {
		t.Helper()
		id, failed := restRev(c, owner, repo, branch)
		if failed != nil {
			t.Fatalf("fixture %s@%s: %s", repo, branch, trim(failed.detail))
		}
		return id
	}
	head := sha(world.RepoAPI, checkBuildRef)
	opsHead := sha(world.RepoOps, "main")
	start := fmt.Sprintf(`{"name":"build","head_sha":%q,"status":"queued","output":{
		"title":"Build","summary":"Queued","annotations":[
			{"path":"config.go","start_line":1,"end_line":1,"annotation_level":"notice","message":"queued"}
		]}}`, head)
	build, created := createCheckRun(c, world.RepoAPI, start)
	writeCheckRun(c, http.MethodPatch, checkRunPath(build), `{"status":"in_progress"}`, http.StatusOK)
	writeCheckRun(c, http.MethodPatch, checkRunPath(build), `{"conclusion":"failure","output":{
		"title":"Build failed","summary":"Config invalid","annotations":[
			{"path":"config.go","start_line":2,"end_line":3,"annotation_level":"failure","message":"invalid config"}
		]}}`, http.StatusOK)
	retry, _ := queueCheckRun(c, world.RepoAPI, "build", head)
	ops, opsCreated := queueCheckRun(c, world.RepoOps, "ops-build", opsHead)
	_, _ = queueCheckRun(c, world.RepoOps, "ops-pr-build", sha(world.RepoOps, "oncall-rota")) // ops#2, distinct from main
	f := checkRunFixture{
		head: head, build: build, retry: retry, ops: ops,
		suiteID: num(obj(created["check_suite"])["id"]), opsSuiteID: num(obj(opsCreated["check_suite"])["id"]),
		appID: num(obj(created["app"])["id"]),
	}
	if f.suiteID == 0 || f.opsSuiteID == 0 || f.appID == 0 {
		t.Fatalf("create did not return suite and App IDs: %+v", f)
	}
	return f
}

// Give PR #3's base branch required statuses, by its protection rule and by a
// ruleset alone (ci/docs, tellRulesets), and one that isn't, without
// changing what is on the pull request's head.
func tellRequiredStatuses(en *env) {
	en.t.Helper()
	c := en.client(en.t, "", 100)
	en.appendEvents(eventlog.By("owen", prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, DismissStale: true}, Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "CI/Build"}}}}}))
	owner := viewerNamed(world.Owner)
	main, failed := restRev(c, owner, world.RepoAPI, "main")
	if failed != nil {
		en.t.Fatalf("required statuses fixture: %s", trim(failed.detail))
	}
	for _, context := range []string{"ci/build", "ci/lint", "ci/docs"} {
		body := fmt.Sprintf(`{"state":"success","context":%q}`, context)
		if r := c.send(http.MethodPost, "/repos/"+world.RepoAPI+"/statuses/"+main, owner.Token, "", body); r.status != http.StatusCreated {
			en.t.Fatalf("required statuses fixture: %d %s", r.status, trim(r.raw))
		}
	}
}
