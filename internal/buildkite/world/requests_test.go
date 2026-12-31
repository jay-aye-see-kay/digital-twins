package world_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/server"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/world"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// script tells a world to a twin by requests alone, as one in any language would.
type script struct {
	t       *testing.T
	handler http.Handler
}

func newScript(t *testing.T, cfg twin.Config) script {
	t.Helper()
	tw, err := twin.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tw.Close() })
	handler, err := server.New(tw, "")
	if err != nil {
		t.Fatal(err)
	}
	return script{t, handler}
}

type fields = map[string]any

// send makes a request that has to succeed, with a body as JSON unless it is nil. A path that
// doesn't begin with a slash is the control plane's.
func (s script) send(method, path, token string, body any) []byte {
	s.t.Helper()
	if !strings.HasPrefix(path, "/") {
		path = "/__control/" + path
	}
	var sent io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			s.t.Fatal(err)
		}
		sent = strings.NewReader(string(raw))
	}
	r := httptest.NewRequestWithContext(s.t.Context(), method, path, sent)
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, r)
	if w.Code/100 != 2 {
		s.t.Fatalf("%s %s %v: %d %s", method, path, body, w.Code, w.Body)
	}
	return w.Body.Bytes()
}

func (s script) put(path string, body fields) { s.t.Helper(); s.send(http.MethodPut, path, "", body) }

func (s script) at(at string) {
	s.t.Helper()
	s.send(http.MethodPost, "clock", "", fields{"set": at + ":00Z"})
}

func (s script) wait(by string) {
	s.t.Helper()
	s.send(http.MethodPost, "clock", "", fields{"advance": by})
}

// rules are who runs jobs from now on, instead of those before.
func (s script) rules(rules ...fields) {
	s.t.Helper()
	s.send(http.MethodDelete, "runners", "", nil)
	for _, r := range rules {
		s.send(http.MethodPost, "runners", "", r)
	}
}

// runs is a rule for the jobs of a branch of a pipeline by a name, which end with an exit status.
func runs(pipeline, branch, name string, seconds, exit int) fields {
	return fields{"name": name, "labels": []string{"pipeline=" + pipeline, "branch=" + branch}, "run_for": seconds, "outcome": fields{"exit_status": exit}}
}

// starts is one for those that nobody ends.
func starts(pipeline, branch, name string) fields {
	return fields{"name": name, "labels": []string{"pipeline=" + pipeline, "branch=" + branch}}
}

const acme = "/v2/organizations/" + world.Org

func (s script) one(method, path, token string, body any) (o fields) {
	s.t.Helper()
	if err := json.Unmarshal(s.send(method, path, token, body), &o); err != nil {
		s.t.Fatal(err)
	}
	return o
}

func (s script) build(token, pipeline, branch, commit, message string) (path string) {
	s.t.Helper()
	b := s.one(http.MethodPost, acme+"/pipelines/"+pipeline+"/builds", token, fields{"branch": branch, "commit": commit, "message": message})
	return fmt.Sprint(acme, "/pipelines/", pipeline, "/builds/", b["number"])
}

// job is the path of a build's job, by its place in it.
func (s script) job(build string, n int) string {
	s.t.Helper()
	jobs, _ := s.one(http.MethodGet, build+"?include_retried_jobs=true", world.OwenToken, nil)["jobs"].([]any)
	j, _ := jobs[n].(fields)
	return fmt.Sprint(build, "/jobs/", j["id"])
}

const bobBuilds = "bob-builds" // Bob's own reads alone

func (s script) people() {
	s.t.Helper()
	s.put("rate-limits", fields{"enabled": false})
	s.put("users/"+world.Owen, fields{"name": "Owen Owner"})
	s.put("users/"+world.Alice, fields{"name": "Alice Author"})
	s.put("users/"+world.Bob, fields{"name": "Bob Builder"})
	s.put("orgs/"+world.Org, fields{"owner": world.Owen, "name": "Acme", "members": fields{world.Alice: "admin", world.Bob: "admin"}})
	token := func(who, token, scopes string) {
		s.put("users/"+who, fields{"tokens": fields{token: fields{"organization": world.Org, "description": token, "scopes": strings.Fields(scopes)}}})
	}
	token(world.Owen, world.OwenToken, strings.Join(orgdomain.Scopes(), " "))
	token(world.Alice, world.AliceToken, "read_agents read_artifacts read_build_logs read_builds read_clusters read_job_env read_organizations read_pipelines read_user write_builds")
	token(world.Bob, world.BobToken, "read_builds")
	token(world.Bob, bobBuilds, "read_builds write_builds")
}

func (s script) pipelines(steps map[string]string) (pipeline func(name, repository string)) {
	s.t.Helper()
	s.put("orgs/"+world.Org, fields{"clusters": fields{"Default cluster": fields{"default_queue": "default"}}})
	var clusters []fields
	if err := json.Unmarshal(s.send(http.MethodGet, acme+"/clusters", world.OwenToken, nil), &clusters); err != nil {
		s.t.Fatal(err)
	}
	cluster := clusters[0]["id"]
	s.send(http.MethodPost, fmt.Sprint(acme, "/clusters/", cluster, "/queues"), world.OwenToken, fields{"key": "deploy"})
	return func(name, repository string) {
		s.t.Helper()
		s.send(http.MethodPost, acme+"/pipelines", world.OwenToken, fields{
			"name": name, "cluster_id": cluster, "repository": "git@github.com:acme/" + repository + ".git", "configuration": steps[strings.ToLower(name)],
		})
	}
}

// finished, blocked and underWay are the builds of the first three pipelines.
func (s script) finished(docs string) {
	s.t.Helper()
	const passed = "8f0c1d2e3b4a59687766554433221100ffeeddcc"
	s.at("2025-06-02T10:00")
	s.rules(runs("api", "main", "lint", 60, 1), runs("api", "main", "*", 60, 0))
	s.build(world.AliceToken, world.API, "main", passed, "Serve /metrics")
	s.at("2025-06-02T11:00")
	lint := runs("api", "rework-routes", "lint", 1, 0)
	lint["start_after"] = 45
	s.rules(runs("api", "rework-routes", "tests", 40, 2), lint)
	s.send(http.MethodPost, acme+"/pipelines/api/builds", bobBuilds, fields{
		"branch": "rework-routes", "commit": "1b2a39485766758493a2b1c0d9e8f70615243342", "message": "Rework the routes",
		"env": fields{"RACE": "true"}, "meta_data": fields{"ticket": "API-42"},
	})
	s.at("2025-06-02T12:00")
	s.rules()
	s.send(http.MethodPut, s.build(world.AliceToken, world.API, "try-arm", "2c3b4a5968778695a4b3c2d1e0f9081726354453", "Try arm64")+"/cancel", world.AliceToken, nil)
	s.at("2025-06-02T13:00")
	s.rules(runs("docs", "main", "*", 1, 0), runs("release", "main", "build", 1, 0))
	const explain = "3d4c5b6a798897a6b5c4d3e2f1001928374655a4"
	s.build(world.AliceToken, world.Docs, "main", explain, "Explain the metrics")
	s.at("2025-06-02T14:00")
	s.send(http.MethodPatch, acme+"/pipelines/docs", world.OwenToken, fields{"configuration": docs})
	s.build(world.AliceToken, world.Docs, "main", explain, "Explain the metrics")
	s.at("2025-06-02T15:00")
	s.build(world.AliceToken, world.Release, "main", passed, "Release 1.4")
}

func (s script) underWay() {
	s.t.Helper()
	s.at("2025-06-03T09:00")
	s.rules(runs("api", "rework-routes", "tests", 1, 1), starts("api", "rework-routes", "lint"), starts("api", "*", "tests"))
	s.build(bobBuilds, world.API, "rework-routes", "4e5d6c7b8a99a8b7c6d5e4f30112233445566778", "Rework the routes again")
	s.at("2025-06-03T09:05")
	s.send(http.MethodPut, s.build(world.AliceToken, world.API, "try-arm", "5f6e7d8c9baab9c8d7e6f5041223344556677889", "Try arm64 again")+"/cancel", world.AliceToken, nil)
	s.at("2025-06-03T09:10")
	s.build(world.AliceToken, world.API, "main", "607f8e9dacbbcad9e8f70615233445566778899a", "Count the requests")
	s.at("2025-06-03T09:15")
	s.rules()
	s.build(bobBuilds, world.API, "faster-tests", "718a9facbdccdbeaf908172634455667788990ab", "Run the tests in parallel")
}

func (s script) again(pipeline func(name, repository string)) {
	s.t.Helper()
	s.at("2025-06-04T09:00")
	pipeline("Web", "web")
	s.at("2025-06-04T10:00")
	flaky := runs("web", "main", "tests", 180, 1)
	flaky["times"] = 1
	s.rules(flaky, runs("web", "main", "tests", 180, 0), runs("web", "main", "deploy", 1, 0), starts("web", "charts", "tests"))
	web := s.build(world.AliceToken, world.Web, "main", "8293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5", "Show the metrics")
	s.wait("16m")
	s.send(http.MethodPut, s.job(web, 2)+"/unblock", world.AliceToken, fields{"fields": fields{"version": "2.1.0", "regions": []string{"eu", "au"}}})
	s.wait("5s")
	s.send(http.MethodPut, s.job(web, 3)+"/retry", world.AliceToken, nil)
	s.at("2025-06-04T11:00")
	s.build(bobBuilds, world.Web, "charts", "93a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6", "Draw charts")
	s.at("2025-06-04T11:15")
	s.build(bobBuilds, world.Web, "charts", "a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7", "Draw smaller charts")
}

// june is a month of builds: by day, four or five rules, the time, a build and the time again.
func (s script) june(pipeline func(name, repository string)) {
	s.t.Helper()
	s.at("2025-06-05T09:00")
	pipeline("Shop", "shop")
	for _, a := range [][2]string{{"linux-1", "os=linux"}, {"linux-2", "os=linux"}, {"deploy-1", "queue=deploy"}} {
		s.put("orgs/acme/agents/"+a[0], fields{"cluster": "Default cluster", "tags": []string{a[1]}})
	}
	flaked := map[int][]string{9: {"TestCheckout"}, 13: {"TestCheckout"}, 18: {"TestCheckout", "TestSearch"}, 25: {"TestCheckout"}}
	for day := 5; day <= 27; day++ {
		weekday := time.Date(2025, time.June, day, 0, 0, 0, 0, time.UTC).Weekday()
		if weekday == time.Saturday || weekday == time.Sunday {
			continue
		}
		s.at(fmt.Sprintf("2025-06-%02dT09:30", day)) // when yesterday's jobs are over, or today's rules would have them
		after, took := 5, 240+10*day
		if weekday == time.Monday {
			after = 600
		}
		rule := func(name, runner string, after, seconds int, outcome fields) fields {
			return fields{"name": name, "labels": []string{"pipeline=shop"}, "runner": runner, "start_after": after, "run_for": seconds, "outcome": outcome}
		}
		unit := fields{"exit_status": 0, "log": "ok  \tshop\t51.204s\n"}
		if day == 11 {
			unit = fields{"exit_status": 2, "log": "--- FAIL: TestPrices (0.01s)\n    prices_test.go:31: 1099, want 999\nFAIL\n"}
		}
		var rules []fields
		if flaked[day] != nil {
			first := rule("e2e", "linux-2", after, 60+took, e2e(flaked[day]))
			first["times"] = 1
			rules = append(rules, first, rule("e2e", "linux-1", after, took, e2e(nil)))
		}
		s.rules(append(rules,
			rule("e2e", "linux-2", after, 60+took, e2e(nil)), rule("unit", "linux-1", after, 60, unit),
			rule("image", "deploy-1", 20, 90, fields{"exit_status": 0, "log": "pushed shop:latest\n"}))...)
		s.build(world.AliceToken, world.Shop, "main", strings.Repeat(fmt.Sprintf("%08x", 0x9a1c3e5*day), 5), fmt.Sprintf("Merge what was ready on June %d", day))
	}
	s.wait("1h")
}

func e2e(failed []string) fields {
	exit := 0
	var log, cases strings.Builder
	for _, test := range []string{"TestCheckout", "TestLogin", "TestSearch"} {
		if slices.Contains(failed, test) {
			exit = 1
			log.WriteString("--- FAIL: " + test + " (30.00s)\n    page.go:88: timed out\n")
			cases.WriteString(`<testcase name="` + test + `"><failure>timed out</failure></testcase>`)
			continue
		}
		log.WriteString("--- PASS: " + test + " (12.40s)\n")
		cases.WriteString(`<testcase name="` + test + `"/>`)
	}
	return fields{"exit_status": exit, "log": log.String(), "artifacts": []fields{{"path": "reports/junit.xml", "mime_type": "text/xml", "content": `<testsuite name="e2e">` + cases.String() + "</testsuite>"}}}
}

// shows is each thing of a list as the API has it, and of a build each job's log and artifacts,
// without what a world told again has otherwise: IDs, the addresses with them, and times.
func (s script) shows(path string) (out []string) {
	s.t.Helper()
	list := func(path string) (all []fields) {
		if err := json.Unmarshal(s.send(http.MethodGet, path, world.OwenToken, nil), &all); err != nil {
			s.t.Fatal(err)
		}
		return all
	}
	for page := 1; ; page++ {
		all := list(fmt.Sprintf("%s%s?per_page=100&page=%d", acme, path, page))
		if len(all) == 0 {
			return out
		}
		for _, one := range all {
			if path == "/builds" {
				at := fmt.Sprint(acme, "/pipelines/", one["pipeline"].(fields)["slug"], "/builds/", one["number"]) //nolint:forcetypeassert // a build has one
				one = s.one(http.MethodGet, at+"?include_retried_jobs=true", world.OwenToken, nil)
				delete(one, "source")
				jobs, _ := one["jobs"].([]any)
				for _, j := range jobs {
					if job, _ := j.(fields); job["type"] == "script" && job["started_at"] != nil {
						of := fmt.Sprint(at, "/jobs/", job["id"])
						job["its log"] = s.one(http.MethodGet, of+"/log", world.OwenToken, nil)["content"]
						job["its artifacts"] = len(list(of + "/artifacts"))
					}
				}
			}
			bare(one)
			raw, err := json.Marshal(one)
			if err != nil {
				s.t.Fatal(err)
			}
			out = append(out, string(raw))
		}
	}
}

// bare takes away what shows says it does.
func bare(v any) {
	switch v := v.(type) {
	case fields:
		for name, value := range v {
			if name == "id" || name == "url" || strings.HasSuffix(name, "_id") || strings.HasSuffix(name, "_url") || strings.HasSuffix(name, "_uuid") || strings.HasSuffix(name, "_at") && value != nil {
				delete(v, name)
				continue
			}
			bare(value)
		}
	case []any:
		for _, one := range v {
			bare(one)
		}
	}
}

// TestExampleWorldByRequests: a script with an HTTP client alone tells the example world. What
// the API then says of each build is what it says of the world told in Go, but for IDs, for the
// seconds, and for a build of Bob's that began in Buildkite's interface.
func TestExampleWorldByRequests(t *testing.T) {
	t.Parallel()
	image, err := world.Base().Image()
	if err != nil {
		t.Fatal(err)
	}
	told := newScript(t, twin.Config{From: image})
	told.put("rate-limits", fields{"enabled": false})
	clk, err := clock.NewStep(time.Date(2025, time.April, 7, 9, 0, 0, 0, time.UTC), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	s := newScript(t, twin.Config{Clock: clk, Rand: rng.New(1)})
	steps := map[string]string{}
	var all []fields
	if err := json.Unmarshal(told.send(http.MethodGet, acme+"/pipelines", world.OwenToken, nil), &all); err != nil {
		t.Fatal(err)
	}
	for _, p := range all {
		steps[fmt.Sprint(p["slug"])] = fmt.Sprint(p["configuration"])
	}
	docs := steps["docs"]
	steps["docs"] = strings.Replace(docs, "command: make docs\n", "command: make docs\n    skip: Written by hand for now\n", 1)

	s.people()
	s.at("2025-04-08T09:00")
	pipeline := s.pipelines(steps)
	pipeline("API", "api")
	pipeline("Release", "api")
	pipeline("Docs", "docs")
	s.finished(docs)
	s.underWay()
	s.again(pipeline)
	s.june(pipeline)
	s.put("users/"+world.Bob, fields{"tokens": fields{bobBuilds: nil}})

	for _, path := range []string{"/pipelines", "/agents", "/clusters", "/builds"} {
		got, want := s.shows(path), told.shows(path)
		if len(got) != len(want) {
			t.Errorf("%s: %d by requests, and %d in Go", path, len(got), len(want))
			continue
		}
		for i := range got {
			if a, b := differ(got[i], want[i]); a != b {
				t.Errorf("%s, %d:\nby requests %s\nin Go       %s", path, i, a, b)
			}
		}
	}
}

// differ is where two texts begin to, with a little of what is around it.
func differ(a, b string) (partOfA, partOfB string) {
	at := 0
	for at < min(len(a), len(b)) && a[at] == b[at] {
		at++
	}
	part := func(s string) string { return s[max(0, at-100):min(len(s), at+100)] }
	return part(a), part(b)
}
