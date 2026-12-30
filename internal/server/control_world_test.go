package server

import (
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// teller sets a world up in a twin that begins with nobody, by requests alone, as a script does.
type teller struct {
	*fixture
}

func newTeller(t *testing.T) teller {
	t.Helper()
	return teller{serveEvents(t, nil, time.Date(2026, time.January, 5, 9, 0, 0, 0, time.UTC))}
}

// ask sends a request that has to succeed, and is its answer. A path that begins with neither
// "/" nor a query is the control plane's.
func (s teller) ask(method, path, token, body string) map[string]any {
	s.t.Helper()
	r := s.do(method, path, token, body)
	if r.status/100 != 2 {
		s.t.Fatalf("%s %s %s: %d %s", method, path, body, r.status, r.body)
	}
	out := map[string]any{}
	if r.body != "" {
		if err := json.Unmarshal([]byte(r.body), &out); err != nil {
			s.t.Fatalf("%s %s: %v: %s", method, path, err, r.body)
		}
	}
	return out
}

func (s teller) put(path, body string) map[string]any {
	s.t.Helper()
	return s.ask(http.MethodPut, "/__control/"+path, "", body)
}

// push pushes to initech/web, and gives the SHAs.
func (s teller) push(body string) []any {
	s.t.Helper()
	shas, _ := s.ask(http.MethodPost, "/__control/repos/initech/web/push", "", body)["commits"].([]any)
	return shas
}

// rows are a list in an answer.
func (s teller) rows(answer map[string]any, name string) (out []map[string]any) {
	s.t.Helper()
	list, ok := answer[name].([]any)
	for _, row := range list {
		o, is := row.(map[string]any)
		out, ok = append(out, o), ok && is
	}
	if !ok {
		s.t.Fatalf("no list of %s: %v", name, answer)
	}
	return out
}

// refused asks for what the control plane doesn't do, which leaves everything as it was.
func (s teller) refused(status int, says, method, path, body string) {
	s.t.Helper()
	before := s.twin.Status()
	r := s.do(method, "/__control/"+path, "", body)
	var out struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal([]byte(r.body), &out); err != nil || r.status != status || !strings.Contains(out.Message, says) {
		s.t.Errorf("%s %s %s: %d %s, want %d with %q", method, path, body, r.status, r.body, status, says)
	}
	controltest.Plain(s.t, r.body)
	if after := s.twin.Status(); after != before {
		s.t.Errorf("%s %s %s: refused, and left %+v of %+v", method, path, body, after, before)
	}
}

// initech is ada's organisation, with ben in it, and its repository web.
func (s teller) initech() {
	s.t.Helper()
	s.put("users/ada", `{"name":"Ada","tokens":{"ada-token":{"scopes":["repo","admin:org"]}}}`)
	s.put("users/ben", `{"tokens":{"ben-token":{"scopes":["repo","admin:org"]}}}`)
	s.put("orgs/initech", `{"owner":"ada","plan":{"name":"team","space":976562499,"private_repos":10000,"seats":10}}`)
	s.ask(http.MethodPut, "/orgs/initech/memberships/ben", "ada-token", `{"role":"member"}`)
	s.ask(http.MethodPatch, "/user/memberships/orgs/initech", "ben-token", `{"state":"active"}`)
	s.ask(http.MethodPost, "/orgs/initech/repos", "ada-token", `{"name":"web","auto_init":true}`)
	s.ask(http.MethodPut, "/repos/initech/web/collaborators/ben", "ada-token", `{"permission":"push"}`)
}

const testsWorkflow = `{"as":"ada","branch":"main","commits":[{"message":"Add CI","files":{".github/workflows/ci.yml":"name: CI\non: pull_request\njobs:\n  test:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make test\n"}}]}`

// TestWorldByRequests is a script that sets a world up with an HTTP client and nothing else, as
// docs/server.md tells of: an organisation with two people, a review bot with a webhook, a
// repository with a workflow, and a pull request, which the bot hears of and reviews.
func TestWorldByRequests(t *testing.T) {
	t.Parallel()
	bot := newHookApp(t)
	s := newTeller(t)
	s.initech()
	app := s.put("apps/critic", fmt.Sprintf(`{"owner":"initech","name":"Critic","external_url":"https://critic.test",
		"permissions":{"metadata":"read","contents":"read","pull_requests":"write","checks":"write"},"events":["pull_request","pull_request_review","check_run"],
		"webhook":{"url":%q,"content_type":"json","secret":%q}}`, bot.srv.URL+"/hook", world.ReviewerHookSecret))
	s.put("apps/critic/installations/initech", `{"repositories":["web"],"tokens":{"critic-token":{}}}`)
	s.ask(http.MethodPost, "/__control/runners", "", `{"run_for":60,"outcome":{"conclusion":"success"}}`)
	s.push(testsWorkflow)
	head := s.push(`{"as":"ben","branch":"hello","from":"main","commits":[{"message":"Say hello","files":{"hello.txt":"Hello\n"}},{"message":"Louder","files":{"hello.txt":"HELLO\n"}}]}`)
	s.ask(http.MethodPost, deliverPath, "", "")
	bot.received()

	s.ask(http.MethodPost, "/repos/initech/web/pulls", "ben-token", `{"title":"Say hello","base":"main","head":"hello"}`)
	s.ask(http.MethodPost, "/repos/initech/web/pulls/1/reviews", "ada-token", `{"event":"APPROVE"}`)
	s.ask(http.MethodPost, deliverPath, "", "")
	if got := bot.received(); !slices.Contains(got, "pull_request opened") || !slices.Contains(got, "pull_request_review submitted") {
		t.Errorf("the App heard %q", got)
	}
	s.ask(http.MethodPost, "/repos/initech/web/pulls/1/reviews", "critic-token", `{"event":"COMMENT","body":"Not so loud."}`)

	pull := s.ask(http.MethodGet, "/repos/initech/web/pulls/1", "critic-token", "")
	if tip, _ := pull["head"].(map[string]any); len(head) != 2 || tip["sha"] != head[1] || pull["commits"] != 2.0 {
		t.Errorf("the pull request has %v commits to %v, and the push made %v", pull["commits"], tip["sha"], head)
	}
	s.ask(http.MethodPost, "/__control/clock", "", `{"advance":"2m"}`)
	runs := s.rows(s.ask(http.MethodGet, "/repos/initech/web/commits/hello/check-runs", "ada-token", ""), "check_runs")
	if len(runs) != 1 || runs[0]["conclusion"] != "success" {
		t.Errorf("the workflow's jobs: %v", runs)
	}

	// The key it was given signs the App's own requests.
	key, _ := app["pem"].(string)
	client, _ := app["client_id"].(string)
	block, _ := pem.Decode([]byte(key))
	if block == nil {
		t.Fatalf("the App's answer: %v", app)
	}
	signer, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	now := s.twin.Status().Clock.Now
	jwt, err := auth.SignJWT(signer, client, now, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if me := s.ask(http.MethodGet, "/app", jwt, ""); me["slug"] != "critic" || me["id"] != app["id"] || me["installations_count"] != 1.0 {
		t.Errorf("the App: %v, registered as %v", me, app)
	}
}

// TestUsersByRequest: a user is made or changed, by what is given alone, and all of it or none.
func TestUsersByRequest(t *testing.T) {
	t.Parallel()
	s := newTeller(t)
	const ada = `{"name":"Ada","email":"ada@initech.test","company":"Initech","time_zone":"Europe/Vienna","two_factor":"secure","flagged":true,
		"emails":{"ada@initech.test":{"primary":true,"verified":true,"visibility":"public"},"ada@home.test":{}},
		"tokens":{"ada-token":{"scopes":["user","repo"]},"spare":{"scopes":[]}}}`
	first := s.put("users/ada", ada)
	if again := s.put("users/ADA", ada); first["login"] != "ada" || again["id"] != first["id"] || again["login"] != "ada" {
		t.Errorf("made as %v and put again as %v", first, again)
	}
	me := s.ask(http.MethodGet, "/user", "ada-token", "")
	if me["id"] != first["id"] || me["name"] != "Ada" || me["company"] != "Initech" || me["two_factor_authentication"] != true {
		t.Errorf("ada: %v", me)
	}
	if r := s.do(http.MethodGet, "/user/emails", "ada-token", ""); !strings.Contains(r.body, `"email":"ada@home.test"`) || !strings.Contains(r.body, `"primary":true,"verified":true`) {
		t.Errorf("her addresses: %d %s", r.status, r.body)
	}
	flagged := func(want int) {
		t.Helper()
		if r := s.do(http.MethodGet, "/search/repositories?q=x", "ada-token", ""); r.status != want {
			t.Errorf("a search, %d wanted: %d %s", want, r.status, r.body)
		}
	}
	flagged(http.StatusUnprocessableEntity)
	s.put("users/ada", `{"flagged":false,"company":"","tokens":{"spare":null,"never":null}}`)
	flagged(http.StatusOK)
	me = s.ask(http.MethodGet, "/user", "ada-token", "")
	if me["name"] != "Ada" || me["company"] != nil {
		t.Errorf("changed: %v", me)
	}
	if r := s.do(http.MethodGet, "/user", "spare", ""); r.status != http.StatusUnauthorized {
		t.Errorf("a token taken away: %d %s", r.status, r.body)
	}
	s.put("users/ben", "")

	s.refused(400, "want a user, such as", http.MethodPut, "users/cleo", `{"login":"cleo"}`)
	s.refused(405, "use PUT", http.MethodGet, "users/ada", "")
	s.refused(422, "login", http.MethodPut, "users/-cleo-", `{}`)
	s.refused(422, "scope", http.MethodPut, "users/cleo", `{"name":"Cleo","tokens":{"cleo-token":{"scopes":["everything"]}}}`)
	s.refused(422, "tokens.ada-token: not allowed: it is the token of ada", http.MethodPut, "users/ben", `{"tokens":{"ada-token":{"scopes":["user","repo"]}}}`)
	s.refused(422, "it is the token of ada", http.MethodPut, "users/ben", `{"tokens":{"ada-token":null}}`)
	s.refused(422, "time_zone", http.MethodPut, "users/ben", `{"time_zone":"Initech"}`)
}

// TestOrgsByRequest: an organisation has an owner and, as its owner or GitHub's billing sets
// them, a plan and the settings that the API has no way to.
func TestOrgsByRequest(t *testing.T) {
	t.Parallel()
	s := newTeller(t)
	s.initech()
	const plan = `{"owner":"ada","plan":{"name":"free","space":1,"private_repos":2,"seats":3},"two_factor_requirement_enabled":true,"members_can_delete_repositories":false,"members_can_publish_public_packages":false}`
	first, again := s.put("orgs/initech", plan), s.put("orgs/initech", plan)
	got := s.ask(http.MethodGet, "/orgs/initech", "ada-token", "")
	if first["id"] != again["id"] || got["id"] != first["id"] || fmt.Sprint(got["plan"]) != "map[filled_seats:2 name:free private_repos:2 seats:3 space:1]" ||
		got["two_factor_requirement_enabled"] != true || got["members_can_delete_repositories"] != false || got["members_can_create_teams"] != true {
		t.Errorf("put as %v and %v: %v", first, again, got)
	}
	s.refused(422, "a new one has an owner", http.MethodPut, "orgs/globex", `{}`)
	s.refused(422, `"cleo"`, http.MethodPut, "orgs/globex", `{"owner":"cleo"}`)
	s.refused(422, "already exists", http.MethodPut, "orgs/ben", `{"owner":"ada"}`)
	s.refused(422, "ben doesn't own it", http.MethodPut, "orgs/initech", `{"owner":"ben"}`)
	s.refused(422, "plan", http.MethodPut, "orgs/globex", `{"owner":"ada","plan":{"seats":3}}`)
}

// TestAppsByRequest: an App is registered, installed, and changed as its owners would on
// github.com.
func TestAppsByRequest(t *testing.T) {
	t.Parallel()
	s := newTeller(t)
	s.initech()
	s.ask(http.MethodPost, "/orgs/initech/repos", "ada-token", `{"name":"api"}`)
	const critic = `{"owner":"initech","name":"Critic","description":"It reads","external_url":"https://critic.test","public":false,"permissions":{"metadata":"read","issues":"write"},"webhook":{"url":"http://127.0.0.1:1/","content_type":"json","insecure_ssl":"1"}}`
	first := s.put("apps/critic", critic)
	if again := s.put("apps/critic", critic); fmt.Sprint(first) != fmt.Sprint(again) || first["pem"] == nil {
		t.Errorf("%v, and put again %v", first, again)
	}
	reaches := func(want ...any) {
		t.Helper()
		list := s.rows(s.ask(http.MethodGet, "/installation/repositories", "critic-token", ""), "repositories")
		got := make([]any, len(list))
		for i, r := range list {
			got[i] = r["name"]
		}
		if !slices.Equal(got, want) {
			t.Errorf("it reaches %q, want %q", got, want)
		}
	}
	const at = "apps/critic/installations/initech"
	is := s.put(at, `{"tokens":{"critic-token":{},"api-only":{"repositories":["api"],"permissions":{"metadata":"read"}}}}`)
	reaches("web", "api")
	s.put(at, `{"repositories":["api"]}`)
	reaches("api")
	s.put("apps/critic", `{"permissions":{"metadata":"read","issues":"write","checks":"read"},"events":["check_run"],"webhook":{"active":false,"url":"http://127.0.0.1:2/"}}`)
	held := func() string {
		return fmt.Sprint(s.rows(s.ask(http.MethodGet, "/orgs/initech/installations", "ada-token", ""), "installations")[0]["permissions"])
	}
	if got := held(); got != "map[issues:write metadata:read]" {
		t.Errorf("before anybody accepts more it holds %s", got)
	}
	if again := s.put(at, `{"permissions":{"issues":null,"checks":"read"},"tokens":{"critic-token":{}}}`); again["id"] != is["id"] || held() != "map[checks:read metadata:read]" {
		t.Errorf("the installation %v, now %v, holds %s", is, again, held())
	}
	reaches("api")
	for _, suspended := range []string{`{"suspended":true}`, `{"suspended":true}`, `{"suspended":false}`} {
		s.put(at, suspended)
		if r := s.do(http.MethodGet, "/installation/repositories", "critic-token", ""); (r.status == http.StatusOK) != strings.Contains(suspended, "false") {
			t.Errorf("%s: %d %s", suspended, r.status, r.body)
		}
	}
	s.put(at, `{"repository_selection":"all"}`)
	reaches("web", "api")

	s.ask(http.MethodDelete, "/__control/"+at, "", "")
	s.refused(404, "not installed", http.MethodDelete, at, "")
	if r := s.do(http.MethodGet, "/installation/repositories", "critic-token", ""); r.status != http.StatusUnauthorized {
		t.Errorf("a token of no installation: %d %s", r.status, r.body)
	}
}

// TestAppsRefusedByRequest: an App keeps what it is registered as, and holds nothing that its
// owners couldn't give.
func TestAppsRefusedByRequest(t *testing.T) {
	t.Parallel()
	s := newTeller(t)
	s.initech()
	s.put("apps/critic", `{"owner":"ada","name":"Critic","external_url":"https://critic.test","permissions":{"metadata":"read"}}`)
	const at = "apps/critic/installations/initech"
	s.refused(422, "a private App of ada", http.MethodPut, at, `{}`)
	s.put("apps/open", `{"owner":"ada","name":"Open","external_url":"https://open.test","public":true,"permissions":{"metadata":"read"}}`)
	s.refused(422, "name: it was made with Critic", http.MethodPut, "apps/critic", `{"name":"Reviewer"}`)
	s.refused(400, "insecure_ssl", http.MethodPut, "apps/critic", `{"webhook":{"insecure_ssl":"no"}}`)
	s.refused(422, "a new one has an owner, a name and an external_url", http.MethodPut, "apps/other", `{"owner":"ada"}`)
	s.refused(404, "globex", http.MethodPut, "apps/open/installations/globex", `{}`)
	s.refused(404, `"other"`, http.MethodPut, "apps/other/installations/initech", `{}`)
	s.refused(422, "initech/ops", http.MethodPut, "apps/open/installations/initech", `{"repositories":["ops"]}`)
	s.refused(422, "it is the token of ada", http.MethodPut, "apps/open/installations/initech", `{"tokens":{"ada-token":{}}}`)
}

// TestPushByRequest: a push without git has what git's would: files of any bytes and mode, some
// deleted, who wrote them and when, and a branch's rules to answer to.
func TestPushByRequest(t *testing.T) {
	t.Parallel()
	s := newTeller(t)
	s.initech()
	const web = "repos/initech/web/"
	made := s.push(`{"as":"ben","branch":"fix","from":"main","commits":[
		{"message":"One","author":{"name":"Cleo","email":"cleo@initech.test","date":"2020-02-02T02:02:02+01:00"},"files":{"a.bin":{"content":"/wA=\n","encoding":"base64"},"run.sh":{"content":"#!/bin/sh\n","mode":"100755"},"b/c.txt":"c\n"}},
		{"message":"Two","files":{"b/c.txt":null}}]}`)
	if len(made) != 2 {
		t.Fatalf("made %v", made)
	}
	commit := s.ask(http.MethodGet, fmt.Sprintf("/%sgit/commits/%s", web, made[0]), "ben-token", "")
	if fmt.Sprint(commit["author"]) != "map[date:2020-02-02T01:02:02Z email:cleo@initech.test name:Cleo]" || commit["message"] != "One" {
		t.Errorf("the first commit: %v", commit)
	}
	files := func(ref string) (out []string) {
		for _, f := range s.rows(s.ask(http.MethodGet, "/"+web+"git/trees/"+ref+"?recursive=1", "ben-token", ""), "tree") {
			out = append(out, fmt.Sprint(f["mode"], " ", f["path"]))
		}
		return out
	}
	if got, want := files("fix"), []string{"100644 README.md", "100644 a.bin", "100755 run.sh"}; !slices.Equal(got, want) {
		t.Errorf("the branch has %q, want %q", got, want)
	}
	if raw := s.ask(http.MethodGet, "/"+web+"contents/a.bin?ref=fix", "ben-token", ""); raw["content"] != "/wA=\n" {
		t.Errorf("a.bin: %v", raw)
	}
	s.push(`{"as":"ben","branch":"fix","from":"main","force":true,"commits":[{"message":"Again","files":{"d.txt":"d"}}]}`)
	if got, want := files("fix"), []string{"100644 README.md", "100644 d.txt"}; !slices.Equal(got, want) {
		t.Errorf("replaced, the branch has %q, want %q", got, want)
	}

	s.ask(http.MethodPut, "/"+web+"branches/main/protection", "ada-token", `{"required_status_checks":null,"enforce_admins":true,"required_pull_request_reviews":{"required_approving_review_count":1},"restrictions":null}`)
	const push = web + "push"
	s.refused(422, "through a pull request", http.MethodPost, push, `{"as":"ben","branch":"main","commits":[{"message":"No","files":{"e":"e"}}]}`)
	s.refused(422, `"cleo"`, http.MethodPost, push, `{"as":"cleo","branch":"fix","commits":[{"message":"No","files":{"e":"e"}}]}`)
	s.refused(422, "a push of no commits", http.MethodPost, push, `{"as":"ben","branch":"fix"}`)
	s.refused(422, "needs a from branch", http.MethodPost, push, `{"as":"ben","branch":"new","commits":[{"message":"No"}]}`)
	s.refused(400, "utf-8 or base64", http.MethodPost, push, `{"as":"ben","branch":"fix","commits":[{"message":"No","files":{"e":{"content":"e","encoding":"latin-1"}}}]}`)
	s.refused(400, "want a push, such as", http.MethodPost, push, `{"as":"ben","branch":"fix","commits":[{"message":"No","files":{"e":{"text":"e"}}}]}`)
	s.refused(405, "use POST", http.MethodPut, push, `{}`)
	s.refused(404, "no such control endpoint", http.MethodPost, web, `{}`)
}

// TestButtonByRequest: somebody presses the button that an App's check run shows on github.com,
// and the App hears of it.
func TestButtonByRequest(t *testing.T) {
	t.Parallel()
	bot := newHookApp(t)
	s := newTeller(t)
	s.initech()
	s.put("apps/critic", fmt.Sprintf(`{"owner":"ada","name":"Critic","external_url":"https://critic.test","public":true,"permissions":{"metadata":"read","checks":"write"},"events":["check_run"],
		"webhook":{"url":%q,"content_type":"json","secret":%q}}`, bot.srv.URL, world.ReviewerHookSecret))
	s.put("apps/critic/installations/initech", `{"tokens":{"critic-token":{}}}`)
	sha := s.push(`{"as":"ben","branch":"main","commits":[{"message":"One","files":{"a":"a"}}]}`)[0]
	run := s.ask(http.MethodPost, "/repos/initech/web/check-runs", "critic-token", fmt.Sprintf(`{"name":"review","head_sha":%q,"conclusion":"neutral","actions":[{"label":"Fix","description":"Mend it","identifier":"fix"}]}`, sha))
	path := fmt.Sprintf("repos/initech/web/check-runs/%.0f/request-action", run["id"])
	s.ask(http.MethodPost, "/__control/"+path, "", `{"as":"ben","identifier":"fix"}`)
	var pressed string
	bot.on(func(_ http.ResponseWriter, _ *http.Request, name string, p hookPayload) {
		if name == "check_run requested_action" {
			pressed = p.RequestedAction.Identifier + " by " + p.Sender.Login
		}
	})
	s.ask(http.MethodPost, deliverPath, "", "")
	if pressed != "fix by ben" {
		t.Errorf("the App heard of %q", pressed)
	}
	s.refused(422, `"other"`, http.MethodPost, path, `{"as":"ben","identifier":"other"}`)
	s.refused(404, "check run first", http.MethodPost, "repos/initech/web/check-runs/first/request-action", `{}`)
}

// newPackages is the packages story, whose bob, dana and owen have a token each.
func newPackages(t *testing.T) teller {
	t.Helper()
	img := twintest.Stories(t, world.StoryPackages)
	s := teller{serveEvents(t, img, start())}
	for _, name := range []string{"bob", "dana", "owen"} {
		s.put("users/"+name, fmt.Sprintf(`{"tokens":{"packages-%s":{"scopes":["read:packages","delete:packages","repo"]}}}`, name))
	}
	return s
}

const signer = "container/acme/signer" // which owen published

// TestPackagesByRequest: what a package's settings page changes.
func TestPackagesByRequest(t *testing.T) {
	t.Parallel()
	s := newPackages(t)
	reads := func(who string, want bool) {
		t.Helper()
		if r := s.do(http.MethodGet, "/orgs/acme/packages/container/signer", "packages-"+who, ""); (r.status == http.StatusOK) != want {
			t.Errorf("%s reads it: %d %s", who, r.status, r.body)
		}
	}
	reads("dana", true)
	reads("bob", false)
	const roles = `{"users":{"dana":null,"bob":"write"}}`
	s.put("packages/"+signer, roles)
	before := s.twin.Status()
	if s.put("packages/"+signer, roles); s.twin.Status().Seq != before.Seq {
		t.Error("what is so already was written again")
	}
	reads("dana", false)
	reads("bob", true)
	s.put("packages/"+signer, `{"users":{"bob":null}}`)
	reads("bob", false)
	s.put("packages/"+signer, `{"teams":{"engineering":"read"}}`) // his
	reads("bob", true)
	s.put("packages/"+signer, `{"teams":{"engineering":null}}`)
	reads("bob", false)
	s.put("packages/"+signer, `{"repository":"acme/depot","inherit_access":true}`)
	reads("bob", s.do(http.MethodGet, "/repos/acme/depot", "packages-bob", "").status == http.StatusOK)
	s.refused(422, "inherits its access", http.MethodPut, "packages/"+signer, `{"users":{"bob":"read"}}`)
	s.put("packages/"+signer, `{"repository":null,"users":{"bob":"read"},"visibility":"public"}`)
	got := s.ask(http.MethodGet, "/orgs/acme/packages/container/signer", "packages-dana", "")
	if got["visibility"] != "public" || got["repository"] != nil {
		t.Errorf("the package: %v", got)
	}
	// A name with a slash is one as GitHub's API has it, or as it is written.
	s.put("packages/container/acme/depot%2Fserver", `{"repository":null}`)
	s.put("packages/container/acme/depot/server", `{"repository":"acme/depot"}`)
}

// TestDownloadsByRequest: how often a package was downloaded, and what a package doesn't take.
func TestDownloadsByRequest(t *testing.T) {
	t.Parallel()
	s := newPackages(t)
	const label = "npm/acme/label"
	s.put("packages/"+label, `{"downloads":{"1.0.0":6000}}`)
	if r := s.do(http.MethodDelete, "/orgs/acme/packages/npm/label", "packages-owen", ""); r.status != http.StatusNotImplemented || !strings.Contains(r.body, "5000 downloads") {
		t.Errorf("a public package that many use is deleted: %d %s", r.status, r.body)
	}
	s.refused(422, "only rises", http.MethodPut, "packages/"+label, `{"downloads":{"1.0.0":5}}`)
	s.refused(422, "can't be undone", http.MethodPut, "packages/"+label, `{"visibility":"private"}`)
	s.refused(422, `"9.9.9"`, http.MethodPut, "packages/"+label, `{"downloads":{"9.9.9":0}}`)
	s.refused(422, "want read, write or admin", http.MethodPut, "packages/"+signer, `{"users":{"bob":"push"}}`)
	s.refused(404, "acme/nothing", http.MethodPut, "packages/container/acme/nothing", `{}`)
	s.refused(400, "repository: a JSON number won't do", http.MethodPut, "packages/"+signer, `{"repository":7}`)
}
