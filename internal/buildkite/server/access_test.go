package server_test

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

const unauthorized = `{"message":"Authentication required. Please supply a valid API Access Token: https://buildkite.com/docs/apis/rest-api#authentication"}`

func TestOnlyABearerTokenIsTaken(t *testing.T) {
	t.Parallel()
	f := at(t)
	for _, authorization := range []string{
		"", "alice-token", "Bearer", "Bearer ", "Bearer nobodys", "Bearer Alice-Token", "Bearer  alice-token", "Token alice-token",
		"Basic YWxpY2UtdG9rZW46", // alice-token as a user name
	} {
		got := f.send(http.MethodGet, "/v2/user", authorization, "")
		if got.status != http.StatusUnauthorized || got.header.Get("Ratelimit-Limit") != "" {
			t.Errorf("%q: %d %v", authorization, got.status, got.header)
		}
		f.want(got, unauthorized)
	}
	if got := f.send(http.MethodGet, "/v2/user", "bearer alice-token", ""); got.status != http.StatusOK {
		t.Errorf("the scheme in lower case: %d %s", got.status, got.raw)
	}
	got := f.send(http.MethodGet, "/v2/user", "Bearer eyJhbGciOiJSUzI1NiJ9.eyJpc3MiOiJ4In0.c2ln", "")
	if got.status != http.StatusNotImplemented || !strings.Contains(got.raw, "not implemented: a public-key credential") {
		t.Errorf("a JWT: %d %s", got.status, got.raw)
	}
}

func TestRefusalsAndTheirOrder(t *testing.T) {
	t.Parallel()
	f := at(t)
	const (
		noScope        = `{"message":"Forbidden"}`
		noOrganization = `{"message":"No organization found"}`
	)
	f.want(f.ask("user/get-current-user", "/v2/user", "alice-other", http.StatusForbidden), noScope)
	f.want(f.ask("organizations/get-organization", "/v2/organizations/acme", "bob-bare", http.StatusForbidden), noScope)
	f.want(f.ask("organizations/get-organization", "/v2/organizations/other", "alice-token", http.StatusNotFound), noOrganization)
	f.want(f.ask("organizations/get-organization", "/v2/organizations/none", "alice-token", http.StatusNotFound), noOrganization)
	// The scope is asked for before the organisation, and both before the twin says
	// what it doesn't have.
	f.want(f.ask("organizations/get-organization", "/v2/organizations/other", "bob-bare", http.StatusForbidden), noScope)
	f.want(f.ask("rate-limits/get-rate-limits", "/v2/organizations/other/rate_limit", "alice-token", http.StatusNotFound), noOrganization)
	// A token reaches its own organisation, not all of its user's.
	f.ask("organizations/get-organization", "/v2/organizations/other", "bob-elsewhere", http.StatusOK)
	f.ask("organizations/get-organization", "/v2/organizations/other", "bob-token", http.StatusNotFound)
	// None asks for no scope.
	f.ask("access-token/get-current-token", "/v2/access-token", "bob-bare", http.StatusOK)

	// A path nobody documents is a 404 whoever asks.
	f.want(f.send(http.MethodGet, "/v2/nothing", "", ""), `{"message":"Not Found"}`)
	for path, operation := range map[string]string{"/v2/meta": "meta/get-meta-information", "/": "root/get-root"} {
		if got := f.send(http.MethodGet, path, "", ""); got.status != http.StatusNotImplemented || !strings.Contains(got.raw, operation) {
			t.Errorf("%s needs no token: %d %s", path, got.status, got.raw)
		}
	}
}

func TestTokenExpires(t *testing.T) {
	t.Parallel()
	expires := newYear().AddDate(0, 0, 7)
	w := base().Do(alice, orgdomain.APITokenIssued{Token: "week", User: alice, Organization: "acme", Description: "A week", Scopes: []string{}, ExpiresAt: &expires})
	clk, err := clock.NewManual(expires.Add(-time.Second))
	if err != nil {
		t.Fatal(err)
	}
	f := serve(t, w, clk)
	if got := f.ask("access-token/get-current-token", "/v2/access-token", "week", http.StatusOK).object(t); got["expires_at"] != "2026-01-08T00:00:00Z" {
		t.Errorf("it expires at %v", got["expires_at"])
	}
	if _, err := f.twin.AdvanceClock(time.Second); err != nil {
		t.Fatal(err)
	}
	f.ask("access-token/get-current-token", "/v2/access-token", "week", http.StatusUnauthorized)
}

func TestPages(t *testing.T) {
	t.Parallel()
	f := at(t)
	if got := f.ask("organizations/list-organizations", "/v2/organizations?per_page=1", "alice-token", http.StatusOK); got.header["Link"] != nil {
		t.Errorf("one page has a Link, %v", got.header["Link"])
	}
	got := f.ask("organizations/list-organizations", "/v2/organizations/?page=2&per_page=1", "alice-token", http.StatusOK)
	f.want(got, "[]")
	first := "<" + f.url + `/v2/organizations?page=1&per_page=1>`
	if link := got.header.Get("Link"); link != first+`; rel="prev", `+first+`; rel="first"` {
		t.Errorf("past the end: %s", link)
	}
}

func TestRateLimits(t *testing.T) {
	t.Parallel()
	f := at(t) // 42 seconds before a minute
	get := func(token string, status int) answer {
		t.Helper()
		return f.ask("access-token/get-current-token", "/v2/access-token", token, status)
	}
	standing := func(a answer, prefix string) [5]string {
		var out [5]string
		for i, name := range []string{"Scope", "Limit", "Remaining", "Reset", "Warning"} {
			out[i] = a.header.Get(prefix + name)
		}
		return out
	}
	const user, whole, warning = "RateLimit-User-", "RateLimit-", "You have exceeded your API rate limit."

	got := get("bob-token", http.StatusOK)
	if s := standing(got, user); s != [5]string{"rest_user", "50", "49", "42", ""} {
		t.Errorf("bob's first: %v", s)
	}
	if s := standing(got, whole); s != [5]string{"rest", "200", "199", "42", ""} {
		t.Errorf("acme's first: %v", s)
	}
	for range 48 {
		get("bob-bare", http.StatusOK) // his limit, whichever token
	}
	if s := standing(get("bob-bare", http.StatusOK), user); s != [5]string{"rest_user", "50", "0", "42", warning} {
		t.Errorf("bob's fiftieth: %v", s)
	}
	for current := 51; current <= 55; current++ {
		got = get("bob-token", http.StatusTooManyRequests)
	}
	// The body of the page, to the letter.
	f.want(got, `{"message":"You have exceeded your API rate limit. Please wait 42 seconds before making more requests.",`+
		`"scope":"rest_user","limit":50,"current":55,"reset":42}`)
	if s := standing(got, whole); s != [5]string{"rest", "200", "145", "42", ""} {
		t.Errorf("acme's, which counts what was refused too: %v", s)
	}
	get("alice-token", http.StatusOK)   // she has her own
	get("bob-elsewhere", http.StatusOK) // and he has another there
	// A refused request does nothing.
	f.ask("access-token/revoke-current-token", "/v2/access-token", "bob-token", http.StatusTooManyRequests)

	if _, err := f.twin.AdvanceClock(42 * time.Second); err != nil {
		t.Fatal(err)
	}
	if s := standing(get("bob-token", http.StatusOK), user); s != [5]string{"rest_user", "50", "49", "60", ""} {
		t.Errorf("bob's in a new minute: %v", s)
	}

	// An organisation's own limits, and both run out at once.
	set := f.event("twin", orgdomain.RateLimitsSet{Organization: "acme", REST: new(3), RESTUser: new(2)})
	if set.status != http.StatusOK {
		t.Fatal(set)
	}
	get("bob-token", http.StatusOK)
	get("alice-token", http.StatusOK)
	got = get("bob-token", http.StatusTooManyRequests)
	if body := got.object(t); body["scope"] != "rest" || body["current"] != 4.0 {
		t.Errorf("over both: %s", got.raw)
	}
}

// TestRateLimitsOff: with the limits off nothing is counted, and on again both are whole.
func TestRateLimitsOff(t *testing.T) {
	t.Parallel()
	f := at(t)
	ask := func(times int, last string) {
		t.Helper()
		var got answer
		for range times {
			got = f.send(http.MethodGet, "/v2/access-token", "Bearer alice-token", "")
		}
		if left := strconv.Itoa(got.status) + " " + got.header.Get("Ratelimit-User-Remaining") + " " + got.header.Get("Ratelimit-Remaining"); left != last {
			t.Errorf("%d requests more: %s, want %s", times, left, last)
		}
	}
	ask(51, "429 0 149")
	const path, off, on = "/__control/rate-limits", `{"enabled":false}`, `{"enabled":true}`
	f.want(f.send(http.MethodGet, path, "", ""), on)
	f.want(f.send(http.MethodPut, path, "", off), off)
	ask(300, "200 50 200")
	f.want(f.send(http.MethodGet, path, "", ""), off)
	for range 2 { // which, once they are on, changes nothing
		f.want(f.send(http.MethodPut, path, "", on), on)
		ask(1, "200 49 199")
		ask(1, "200 48 198")
		f.want(f.send(http.MethodPut, path, "", off), off)
	}
	for _, bad := range []string{`{}`, `{"enabled":0}`, `{"off":true}`, ``} {
		if got := f.send(http.MethodPut, path, "", bad); got.status != http.StatusBadRequest {
			t.Errorf("%s: %d %s", bad, got.status, got.raw)
		}
	}
}

// TestRequestsAreCounted: a 403, a 404 and a 501 count, as every answer has the
// headers. A 401 is nobody's.
func TestRequestsAreCounted(t *testing.T) {
	t.Parallel()
	f := at(t)
	f.send(http.MethodGet, "/v2/user", "Bearer none", "")
	for i, path := range []string{"/v2/user", "/v2/organizations/none", "/v2/organizations/acme/members", "/v2/organizations/acme"} {
		got := f.send(http.MethodGet, path, "Bearer alice-other", "")
		if left := got.header.Get("Ratelimit-User-Remaining"); left != strconv.Itoa(49-i) {
			t.Errorf("%s, %d: %s remain", path, got.status, left)
		}
	}
}

// TestAskingForTheLimitsIsFree: "Requests to this endpoint don't count towards your
// organization's REST API rate limit, your per-user rate limit"
// (https://buildkite.com/docs/apis/rest-api/organizations/rate-limits), so who has
// nothing left can ask.
func TestAskingForTheLimitsIsFree(t *testing.T) {
	t.Parallel()
	f := at(t)
	const endpoint = "/v2/organizations/acme/rate_limit"
	for range 3 {
		got := f.send(http.MethodGet, endpoint, "Bearer alice-token", "")
		if got.status != http.StatusNotImplemented || got.header.Get("Ratelimit-User-Remaining") != "50" || got.header.Get("Ratelimit-Remaining") != "200" {
			t.Fatalf("it counts: %v", got.header)
		}
	}
	for range 50 {
		f.send(http.MethodGet, "/v2/access-token", "Bearer alice-token", "")
	}
	f.ask("access-token/get-current-token", "/v2/access-token", "alice-token", http.StatusTooManyRequests)
	got := f.send(http.MethodGet, endpoint, "Bearer alice-token", "")
	if got.status != http.StatusNotImplemented || got.header.Get("Ratelimit-User-Remaining") != "0" || got.header.Get("Ratelimit-Remaining") != "149" {
		t.Errorf("with nothing left: %v", got.header)
	}
}

func TestHeadIsAGetWithoutItsBody(t *testing.T) {
	t.Parallel()
	f := at(t)
	get := f.send(http.MethodGet, "/v2/organizations/acme", "Bearer alice-token", "")
	head := f.send(http.MethodHead, "/v2/organizations/acme", "Bearer alice-token", "")
	if head.status != http.StatusOK || head.raw != "" || head.header.Get("Content-Length") != strconv.Itoa(len(get.raw)) {
		t.Errorf("%d %q %v", head.status, head.raw, head.header)
	}
	for name, want := range map[string]string{
		"Content-Type": "application/json; charset=utf-8", "Date": "Thu, 01 Jan 2026 01:00:18 GMT",
		"Access-Control-Allow-Origin": "*", "Access-Control-Expose-Headers": "Link",
	} {
		if get.header.Get(name) != want || head.header.Get(name) != want {
			t.Errorf("%s is %q, and a HEAD's %q; want %q", name, get.header.Get(name), head.header.Get(name), want)
		}
	}
}
