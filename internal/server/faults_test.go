package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
)

// script posts a fault rule, which must be accepted, and returns its ID.
func (f *fixture) script(rule string) int64 {
	f.t.Helper()
	r := f.do(http.MethodPost, "/_twin/faults", "", rule)
	if r.status != http.StatusOK {
		f.t.Fatalf("script %s: %d %s", rule, r.status, r.body)
	}
	var out struct {
		Appended []struct {
			Seq int64 `json:"seq"`
		} `json:"appended"`
	}
	if err := json.Unmarshal([]byte(r.body), &out); err != nil || len(out.Appended) != 1 {
		f.t.Fatalf("script answer %s: %v", r.body, err)
	}
	return out.Appended[0].Seq
}

type faultState struct {
	ID      int64  `json:"id"`
	Effect  string `json:"effect"`
	Matched int64  `json:"matched"`
	Fired   int64  `json:"fired"`
}

func (f *fixture) faults() []faultState {
	f.t.Helper()
	r := f.do(http.MethodGet, "/_twin/faults", "", "")
	var out struct {
		Rules []faultState `json:"rules"`
	}
	if r.status != http.StatusOK || json.Unmarshal([]byte(r.body), &out) != nil {
		f.t.Fatalf("faults: %d %s", r.status, r.body)
	}
	return out.Rules
}

const (
	repoQuery = `query Repo { repository(owner: "acme", name: "web") { name } }`
	repoData  = `{"data":{"repository":{"name":"web"}}}`
	// The fixture's request IDs count requests: the nth is ...%08X.
	contentMessage   = "You have exceeded a secondary rate limit and have been temporarily blocked from content creation. Please retry your request again later. For more on scraping GitHub and how it may affect your rights, please review our Terms of Service (https://docs.github.com/en/site-policy/github-terms/github-terms-of-service) If you reach out to GitHub Support for help, please include the request ID 0000:000000:0000000:0000000:%08X and timestamp 2026-01-01 00:01:00 UTC."
	secondaryMessage = "You have exceeded a secondary rate limit. Please wait a few minutes before you try again. If you reach out to GitHub Support for help, please include the request ID 0000:000000:0000000:0000000:%08X."
)

// TestFaultEffects scripts each effect on the second matching call and checks,
// through both APIs as an unmodified client calls them, that the first and
// third calls are answered normally and the second is GitHub's failure.
func TestFaultEffects(t *testing.T) {
	t.Parallel()

	for _, tc := range faultEffectCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			checkFaultEffect(t, tc.graphQL, tc.token, `"effect":"`+tc.effect+`"`+tc.extra, tc.want(2))
		})
	}
}

// faultEffectCase is an effect, how it is scripted and called, and what it
// answers given the faulted call's request number.
type faultEffectCase struct {
	name, effect, extra string
	graphQL             bool
	token               string
	want                func(requestID int64) faultWant
}

func faultEffectCases() []faultEffectCase {
	return []faultEffectCase{
		{"REST primary, user", "primary_rate_limit", "", false, "alice-token", func(n int64) faultWant {
			return faultWant{http.StatusForbidden,
				fmt.Sprintf(`{"message":"API rate limit exceeded for user ID 1. If you reach out to GitHub Support for help, please include the request ID 0000:000000:0000000:0000000:%08X.","documentation_url":"https://docs.github.com/rest/overview/rate-limits-for-the-rest-api","status":"403"}`, n),
				map[string]string{"X-Ratelimit-Limit": "5000", "X-Ratelimit-Remaining": "0", "X-Ratelimit-Used": "5000", "X-Ratelimit-Resource": "core", "X-Ratelimit-Reset": "1767229260"}}
		}},
		{"REST primary 429, reset in 90s", "primary_rate_limit", `,"status":429,"reset_after":90`, false, "alice-token", func(n int64) faultWant {
			return faultWant{http.StatusTooManyRequests,
				fmt.Sprintf(`{"message":"API rate limit exceeded for user ID 1. If you reach out to GitHub Support for help, please include the request ID 0000:000000:0000000:0000000:%08X.","documentation_url":"https://docs.github.com/rest/overview/rate-limits-for-the-rest-api","status":"429"}`, n),
				map[string]string{"X-Ratelimit-Remaining": "0", "X-Ratelimit-Reset": "1767225750"}}
		}},
		{"REST primary, anonymous", "primary_rate_limit", "", false, "", func(int64) faultWant {
			return faultWant{http.StatusForbidden,
				`{"message":"API rate limit exceeded for 127.0.0.1. (But here's the good news: Authenticated requests get a higher rate limit. Check out the documentation for more details.)","documentation_url":"https://docs.github.com/rest/overview/resources-in-the-rest-api#rate-limiting"}`,
				map[string]string{"X-Ratelimit-Limit": "60", "X-Ratelimit-Remaining": "0", "X-Ratelimit-Used": "60", "X-Ratelimit-Resource": "core"}}
		}},
		{"REST secondary", "secondary_rate_limit", `,"retry_after":30`, false, "bob-token", func(n int64) faultWant {
			return faultWant{http.StatusForbidden,
				`{"message":"` + fmt.Sprintf(secondaryMessage, n) + `","documentation_url":"https://docs.github.com/free-pro-team@latest/rest/overview/rate-limits-for-the-rest-api#about-secondary-rate-limits","status":"403"}`,
				// The budget as it stands, which a secondary limit doesn't touch.
				map[string]string{"Retry-After": "30", "X-Ratelimit-Limit": "5000", "X-Ratelimit-Resource": "core"}}
		}},
		// From inside the API: the version and budget headers, no Retry-After.
		{"REST content creation", "content_creation_limit", "", false, "bob-token", func(n int64) faultWant {
			return faultWant{http.StatusForbidden,
				`{"message":"` + fmt.Sprintf(contentMessage, n) + `","documentation_url":"/rest/overview/rate-limits-for-the-rest-api#about-secondary-rate-limits","status":"403"}`,
				map[string]string{"Retry-After": "", "X-Github-Api-Version-Selected": "2022-11-28", "X-Ratelimit-Resource": "core", "X-Ratelimit-Used": "2"}}
		}},
		{"REST timeout", "timeout", "", false, "alice-token", func(int64) faultWant {
			return faultWant{http.StatusBadGateway, `{"message":"Server Error"}`, nil}
		}},
		{"REST 502", "bad_gateway", "", false, "alice-token", func(int64) faultWant {
			return faultWant{http.StatusBadGateway, `{"message":"Server Error"}`, nil}
		}},
		{"REST 503", "service_unavailable", "", false, "", func(int64) faultWant {
			return faultWant{http.StatusServiceUnavailable, `{"message":"No server is currently available to service your request. Sorry about that. Please try resubmitting your request and contact us if the problem persists."}`, nil}
		}},
		{"GraphQL primary, user", "primary_rate_limit", "", true, "bob-token", func(int64) faultWant {
			return faultWant{http.StatusOK, `{"errors":[{"type":"RATE_LIMITED","message":"API rate limit exceeded for user ID 2."}]}`,
				map[string]string{"X-Ratelimit-Limit": "5000", "X-Ratelimit-Remaining": "0", "X-Ratelimit-Resource": "graphql"}}
		}},
		{"GraphQL secondary 429", "secondary_rate_limit", `,"status":429`, true, "alice-token", func(n int64) faultWant {
			return faultWant{http.StatusTooManyRequests,
				`{"message":"` + fmt.Sprintf(secondaryMessage, n) + `","documentation_url":"https://docs.github.com/free-pro-team@latest/rest/overview/rate-limits-for-the-rest-api#about-secondary-rate-limits","status":"429"}`,
				map[string]string{"Retry-After": "60"}}
		}},
		{"GraphQL content creation", "content_creation_limit", "", true, "alice-token", func(n int64) faultWant {
			return faultWant{http.StatusForbidden,
				`{"message":"` + fmt.Sprintf(contentMessage, n) + `","documentation_url":"/rest/overview/rate-limits-for-the-rest-api#about-secondary-rate-limits","status":"403"}`,
				map[string]string{"Retry-After": "", "X-Ratelimit-Resource": "graphql"}}
		}},
		{"GraphQL timeout 504", "timeout", `,"status":504`, true, "alice-token", func(int64) faultWant {
			return faultWant{http.StatusGatewayTimeout, `{"message":"We couldn't respond to your request in time. Sorry about that. Please try resubmitting your request and contact us if the problem persists."}`, nil}
		}},
		{"GraphQL 503", "service_unavailable", "", true, "alice-token", func(int64) faultWant {
			return faultWant{http.StatusServiceUnavailable, `{"message":"No server is currently available to service your request. Sorry about that. Please try resubmitting your request and contact us if the problem persists."}`, nil}
		}},
	}
}

// faultWant is what a fault should answer.
type faultWant struct {
	status  int
	body    string
	headers map[string]string
}

// checkFaultEffect scripts a fault on the second call of a REST read or a
// GraphQL operation, and checks the calls before and after it are answered
// normally and the second with want.
func checkFaultEffect(t *testing.T, graphQL bool, token, effect string, w faultWant) {
	t.Helper()
	f := newManual(t)
	match := `"method":"GET","path":"/repos/{owner}/{repo}/pulls"`
	call := func() reply { return f.do(http.MethodGet, "/repos/acme/web/pulls", token, "") }
	if graphQL {
		match = `"operation":"Repo"`
		call = func() reply { return f.query(token, repoQuery) }
	}
	f.script(`{` + match + `,"after":1,"times":1,` + effect + `}`)

	first := call()
	if first.status != http.StatusOK || (graphQL && first.body != repoData) {
		t.Fatalf("before the fault: %d %s", first.status, first.body)
	}
	got := call()
	if got.status != w.status || got.body != w.body {
		t.Errorf("the fault:\n got %d %s\nwant %d %s", got.status, got.body, w.status, w.body)
	}
	if ct := got.header.Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("content type %q", ct)
	}
	for k, v := range w.headers {
		if g := got.header.Get(k); g != v {
			t.Errorf("header %s = %q, want %q", k, g, v)
		}
	}
	if third := call(); third.status != first.status || third.body != first.body {
		t.Errorf("after the fault: %d %s", third.status, third.body)
	}
	if fs := f.faults(); len(fs) != 1 || fs[0].Matched != 3 || fs[0].Fired != 1 {
		t.Errorf("rule state %+v", fs)
	}
}

// TestFaultWindowsAndMatching checks which calls a rule counts and faults:
// nth, next N and from a point on, the path pattern and the method, the
// GraphQL operation (named or by operationName), and that the oldest rule
// wins while every matching rule counts.
func TestFaultWindowsAndMatching(t *testing.T) {
	t.Parallel()
	f := newManual(t)
	statuses := func(n int, call func() reply) string {
		out := make([]string, 0, n)
		for range n {
			out = append(out, strconv.Itoa(call().status))
		}
		return strings.Join(out, " ")
	}
	get := func(path string) func() reply {
		return func() reply { return f.do(http.MethodGet, path, "alice-token", "") }
	}

	// Next 2 calls: a different repository matches the pattern, a different
	// path or method doesn't, and isn't counted.
	f.script(`{"path":"/repos/{owner}/*/pulls/","method":"GET","times":2,"effect":"bad_gateway"}`)
	if got := statuses(1, get("/orgs/acme")); got != "200" {
		t.Errorf("unmatched path: %s", got)
	}
	if r := f.do(http.MethodHead, "/repos/acme/web/pulls", "alice-token", ""); r.status == http.StatusBadGateway {
		t.Error("HEAD matched a GET rule")
	}
	if got := statuses(3, get("/repos/acme/api/pulls?per_page=1")); got != "502 502 200" {
		t.Errorf("next two (query ignored): %s", got)
	}
	f.do(http.MethodDelete, "/_twin/faults", "", "")
	if fs := f.faults(); len(fs) != 0 {
		t.Fatalf("cleared: %+v", fs)
	}

	// From the third call on, with ** for the rest of the path; and an older
	// rule wins over a newer one, which still counts the call.
	older := f.script(`{"path":"/repos/acme/web/**","after":2,"effect":"service_unavailable"}`)
	newer := f.script(`{"path":"/repos/**","after":3,"times":1,"effect":"bad_gateway"}`)
	if got := statuses(6, get("/repos/acme/web/pulls")); got != "200 200 503 503 503 503" {
		t.Errorf("from the third on: %s", got)
	}
	if got := statuses(1, get("/repos/acme/api/pulls")); got != "200" {
		t.Errorf("newer rule's window is past: %s", got)
	}
	fs := f.faults()
	if len(fs) != 2 || fs[0].ID != older || fs[0].Matched != 6 || fs[0].Fired != 4 || fs[1].ID != newer || fs[1].Matched != 7 || fs[1].Fired != 0 {
		t.Errorf("rule states %+v", fs)
	}
	f.do(http.MethodDelete, "/_twin/faults", "", "")

	// The nth GraphQL call of an operation; other operations aren't counted.
	f.script(`{"operation":"Repo","after":1,"times":1,"effect":"timeout"}`)
	other := func() reply { return f.query("alice-token", `query Other { viewer { login } }`) }
	named := func() reply {
		return f.do(http.MethodPost, "/graphql", "alice-token", `{"query":"query A { viewer { login } } query Repo { viewer { login } }","operationName":"Repo"}`)
	}
	if got := statuses(2, other) + " " + statuses(1, func() reply { return f.query("alice-token", repoQuery) }) + " " + statuses(2, named); got != "200 200 200 502 200" {
		t.Errorf("nth operation: %s", got)
	}
}

// TestScheduledFaultRule checks a rule dated after the clock's now: it isn't
// in force, or counting, until the clock reaches it.
func TestScheduledFaultRule(t *testing.T) {
	t.Parallel()
	f := newManual(t)
	f.do(http.MethodPost, "/_twin/faults", "", `{"at":"2026-01-01T00:02:00Z","path":"/repos/acme/web/pulls","times":1,"effect":"bad_gateway"}`)
	if r := f.do(http.MethodGet, "/repos/acme/web/pulls", "alice-token", ""); r.status != http.StatusOK {
		t.Errorf("before the rule: %d", r.status)
	}
	if fs := f.faults(); len(fs) != 0 {
		t.Errorf("listed early: %+v", fs)
	}
	f.do(http.MethodPost, "/_twin/clock", "", `{"advance":"60s"}`)
	if r := f.do(http.MethodGet, "/repos/acme/web/pulls", "alice-token", ""); r.status != http.StatusBadGateway {
		t.Errorf("once due: %d", r.status)
	}
}

// TestFaultControlErrors checks the control plane's statuses for rules.
func TestFaultControlErrors(t *testing.T) {
	t.Parallel()
	f := newManual(t)
	for body, status := range map[string]int{
		`{"path":"/x","effect":"timeout","bogus":1}`: http.StatusBadRequest,
		`not json`:                         http.StatusBadRequest,
		`{"path":"/x","effect":"explode"}`: http.StatusUnprocessableEntity,
		`{"path":"/x","operation":"Y","effect":"timeout"}`:             http.StatusUnprocessableEntity,
		`{"effect":"timeout"}`:                                         http.StatusUnprocessableEntity,
		`{"path":"x","effect":"timeout"}`:                              http.StatusUnprocessableEntity,
		`{"path":"/x","effect":"bad_gateway","status":503}`:            http.StatusUnprocessableEntity,
		`{"path":"/x","effect":"timeout","retry_after":3}`:             http.StatusUnprocessableEntity,
		`{"path":"/x","effect":"timeout","times":0}`:                   http.StatusUnprocessableEntity,
		`{"path":"/**/x","effect":"timeout"}`:                          http.StatusUnprocessableEntity,
		`{"operation":"Q","method":"GET","effect":"timeout"}`:          http.StatusUnprocessableEntity,
		`{"at":"2025-01-01T00:00:00Z","path":"/x","effect":"timeout"}`: http.StatusUnprocessableEntity,
	} {
		if r := f.do(http.MethodPost, "/_twin/faults", "", body); r.status != status {
			t.Errorf("%s: %d %s, want %d", body, r.status, r.body, status)
		}
	}
	// Only the harness scripts faults.
	line := `{"actor":"alice","type":"fault_scripted","payload":{"path":"/x","effect":"timeout"}}`
	if r := f.do(http.MethodPost, "/_twin/events", "", line); r.status != http.StatusUnprocessableEntity {
		t.Errorf("a user scripting a fault: %d %s", r.status, r.body)
	}
	if r := f.do(http.MethodPut, "/_twin/faults", "", ""); r.status != http.StatusMethodNotAllowed || r.header.Get("Allow") != "DELETE, GET, POST" {
		t.Errorf("PUT: %d %q", r.status, r.header.Get("Allow"))
	}
}

// TestSeedCarryingFaultsReplays runs one script of requests against a twin
// whose faults were scripted live, then against a twin built from its saved
// events, and against a second twin from the same seed: every answer, in
// order, is the same, because the rules are in the log and the calls are
// counted in the order the twin serialises them.
func TestSeedCarryingFaultsReplays(t *testing.T) {
	t.Parallel()
	script := func(f *fixture) []string {
		out := make([]string, 0, 12)
		for i := range 4 {
			for _, r := range []reply{
				f.do(http.MethodGet, "/repos/acme/web/pulls", "alice-token", ""),
				f.query("bob-token", repoQuery),
				f.do(http.MethodGet, "/repos/acme/api/pulls", "", ""),
			} {
				out = append(out, fmt.Sprintf("%d %d %s %s", i, r.status, r.header.Get("Retry-After"), r.body))
			}
		}
		return out
	}

	live := newManual(t)
	live.script(`{"path":"/repos/{owner}/{repo}/pulls","after":1,"times":2,"effect":"secondary_rate_limit"}`)
	live.script(`{"operation":"Repo","after":2,"effect":"primary_rate_limit"}`)
	live.script(`{"method":"GET","path":"/repos/**","times":1,"effect":"service_unavailable"}`)
	saved := live.do(http.MethodGet, "/_twin/events", "", "").body
	if strings.Count(saved, `"type":"fault_scripted"`) != 3 {
		t.Fatalf("saved events don't carry the rules:\n%s", saved)
	}
	want := script(live)
	faulted := 0
	for _, w := range want {
		if !strings.Contains(w, " 200 ") {
			faulted++
		}
	}
	if faulted < 4 {
		t.Fatalf("the script met too few faults to mean anything: %q", want)
	}

	for run := range 2 {
		clk, err := clock.NewManual(start())
		if err != nil {
			t.Fatal(err)
		}
		tw, err := twin.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: bytes.NewReader([]byte(saved))})
		if err != nil {
			t.Fatal(err)
		}
		h, err := New(tw)
		if err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(h)
		got := script(&fixture{t: t, twin: tw, srv: srv})
		srv.Close()
		if err := tw.Close(); err != nil {
			t.Error(err)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("run %d, answer %d:\n got %s\nwant %s", run, i, got[i], want[i])
			}
		}
	}
}

// TestFaultNamesABotsInstallation checks an App's bot is named by its
// installation's ID in a primary limit, not its own.
func TestFaultNamesABotsInstallation(t *testing.T) {
	t.Parallel()
	f := newManual(t)
	r := f.do(http.MethodPost, "/_twin/events", "", `{"actor":"alice","type":"app_registered","payload":{"slug":"ci","name":"CI","owner":"acme"}}
{"actor":"alice","type":"app_installed","payload":{"app":"ci","org":"acme","repository_selection":"all","permissions":{"pull_requests":"read"}}}
{"actor":"twin","type":"token_issued","payload":{"token":"ci-token","login":"ci[bot]"}}
`)
	if r.status != http.StatusOK {
		t.Fatalf("seed the App: %d %s", r.status, r.body)
	}
	f.script(`{"operation":"Repo","effect":"primary_rate_limit"}`)
	// The App is event 10, so its bot is 10; the installation is 11.
	if r := f.query("ci-token", repoQuery); r.body != `{"errors":[{"type":"RATE_LIMITED","message":"API rate limit exceeded for installation ID 11."}]}` {
		t.Errorf("bot: %d %s", r.status, r.body)
	}
}

// TestFaultRulesDontStepTheClock checks a fault rule and a clear leave a step
// clock where it was: they aren't GitHub writes, so a run with faults has the
// same timestamps as one without (its later IDs still shift by one each).
func TestFaultRulesDontStepTheClock(t *testing.T) {
	t.Parallel()
	f := newStep(t)
	before := f.do(http.MethodGet, "/_twin/clock", "", "").body
	f.script(`{"path":"/user","effect":"timeout"}`)
	f.do(http.MethodDelete, "/_twin/faults", "", "")
	if after := f.do(http.MethodGet, "/_twin/clock", "", "").body; after != before {
		t.Errorf("clock moved: %s, then %s", before, after)
	}
	r := f.do(http.MethodPost, "/_twin/events", "", `{"actor":"alice","type":"user_profile_changed","payload":{"login":"alice","name":"A"}}`)
	if r.status != http.StatusOK || f.do(http.MethodGet, "/_twin/clock", "", "").body == before {
		t.Errorf("a GitHub write should still step the clock: %d %s", r.status, r.body)
	}
}

// TestRepositoryCreationLimit scripts GitHub's limit on creating
// repositories for GraphQL's createRepository: the resolver answers it as a
// RATE_LIMITED error at the field, beside a null payload, in a 200, and
// creates nothing (captured: org-writes-graphql 044); the next call creates.
func TestRepositoryCreationLimit(t *testing.T) {
	t.Parallel()
	f := newManual(t)
	f.script(`{"operation":"Create","times":1,"effect":"repository_creation_limit"}`)
	create := `mutation Create { createRepository(input: {name: "limited", visibility: PRIVATE}) { repository { name } } }`
	got := f.query("alice-token", create)
	want := `{"data":{"createRepository":null},"errors":[{"type":"RATE_LIMITED","path":["createRepository"],"locations":[{"line":1,"column":19}],"message":"You have created too many repositories, too quickly. Please try again later."}]}`
	if got.status != http.StatusOK || got.body != want {
		t.Errorf("the limit:\n got %d %s\nwant 200 %s", got.status, got.body, want)
	}
	if r := f.do(http.MethodGet, "/repos/alice/limited", "alice-token", ""); r.status != http.StatusNotFound {
		t.Errorf("a limited create created: %d %s", r.status, r.body)
	}
	if got := f.query("alice-token", create); got.body != `{"data":{"createRepository":{"repository":{"name":"limited"}}}}` {
		t.Errorf("after the limit: %d %s", got.status, got.body)
	}
	// It is GraphQL's alone.
	if r := f.do(http.MethodPost, "/_twin/faults", "", `{"path":"/user/repos","effect":"repository_creation_limit"}`); r.status != http.StatusUnprocessableEntity {
		t.Errorf("a REST rule: %d %s", r.status, r.body)
	}
}
