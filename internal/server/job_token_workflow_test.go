package server

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/random"
	"github.com/google/go-containerregistry/pkg/v1/remote"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain/pkgtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/container"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/npm"
	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const (
	actionsBot   = "github-actions[bot]"
	jobTokenPath = "/_twin/actions/token"
)

// jobTokens is a harness that plays runners on the base world, and what they do with the
// token each job is given.
type jobTokens struct {
	t *testing.T
	f *fixture
}

func newJobTokens(t *testing.T, events []byte, now time.Time, opts ...Option) jobTokens {
	t.Helper()
	clk, err := clock.NewStep(now, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return jobTokens{t, serveTwin(t, "", events, twin.Config{Clock: clk, Blobs: newLogStore(t, t.TempDir())}, opts...)}
}

func jobTokensStart() time.Time { return time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC) }

// call is an API request with a token, whose status has to be want.
func (j jobTokens) call(token, method, path, body string, want int) map[string]any {
	j.t.Helper()
	r := j.f.do(method, path, token, body)
	if r.status != want {
		j.t.Fatalf("%s %s: %d %s, want %d", method, path, r.status, r.body, want)
	}
	var out map[string]any
	if strings.HasPrefix(r.body, "{") {
		if err := json.Unmarshal([]byte(r.body), &out); err != nil {
			j.t.Fatal(err)
		}
	}
	return out
}

// run has a person's run of one job made, with what the plan says of it beside its name,
// and is the job's ID.
func (j jobTokens) run(actor, repo, event, sha, branch, more string) int64 {
	j.t.Helper()
	tell(j.t, j.f, fmt.Sprintf(`{"actor":%q,"type":"workflow_run_requested","payload":{"repo":%q,"path":".github/workflows/bot.yml","name":"Bot","event":%q,"sha":%q,"branch":%q,"title":"Bot","jobs":[%s]}}`,
		actor, repo, event, sha, branch, job("bot", more)))
	runs := j.call(world.Token(actor), http.MethodGet, "/repos/"+repo+"/actions/runs", "", http.StatusOK)
	run := child(j.t, runs, "workflow_runs")
	jobs := j.call(world.Token(actor), http.MethodGet, fmt.Sprintf("/repos/%s/actions/runs/%.0f/jobs", repo, run["id"]), "", http.StatusOK)
	return int64(child(j.t, jobs, "jobs")["id"].(float64)) //nolint:forcetypeassert // a test's
}

// child is the first object of a list.
func child(t *testing.T, o map[string]any, key string) map[string]any {
	t.Helper()
	l, _ := o[key].([]any)
	if len(l) == 0 {
		t.Fatalf("no %s in %v", key, o)
	}
	return l[0].(map[string]any) //nolint:forcetypeassert // a test's
}

func (j jobTokens) report(repo string, job int64, members string) {
	j.t.Helper()
	tell(j.t, j.f, fmt.Sprintf(`{"actor":%q,"type":"check_run_updated","payload":{"repo":%q,"run":%d,%s}}`, actionsBot, repo, job, members))
}

type issuedJobToken struct {
	Token       string            `json:"token"`
	ExpiresAt   time.Time         `json:"expires_at"`
	Permissions map[string]string `json:"permissions"`
	Repository  string            `json:"repository"`
	Job         int64             `json:"job"`
}

// starts has a runner take a job, and ask for its token.
func (j jobTokens) starts(repo string, job int64) issuedJobToken {
	j.t.Helper()
	j.report(repo, job, `"status":"in_progress",`+jobRunner)
	var out issuedJobToken
	readerDecode(j.t, j.f.do(http.MethodPost, jobTokenPath, "", fmt.Sprintf(`{"job":%d}`, job)), http.StatusCreated, &out)
	return out
}

func (j jobTokens) head(repo, branch string) string {
	j.t.Helper()
	ref := j.call(world.Token(world.Alice), http.MethodGet, "/repos/"+repo+"/git/ref/heads/"+branch, "", http.StatusOK)
	return ref["object"].(map[string]any)["sha"].(string) //nolint:forcetypeassert // a test's
}

// TestConsumerWorksWithAJobsToken is a workflow's job on a pull request, a review bot that
// has nothing but its GITHUB_TOKEN: it comments, reviews, sets a status, makes a check run
// and pushes a fix, all as github-actions[bot], and is refused what it may not do. Once the
// job is over the token is good for nothing, anywhere. What it did names its job in the
// log, which loads as the same world.
//
// Documented: what the token is, its permissions, its repository and its end. Believed: the
// refusals' words, whose suite the check run is in. No recording.
// https://docs.github.com/en/actions/tutorials/authenticate-with-github_token
// https://docs.github.com/en/actions/concepts/security/github_token
func TestConsumerWorksWithAJobsToken(t *testing.T) { //nolint:funlen,cyclop,gocognit // one story, step by step
	t.Parallel()
	gittest.Require(t)
	j := newJobTokens(t, world.BaseJSONL(), jobTokensStart(), WithGitDir(t.TempDir()))
	const api = "/repos/" + world.RepoAPI
	pull := j.call(world.Token(world.Alice), http.MethodGet, api+"/pulls/3", "", http.StatusOK)["head"].(map[string]any) //nolint:forcetypeassert // a test's
	sha, branch := pull["sha"].(string), pull["ref"].(string)                                                            //nolint:forcetypeassert // a test's
	j.call(world.Token(world.Owner), http.MethodPost, api+"/hooks", `{"config":{"url":"http://127.0.0.1:9/","content_type":"json"},"events":["*"]}`, http.StatusCreated)
	id := j.run(world.Alice, world.RepoAPI, "pull_request", sha, branch,
		`,"permissions":{"checks":"write","contents":"write","pull_requests":"write","statuses":"write"}`)
	if r := j.f.do(http.MethodPost, jobTokenPath, "", fmt.Sprintf(`{"job":%d}`, id)); r.status != http.StatusUnprocessableEntity || !strings.Contains(r.body, "isn't in progress") {
		t.Errorf("the token of a queued job: %d %s", r.status, r.body)
	}
	got := j.starts(world.RepoAPI, id)
	want := map[string]string{"checks": "write", "contents": "write", "metadata": "read", "pull_requests": "write", "statuses": "write"}
	if !strings.HasPrefix(got.Token, "ghs_") || !maps.Equal(got.Permissions, want) || got.Repository != world.RepoAPI || got.Job != id ||
		got.ExpiresAt.Sub(j.f.twin.ReadClock().Now).Round(time.Hour) != 24*time.Hour {
		t.Fatalf("the job's token is %+v", got)
	}
	if r := j.f.do(http.MethodPost, jobTokenPath, "", fmt.Sprintf(`{"job":%d}`, id)); r.status != http.StatusUnprocessableEntity {
		t.Errorf("a second token of the job: %d %s", r.status, r.body)
	}
	began := j.f.twin.Status().Seq

	// What it does, and as whom.
	byBot := func(what string, by any) {
		t.Helper()
		if u, _ := by.(map[string]any); u["login"] != actionsBot || u["type"] != "Bot" {
			t.Errorf("%s is by %v", what, by)
		}
	}
	comment := j.call(got.Token, http.MethodPost, api+"/issues/3/comments", `{"body":"Looking."}`, http.StatusCreated)
	byBot("the comment", comment["user"])
	if app, _ := comment["performed_via_github_app"].(map[string]any); app["slug"] != "github-actions" {
		t.Errorf("the comment's App is %v", comment["performed_via_github_app"])
	}
	byBot("the review", j.call(got.Token, http.MethodPost, api+"/pulls/3/reviews", `{"event":"COMMENT","body":"One thing."}`, http.StatusOK)["user"])
	byBot("the status", j.call(got.Token, http.MethodPost, api+"/statuses/"+sha, `{"state":"pending","context":"bot"}`, http.StatusCreated)["creator"])
	check := j.call(got.Token, http.MethodPost, api+"/check-runs", fmt.Sprintf(`{"name":"report","head_sha":%q,"status":"in_progress"}`, sha), http.StatusCreated)
	checkID := int64(check["id"].(float64)) //nolint:forcetypeassert // a test's
	if !strings.HasSuffix(fmt.Sprint(check["html_url"]), fmt.Sprintf("/runs/%d", checkID)) || strings.Contains(fmt.Sprint(check["html_url"]), "/actions/") {
		t.Errorf("the check run's page is a job's: %v", check["html_url"])
	}
	j.call(got.Token, http.MethodPatch, fmt.Sprintf("%s/check-runs/%d", api, checkID), `{"conclusion":"failure"}`, http.StatusOK)
	j.call(world.Token(world.Alice), http.MethodGet, fmt.Sprintf("%s/actions/jobs/%d", api, checkID), "", http.StatusNotFound)

	dir := t.TempDir()
	git := func(args ...string) string { t.Helper(); return runGit(t, dir, args...) }
	git("clone", "--quiet", "--branch", branch, strings.Replace(j.f.srv.URL, "://", "://x-access-token:"+got.Token+"@", 1)+"/"+world.RepoAPI+".git", ".")
	commit := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, path), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		git("add", path)
		git("-c", "user.name=bot", "-c", "user.email=bot@example.com", "commit", "--quiet", "--message", "Change "+path)
	}
	commit("FIXED.md", "Fixed.\n")
	git("push", "--quiet", "origin", branch)
	if at := j.head(world.RepoAPI, branch); at != strings.TrimSpace(git("rev-parse", "HEAD")) {
		t.Errorf("%s is at %s after the push", branch, at)
	}

	// Its run knows nothing of any of it.
	if jobs := j.call(got.Token+"", http.MethodGet, api+"/commits/"+sha+"/check-runs?check_name=bot", "", http.StatusOK); child(t, jobs, "check_runs")["status"] != "in_progress" {
		t.Errorf("the job: %v", jobs)
	}

	// What it can't.
	twintest.WantNothingAppended(t, j.f.twin, func() {
		for _, c := range []struct {
			what, method, path, body string
			status                   int
		}{
			{"a run cancelled without actions", http.MethodPost, api + "/actions/runs/1/cancel", "", http.StatusForbidden},
			{"another repository's", http.MethodPost, "/repos/" + world.RepoDotfiles + "/statuses/" + sha, `{"state":"success"}`, http.StatusForbidden},
			{"a private one", http.MethodGet, "/repos/" + world.RepoOps, "", http.StatusNotFound},
			{"a person's", http.MethodGet, "/user", "", http.StatusForbidden},
			{"an approval", http.MethodPost, api + "/pulls/3/reviews", `{"event":"APPROVE"}`, http.StatusNotImplemented},
			{"its own job's check run", http.MethodPatch, fmt.Sprintf("%s/check-runs/%d", api, id), `{"conclusion":"success"}`, http.StatusNotImplemented},
			{"a check run on another commit", http.MethodPost, api + "/check-runs", fmt.Sprintf(`{"name":"x","head_sha":%q}`, j.head(world.RepoAPI, "main")), http.StatusNotImplemented},
			{"a workflow's settings", http.MethodGet, api + "/actions/permissions/workflow", "", http.StatusForbidden},
		} {
			if r := j.f.do(c.method, c.path, got.Token, c.body); r.status != c.status {
				t.Errorf("%s: %d %s, want %d", c.what, r.status, r.body, c.status)
			}
		}
		commit(".github/workflows/bot.yml", "on: push\n")
		if said := refusedPush(t, dir, nil, "origin", branch); !strings.Contains(said, "refusing to allow a GitHub App to create or update workflow `.github/workflows/bot.yml` without `workflows` permission") {
			t.Errorf("a push of a workflow says %s", said)
		}
	})
	if r := j.f.do(http.MethodGet, api, got.Token, ""); r.header.Get("X-Ratelimit-Limit") != "1000" {
		t.Errorf("its limit is %s", r.header.Get("X-Ratelimit-Limit"))
	}
	const authors = `{ repository(owner: "acme", name: "api") { pullRequest(number: 3) { comments(last: 1) { nodes { body author { __typename login } } } } } rateLimit { limit } }`
	if r := j.f.query(got.Token, authors); !strings.Contains(r.body, `{"body":"Looking.","author":{"__typename":"Bot","login":"github-actions"}}`) || !strings.Contains(r.body, `"limit":1000`) {
		t.Errorf("over GraphQL: %s", r.body)
	}
	for _, ev := range j.f.twin.EventsAfter(began) {
		if ev.Actor != actionsBot || ev.Job != id {
			t.Errorf("event %d, %s, is by %s in job %d", ev.Seq, ev.Type(), ev.Actor, ev.Job)
		}
	}

	told := map[string]bool{}
	for _, d := range owedAfter(t, j.f, began) {
		if d.Body == "" {
			continue // withheld: whether a push that dismisses an approval says so isn't known (W5)
		}
		told[d.Event] = true
		var payload struct {
			Sender struct {
				Login string `json:"login"`
				Type  string `json:"type"`
			} `json:"sender"`
		}
		if err := json.Unmarshal([]byte(d.Body), &payload); err != nil || payload.Sender.Login != actionsBot || payload.Sender.Type != "Bot" {
			t.Errorf("%s %s is sent by %+v (%v)", d.Event, d.Action, payload.Sender, err)
		}
	}
	if !told["issue_comment"] || !told["check_run"] || !told["push"] || !told["status"] || told["workflow_job"] || told["workflow_run"] {
		t.Errorf("its webhooks are %v", told)
	}

	// It ends with its job, and a log that says otherwise is refused.
	seq := j.f.twin.Status().Seq
	j.report(world.RepoAPI, id, `"conclusion":"success"`)
	for what, status := range map[string]int{
		"REST": j.f.do(http.MethodGet, api, got.Token, "").status, "GraphQL": j.f.query(got.Token, authors).status,
		"git": j.f.doWith(http.MethodGet, "/"+world.RepoAPI+".git/info/refs?service=git-upload-pack", "", func(r *http.Request) { r.SetBasicAuth("x-access-token", got.Token) }).status,
	} {
		if status != http.StatusUnauthorized {
			t.Errorf("%s takes the token of a job that is over: %d", what, status)
		}
	}
	if evs := j.f.twin.EventsAfter(seq); len(evs) != 1 {
		t.Errorf("the job's end brings on %d events", len(evs))
	}
	late := fmt.Sprintf(`{"actor":%q,"job":%d,"type":"issue_comment_posted","payload":{"repo":"acme/api","number":3,"body":"Late."}}`, actionsBot, id)
	if r := j.f.do(http.MethodPost, "/_twin/events", "", late); r.status != http.StatusUnprocessableEntity || !strings.Contains(r.body, "no token that is good now") {
		t.Errorf("a comment after the end: %d %s", r.status, r.body)
	}
	run := child(t, j.call(world.Token(world.Alice), http.MethodGet, api+"/actions/runs", "", http.StatusOK), "workflow_runs")
	if run["status"] != "completed" || run["conclusion"] != "success" {
		t.Errorf("the run, beside a check run that failed: %v %v", run["status"], run["conclusion"])
	}

	saved := j.f.do(http.MethodGet, "/_twin/events", "", "").body
	again := newJobTokens(t, []byte(saved), j.f.twin.ReadClock().Now)
	if again.f.do(http.MethodGet, "/_twin/events", "", "").body != saved {
		t.Error("the saved log loads as another")
	}
	for _, path := range []string{api + "/issues/3/comments", api + "/commits/" + sha + "/check-runs", api + "/commits/" + sha + "/statuses"} {
		one, two := j.f.do(http.MethodGet, path, world.Token(world.Alice), "").body, again.f.do(http.MethodGet, path, world.Token(world.Alice), "").body
		if strings.ReplaceAll(one, j.f.srv.URL, "") != strings.ReplaceAll(two, again.f.srv.URL, "") {
			t.Errorf("%s isn't the same after a replay", path)
		}
	}
}

// TestJobTokenPermissions: what a job's token may do, by its plan, by the settings of its
// repository and its organisation, and for a fork's pull request; in a person's repository
// too; and that it lasts a day at most.
func TestJobTokenPermissions(t *testing.T) { //nolint:funlen // one table, each row from the last
	t.Parallel()
	j := newJobTokens(t, world.BaseJSONL(), jobTokensStart())
	tell(t, j.f, `{"actor":"owen","type":"token_issued","payload":{"token":"owen-org","login":"owen","scopes":["admin:org","repo"]}}`)
	put := func(path, body string, want int) {
		t.Helper()
		j.call("owen-org", http.MethodPut, path+"/actions/permissions/workflow", body, want)
	}
	main := j.head(world.RepoAPI, "main")
	issue := func(actor, repo, event, sha, branch, more string) issuedJobToken {
		t.Helper()
		return j.starts(repo, j.run(actor, repo, event, sha, branch, more))
	}
	onMain := func(more string) map[string]string {
		t.Helper()
		return issue(world.Alice, world.RepoAPI, "push", main, "main", more).Permissions
	}
	restricted := map[string]string{"contents": "read", "metadata": "read", "packages": "read"}
	is := func(what string, got, want map[string]string) {
		t.Helper()
		if !maps.Equal(got, want) {
			t.Errorf("%s: %v, want %v", what, got, want)
		}
	}
	is("by default", onMain(""), restricted)
	is("none", onMain(`,"permissions":{}`), map[string]string{"metadata": "read"})
	is("as the plan says", onMain(`,"permissions":{"issues":"write"}`), map[string]string{"issues": "write", "metadata": "read"})

	put("/repos/"+world.RepoAPI, `{"default_workflow_permissions":"write"}`, http.StatusConflict)
	put("/orgs/"+world.Org, `{"default_workflow_permissions":"write"}`, http.StatusNoContent)
	if got := onMain(""); got["contents"] != "write" || got["vulnerability_alerts"] != "read" || got["id_token"] != "" || len(got) != 17 {
		t.Errorf("with the permissive default: %v", got)
	}
	put("/repos/"+world.RepoAPI, `{"default_workflow_permissions":"read"}`, http.StatusNoContent)
	is("of a repository that is stricter", onMain(""), restricted)
	put("/repos/"+world.RepoAPI, `{"default_workflow_permissions":"write"}`, http.StatusNoContent)

	// A fork's pull request, and one that runs in the base.
	j.call(world.Token(world.Erin), http.MethodPost, "/repos/"+world.RepoAPI+"/forks", "", http.StatusAccepted)
	fork := world.Erin + "/api"
	base := j.call(world.Token(world.Erin), http.MethodGet, "/repos/"+fork+"/contents/README.md", "", http.StatusOK)
	j.call(world.Token(world.Erin), http.MethodPost, "/repos/"+fork+"/git/refs", fmt.Sprintf(`{"ref":"refs/heads/typo","sha":%q}`, main), http.StatusCreated)
	j.call(world.Token(world.Erin), http.MethodPut, "/repos/"+fork+"/contents/README.md", fmt.Sprintf(`{"message":"Typo","content":"QQ==","branch":"typo","sha":%q}`, base["sha"]), http.StatusOK)
	pull := j.call(world.Token(world.Erin), http.MethodPost, "/repos/"+world.RepoAPI+"/pulls", `{"title":"Typo","head":"erin:typo","base":"main","maintainer_can_modify":false}`, http.StatusCreated)
	head := pull["head"].(map[string]any)["sha"].(string) //nolint:forcetypeassert // a test's
	const asks = `,"permissions":{"contents":"write","id_token":"write","pull_requests":"write"}`
	is("a fork's", issue(world.Erin, world.RepoAPI, "pull_request", head, "typo", asks).Permissions, map[string]string{"contents": "read", "metadata": "read", "pull_requests": "read"})
	is("a fork's, in the base", issue(world.Erin, world.RepoAPI, "pull_request_target", head, "typo", asks).Permissions,
		map[string]string{"contents": "write", "id_token": "write", "metadata": "read", "pull_requests": "write"})

	// A person's private repository: no App can be installed there, and Actions is.
	notes := issue(world.Frank, world.RepoNotes, "push", j.head(world.RepoNotes, "main"), "main", `,"permissions":{"contents":"read","statuses":"write"},"timeout_minutes":4000`)
	j.call(notes.Token, http.MethodPost, "/repos/"+world.RepoNotes+"/statuses/"+j.head(world.RepoNotes, "main"), `{"state":"success"}`, http.StatusCreated)
	repos := j.call(notes.Token, http.MethodGet, "/installation/repositories", "", http.StatusOK)
	if repos["total_count"] != 1.0 || child(t, repos, "repositories")["full_name"] != world.RepoNotes {
		t.Errorf("it reaches %v", repos)
	}
	j.call(notes.Token, http.MethodGet, "/repos/"+world.RepoOps, "", http.StatusNotFound)
	if r := j.f.do(http.MethodPost, "/_twin/clock", "", `{"advance":"23h59m"}`); r.status != http.StatusOK {
		t.Fatal(r.body)
	}
	j.call(notes.Token, http.MethodGet, "/repos/"+world.RepoNotes, "", http.StatusOK)
	if r := j.f.do(http.MethodPost, "/_twin/clock", "", `{"advance":"1m"}`); r.status != http.StatusOK {
		t.Fatal(r.body)
	}
	j.call(notes.Token, http.MethodGet, "/repos/"+world.RepoNotes, "", http.StatusUnauthorized)
}

// TestConsumerPublishesFromAWorkflow is a release job that publishes an image with its
// GITHUB_TOKEN and prunes an old version over REST. The package has its repository's
// visibility and access, whatever the job says of itself; a job of another repository can
// pull it, if it is public, and not push it. Documented but for the refusals and REST's
// reads. No recording.
// https://docs.github.com/en/packages/managing-github-packages-using-github-actions-workflows/publishing-and-installing-a-package-with-github-actions
func TestConsumerPublishesFromAWorkflow(t *testing.T) { //nolint:funlen // one story, step by step
	t.Parallel()
	j := newJobTokens(t, world.BaseJSONL(), jobTokensStart())
	h := packageHooks{t: t, f: j.f, registry: httptest.NewServer(container.New(j.f.twin, ""))}
	t.Cleanup(h.registry.Close)
	const publishes = `,"permissions":{"contents":"read","packages":"write"}`
	release := func(repo string) (int64, string) {
		t.Helper()
		id := j.run(world.Alice, repo, "push", j.head(repo, "main"), "main", publishes)
		return id, j.starts(repo, id).Token
	}
	id, token := release(world.RepoAPI)
	image, err := random.Image(64, 1)
	if err != nil {
		t.Fatal(err)
	}
	next, err := random.Image(64, 1)
	if err != nil {
		t.Fatal(err)
	}
	h.push(token, "acme/api:1.0", image)()
	h.push(token, "acme/api:1.1", next)()
	pkg := j.call(token, http.MethodGet, "/orgs/acme/packages/container/api", "", http.StatusOK)
	if repo, _ := pkg["repository"].(map[string]any); pkg["visibility"] != "public" || repo["full_name"] != world.RepoAPI {
		t.Errorf("the package is %v, of %v", pkg["visibility"], repo["full_name"])
	}
	ops, theirs := release(world.RepoOps)
	h.push(theirs, "acme/ops:1.0", image)()
	if pkg := j.call(theirs, http.MethodGet, "/orgs/acme/packages/container/ops", "", http.StatusOK); pkg["visibility"] != "private" {
		t.Errorf("a private repository's package is %v", pkg["visibility"])
	}
	if err := remote.Write(h.reference("acme/api:2.0"), image, h.as(theirs)); err == nil {
		t.Error("a job of another repository publishes the package")
	}
	if _, err := remote.Image(h.reference("acme/api:1.0"), h.as(theirs)); err != nil {
		t.Errorf("a job of another repository pulls a public package: %v", err)
	}
	if _, err := remote.Image(h.reference("acme/ops:1.0"), h.as(token)); err == nil {
		t.Error("a job of another repository pulls a private package")
	}

	if labelled, err := mutate.Config(image, v1.Config{Labels: map[string]string{"org.opencontainers.image.source": "https://github.com/acme/ops"}}); err != nil {
		t.Fatal(err)
	} else if err := remote.Write(h.reference("acme/labelled:1.0"), labelled, h.as(token)); err == nil {
		t.Error("a job publishes a package that says it is another repository's")
	}
	npmRegistry := httptest.NewServer(npm.New(j.f.twin, ""))
	t.Cleanup(npmRegistry.Close)
	if r := (&fixture{t: t, srv: npmRegistry}).do(http.MethodPut, "/@acme%2fclient", token, pkgtest.NPMBody(npmPublish(t, "@acme/client", "1.0.0"))); r.status != http.StatusCreated {
		t.Errorf("a publish to npm's registry: %d %s", r.status, r.body)
	}
	if pkg := j.call(token, http.MethodGet, "/orgs/acme/packages/npm/client", "", http.StatusOK); pkg["visibility"] != "public" || pkg["repository"] == nil {
		t.Errorf("npm's package is %v", pkg)
	}

	var versions []struct {
		ID       int64
		Metadata struct{ Container struct{ Tags []string } }
	}
	readerDecode(t, j.f.do(http.MethodGet, "/orgs/acme/packages/container/api/versions", token, ""), http.StatusOK, &versions)
	old := slices.IndexFunc(versions, func(v struct {
		ID       int64
		Metadata struct{ Container struct{ Tags []string } }
	}) bool {
		return slices.Contains(v.Metadata.Container.Tags, "1.0")
	})
	if old < 0 {
		t.Fatalf("the versions are %+v", versions)
	}
	path := fmt.Sprintf("/orgs/acme/packages/container/api/versions/%d", versions[old].ID)
	j.call(theirs, http.MethodDelete, path, "", http.StatusForbidden)
	j.call(token, http.MethodDelete, path, "", http.StatusNoContent)
	j.report(world.RepoAPI, id, `"conclusion":"success"`)
	j.report(world.RepoOps, ops, `"conclusion":"success"`)
	if err := remote.Write(h.reference("acme/api:3.0"), next, h.as(token)); err == nil {
		t.Error("the token of a job that is over publishes")
	}
	saved := j.f.do(http.MethodGet, "/_twin/events", "", "").body
	if strings.Count(saved, `"type":"container_manifest_pushed"`) != 3 {
		t.Errorf("pushes in the log: %s", saved)
	}
}

// TestJobTokenChangesNoWorkflow: no ref that a job makes or moves brings in a commit that
// writes a workflow file, whatever else is pushed with it, and no branch gets another's
// change of one, by a push, a merge, an update of it or a merge queue's.
func TestJobTokenChangesNoWorkflow(t *testing.T) { //nolint:funlen // one repository, step by step
	t.Parallel()
	gittest.Require(t)
	j := newJobTokens(t, world.BaseJSONL(), jobTokensStart(), WithGitDir(t.TempDir()))
	const ops = "/repos/" + world.RepoOps
	alice := world.Token(world.Alice)
	token := j.starts(world.RepoOps, j.run(world.Alice, world.RepoOps, "push", j.head(world.RepoOps, "main"), "main", `,"permissions":{"contents":"write","pull_requests":"write"}`)).Token
	dir := t.TempDir()
	git := func(args ...string) string { t.Helper(); return strings.TrimSpace(runGit(t, dir, args...)) }
	as := func(token string) string {
		return strings.Replace(j.f.srv.URL, "://", "://x-access-token:"+token+"@", 1) + "/" + world.RepoOps + ".git"
	}
	git("clone", "--quiet", "--branch", "main", as(token), ".")
	git("remote", "add", "alice", as(alice))
	commit := func(path, text string) string {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, path), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		git("add", "--all")
		git("-c", "user.name=bot", "-c", "user.email=bot@example.com", "commit", "--quiet", "--message", "Change "+path)
		return git("rev-parse", "HEAD")
	}
	refused := func(says string, args ...string) {
		t.Helper()
		twintest.WantNothingAppended(t, j.f.twin, func() {
			if said := refusedPush(t, dir, nil, append([]string{"origin"}, args...)...); !strings.Contains(said, says) {
				t.Errorf("a push of %v says %s", args, said)
			}
		})
	}
	const words, theirs = "refusing to allow a GitHub App to create or update workflow", "The commits are there already"

	clean := commit("clean.txt", "clean\n")
	evil := commit(".github/workflows/evil.yml", "on: push\n")
	git("rm", "--quiet", ".github/workflows/evil.yml")
	git("-c", "user.name=bot", "-c", "user.email=bot@example.com", "commit", "--quiet", "--message", "Hide it")
	hidden := git("rev-parse", "HEAD")
	refused(words, evil+":refs/tags/evil")
	refused(words, evil+":refs/notes/evil")
	refused(words, evil+":refs/tags/evil", evil+":refs/heads/evil")
	refused(words, clean+":refs/heads/a-clean", evil+":refs/heads/evil")
	refused(words, hidden+":refs/heads/hidden")
	git("-c", "user.name=bot", "-c", "user.email=bot@example.com", "tag", "--annotate", "--message", "Evil", "evil-tag", evil)
	refused(words, "refs/tags/evil-tag")
	git("push", "--quiet", "origin", clean+":refs/heads/clean", clean+":refs/tags/moving")
	refused(words, "--force", evil+":refs/tags/moving")
	refused(words, evil+":refs/heads/clean")

	// Somebody else's change of a workflow, which is in the repository.
	git("push", "--quiet", "alice", evil+":refs/heads/theirs")
	refused(theirs, evil+":refs/heads/main")
	refused(theirs, evil+":refs/heads/clean")
	git("push", "--quiet", "origin", evil+":refs/heads/copy", evil+":refs/tags/theirs")
	var pull struct{ Number int }
	readerDecode(t, j.f.do(http.MethodPost, ops+"/pulls", alice, `{"title":"Theirs","head":"theirs","base":"main"}`), http.StatusCreated, &pull)
	j.call(alice, http.MethodPut, ops+"/contents/.github/workflows/main.yml", `{"message":"CI","content":"b246IHB1c2gK","branch":"main"}`, http.StatusCreated)
	readerDecode(t, j.f.do(http.MethodPost, ops+"/pulls", alice, `{"title":"Behind","head":"clean","base":"main"}`), http.StatusCreated, &pull)
	twintest.WantNothingAppended(t, j.f.twin, func() {
		for what, c := range map[string][2]string{
			"a merge of a workflow":  {http.MethodPut, fmt.Sprintf("%s/pulls/%d/merge", ops, pull.Number-1)},
			"an update that has one": {http.MethodPut, fmt.Sprintf("%s/pulls/%d/update-branch", ops, pull.Number)},
		} {
			if r := j.f.do(c[0], c[1], token, `{}`); r.status != http.StatusNotImplemented || !strings.Contains(r.body, "a change of the workflow `.github/workflows/") {
				t.Errorf("%s: %d %s", what, r.status, r.body)
			}
		}
	})
	j.call(alice, http.MethodPut, fmt.Sprintf("%s/pulls/%d/update-branch", ops, pull.Number), `{}`, http.StatusAccepted)
	j.call(token, http.MethodPut, fmt.Sprintf("%s/pulls/%d/merge", ops, pull.Number), `{}`, http.StatusOK)
}

// TestRunsWithAJobsCheckRun: a check run that a job made is in its run's suite and is no job
// of it, whatever is done with the run: it is run again, whole, in part or by its suite, is
// stopped and is deleted, and the log loads as the same world. The token itself can be given
// up, and what it did after that is refused.
func TestRunsWithAJobsCheckRun(t *testing.T) { //nolint:gocognit // a case for each thing done with a run
	t.Parallel()
	const api = "/repos/" + world.RepoAPI
	alice := world.Token(world.Alice)
	for _, c := range []struct {
		name, method, path string // of the run, the job or the suite
		over               bool   // whether the run is over first
		status             int
	}{
		{"rerun", http.MethodPost, "/actions/runs/{run}/rerun", true, http.StatusCreated},
		{"rerun failed", http.MethodPost, "/actions/runs/{run}/rerun-failed-jobs", true, http.StatusCreated},
		{"rerun job", http.MethodPost, "/actions/jobs/{job}/rerun", true, http.StatusCreated},
		{"rerequest suite", http.MethodPost, "/check-suites/{suite}/rerequest", true, http.StatusCreated},
		{"cancel", http.MethodPost, "/actions/runs/{run}/cancel", false, http.StatusAccepted},
		{"force-cancel", http.MethodPost, "/actions/runs/{run}/force-cancel", false, http.StatusAccepted},
		{"delete logs", http.MethodDelete, "/actions/runs/{run}/logs", true, http.StatusNoContent},
		{"delete", http.MethodDelete, "/actions/runs/{run}", true, http.StatusNoContent},
		{"rerun the check run", http.MethodPost, "/actions/jobs/{check}/rerun", true, http.StatusNotFound},
		{"rerequest the check run", http.MethodPost, "/check-runs/{check}/rerequest", true, http.StatusNotImplemented},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			j := newJobTokens(t, world.BaseJSONL(), jobTokensStart())
			sha := j.head(world.RepoAPI, "main")
			id := j.run(world.Alice, world.RepoAPI, "push", sha, "main", `,"permissions":{"checks":"write"}`)
			token := j.starts(world.RepoAPI, id).Token
			made := j.call(token, http.MethodPost, api+"/check-runs", fmt.Sprintf(`{"name":"report","head_sha":%q,"conclusion":"failure"}`, sha), http.StatusCreated)
			run := child(t, j.call(alice, http.MethodGet, api+"/actions/runs", "", http.StatusOK), "workflow_runs")
			runID, checkID := int64(run["id"].(float64)), int64(made["id"].(float64)) //nolint:forcetypeassert // a test's
			if c.over {
				j.report(world.RepoAPI, id, `"conclusion":"failure"`)
			}
			r := j.f.do(c.method, api+strings.NewReplacer("{run}", strconv.FormatInt(runID, 10), "{job}", strconv.FormatInt(id, 10), "{suite}", fmt.Sprintf("%.0f", run["check_suite_id"]), "{check}", strconv.FormatInt(checkID, 10)).Replace(c.path), alice, "")
			if r.status != c.status || c.name == "rerequest the check run" && !strings.Contains(r.body, "made with its token") {
				t.Fatalf("%d %s", r.status, r.body)
			}
			if jobs := j.f.do(http.MethodGet, fmt.Sprintf("%s/actions/runs/%d/jobs?filter=all", api, runID), alice, ""); c.name != "delete" && (jobs.status != http.StatusOK || strings.Contains(jobs.body, `"report"`)) {
				t.Errorf("the run's jobs: %d %s", jobs.status, jobs.body)
			}
			want := http.StatusOK
			if c.name == "delete" {
				want = http.StatusNotFound
			}
			j.call(alice, http.MethodGet, fmt.Sprintf("%s/check-runs/%d", api, checkID), "", want)
			if c.name == "rerun" { // to its end again
				again := child(t, j.call(alice, http.MethodGet, fmt.Sprintf("%s/actions/runs/%d/jobs", api, runID), "", http.StatusOK), "jobs")
				j.report(world.RepoAPI, int64(again["id"].(float64)), `"conclusion":"success",`+jobRunner) //nolint:forcetypeassert // a test's
				if run := j.call(alice, http.MethodGet, fmt.Sprintf("%s/actions/runs/%d", api, runID), "", http.StatusOK); run["conclusion"] != "success" || run["run_attempt"] != 2.0 {
					t.Errorf("the second attempt is %v, %v", run["run_attempt"], run["conclusion"])
				}
			}
			saved := j.f.do(http.MethodGet, "/_twin/events", "", "").body
			again := newJobTokens(t, []byte(saved), j.f.twin.ReadClock().Now)
			for _, path := range []string{"/_twin/events", api + "/actions/runs", api + "/commits/" + sha + "/check-runs?filter=all"} {
				one, two := j.f.do(http.MethodGet, path, alice, "").body, again.f.do(http.MethodGet, path, alice, "").body
				if strings.ReplaceAll(one, j.f.srv.URL, "") != strings.ReplaceAll(two, again.f.srv.URL, "") {
					t.Errorf("%s isn't the same after a reload", path)
				}
			}
		})
	}
}

// TestJobTokenGivenUp: a job that revokes its token has none: the API and the log agree.
func TestJobTokenGivenUp(t *testing.T) {
	t.Parallel()
	j := newJobTokens(t, world.BaseJSONL(), jobTokensStart())
	id := j.run(world.Alice, world.RepoAPI, "push", j.head(world.RepoAPI, "main"), "main", `,"permissions":{"issues":"write","pull_requests":"write"}`)
	for body, status := range map[string]int{`{}`: http.StatusBadRequest, `{"job":0}`: http.StatusBadRequest, `{"job":1}`: http.StatusUnprocessableEntity, `nope`: http.StatusBadRequest} {
		if r := j.f.do(http.MethodPost, jobTokenPath, "", body); r.status != status || strings.Contains(r.body, "%!") {
			t.Errorf("asking with %s: %d %s", body, r.status, r.body)
		}
	}
	token := j.starts(world.RepoAPI, id).Token
	j.call(token, http.MethodDelete, "/installation/token", "", http.StatusNoContent)
	j.call(token, http.MethodGet, "/repos/"+world.RepoAPI, "", http.StatusUnauthorized)
	late := fmt.Sprintf(`{"actor":%q,"job":%d,"type":"issue_comment_posted","payload":{"repo":"acme/api","number":3,"body":"Late."}}`, actionsBot, id)
	if r := j.f.do(http.MethodPost, "/_twin/events", "", late); r.status != http.StatusUnprocessableEntity {
		t.Errorf("a comment after it: %d %s", r.status, r.body)
	}
}

// TestJobTokenMergesAndCancels: a job merges a pull request over each API, answers over
// GraphQL, and stops its own run; but it can't merge what changes a workflow.
func TestJobTokenMergesAndCancels(t *testing.T) {
	t.Parallel()
	j := newJobTokens(t, world.BaseJSONL(), jobTokensStart())
	const ops = "/repos/" + world.RepoOps
	tell(t, j.f, `{"actor":"twin","type":"workflow_runs_set","payload":{"repo":"acme/ops","start":false}}`) // the test tells of its run
	alice := world.Token(world.Alice)
	open := func(branch, path string) (number int, node string) {
		t.Helper()
		j.call(alice, http.MethodPost, ops+"/git/refs", fmt.Sprintf(`{"ref":"refs/heads/%s","sha":%q}`, branch, j.head(world.RepoOps, "main")), http.StatusCreated)
		j.call(alice, http.MethodPut, ops+"/contents/"+path, fmt.Sprintf(`{"message":"Add","content":"QQ==","branch":%q}`, branch), http.StatusCreated)
		pull := j.call(alice, http.MethodPost, ops+"/pulls", fmt.Sprintf(`{"title":"Add","head":%q,"base":"main"}`, branch), http.StatusCreated)
		return int(pull["number"].(float64)), pull["node_id"].(string) //nolint:forcetypeassert // a test's
	}
	id := j.run(world.Alice, world.RepoOps, "push", j.head(world.RepoOps, "main"), "main", `,"permissions":{"actions":"write","contents":"write","pull_requests":"write"}`)
	token := j.starts(world.RepoOps, id).Token
	by := func(number int) {
		t.Helper()
		pull := j.call(alice, http.MethodGet, fmt.Sprintf("%s/pulls/%d", ops, number), "", http.StatusOK)
		if who, _ := pull["merged_by"].(map[string]any); who["login"] != actionsBot {
			t.Errorf("#%d is merged by %v", number, pull["merged_by"])
		}
	}
	first, _ := open("one", "one.txt")
	j.call(token, http.MethodPut, fmt.Sprintf("%s/pulls/%d/merge", ops, first), `{}`, http.StatusOK)
	by(first)
	second, node := open("two", "two.txt")
	if r := j.f.query(token, fmt.Sprintf(`mutation { addComment(input: {subjectId: %q, body: "Merging."}) { commentEdge { node { author { login } } } } mergePullRequest(input: {pullRequestId: %q}) { pullRequest { merged } } }`, node, node)); !strings.Contains(r.body, `"merged":true`) || strings.Contains(r.body, "errors") {
		t.Errorf("over GraphQL: %s", r.body)
	}
	by(second)
	third, _ := open("three", ".github/workflows/new.yml")
	twintest.WantNothingAppended(t, j.f.twin, func() {
		if r := j.f.do(http.MethodPut, fmt.Sprintf("%s/pulls/%d/merge", ops, third), token, `{}`); r.status != http.StatusNotImplemented || !strings.Contains(r.body, ".github/workflows/new.yml") {
			t.Errorf("a merge of a workflow: %d %s", r.status, r.body)
		}
	})
	run := child(t, j.call(token, http.MethodGet, ops+"/actions/runs", "", http.StatusOK), "workflow_runs")
	j.call(token, http.MethodPost, fmt.Sprintf("%s/actions/runs/%.0f/cancel", ops, run["id"]), "", http.StatusAccepted)
	j.call(token, http.MethodGet, ops, "", http.StatusOK) // it has five minutes to end
	if r := j.f.do(http.MethodPost, "/_twin/clock", "", `{"advance":"6m"}`); r.status != http.StatusOK {
		t.Fatal(r.body)
	}
	j.call(token, http.MethodGet, ops, "", http.StatusUnauthorized)
}
