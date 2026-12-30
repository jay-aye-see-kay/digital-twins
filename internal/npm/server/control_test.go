package server_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/story"
)

// TestControlPlane tells a story through /__control alone, on the default clock.
func TestControlPlane(t *testing.T) {
	t.Parallel()
	step := func(start time.Time) *clock.Clock {
		t.Helper()
		clk, err := clock.NewStep(start, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		return clk
	}
	f := serve(t, story.New(newYear()), step(newYear()))
	want := func(status int, contains, method, path, body string) {
		t.Helper()
		got := f.send(method, path, "", body)
		if got.status != status || !strings.Contains(got.raw, contains) {
			t.Fatalf("%s %s: %d %s\nwant %d with %s", method, path, got.status, got.raw, status, contains)
		}
	}
	signUp := eventlog.By("ann", orgdomain.UserCreated{Name: "ann", Email: "ann@acme.test"})
	if _, n, err := f.twin.Do(signUp, eventlog.By("bob", orgdomain.OrgCreated{Name: "acme"})); n != 1 || err == nil {
		t.Fatalf("by nobody: %d, %v", n, err)
	}
	want(200, `"seq":0`, "GET", "/__control/status", "")
	f.tell(signUp,
		eventlog.By("ann", orgdomain.OrgCreated{Name: "acme"}),
		eventlog.By("ann", orgdomain.TokenIssued{Token: "t", User: "ann", Kind: orgdomain.Granular, Name: "T", Scopes: []string{"@acme"}, Access: orgdomain.ReadWrite}))
	want(200, `"seq":3,"clock":{"now":"2026-01-01T00:00:03Z","running":false,"step_seconds":1},"next_due":null,"refused_follow_ups":0}`, "GET", "/__control/status", "")
	f.want("the token", f.send(http.MethodGet, whoami, "Bearer t", ""), http.StatusOK, user("ann"))
	f.tell(eventlog.Draft{Actor: "ann", At: time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC), Payload: orgdomain.TokenRevoked{Token: "t"}})
	want(200, `"now":"2026-01-01T01:00:00Z"`, "GET", "/__control/clock", "")
	f.want("the token, revoked", f.send(http.MethodGet, whoami, "Bearer t", ""), http.StatusUnauthorized, unauthorized)
	for _, others := range []string{"faults", "webhooks", "rate-limits"} { // npm has none, or no rule is known
		want(404, "no such control endpoint", "GET", "/__control/"+others, "")
	}
}

// TestWorldByRequest: users, organisations and tokens are made or changed, by what is given
// alone, and all of it or none; and downloads add up.
func TestWorldByRequest(t *testing.T) { //nolint:funlen // one story
	t.Parallel()
	clk, err := clock.NewStep(newYear(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	f := serve(t, story.New(newYear()), clk)
	put := func(path, body string) {
		t.Helper()
		if got := f.send(http.MethodPut, "/__control/"+path, "", body); got.status != http.StatusNoContent {
			t.Fatalf("PUT %s %s: %d %s", path, body, got.status, got.raw)
		}
	}
	refused := func(status int, says, path, body string) {
		t.Helper()
		before, method := f.seq(), http.MethodPut
		if path == "downloads" {
			method = http.MethodPost
		}
		got := f.send(method, "/__control/"+path, "", body)
		if got.status != status || !strings.Contains(got.raw, says) || f.seq() != before {
			t.Errorf("%s %s %s: %d %s, want %d with %s, and nothing written", method, path, body, got.status, got.raw, status, says)
		}
		controltest.Plain(t, got.raw)
	}
	again := func(path, body string) {
		t.Helper()
		put(path, body)
		before := f.seq()
		if put(path, body); f.seq() != before {
			t.Errorf("PUT %s %s: twice, and it wrote %d times more", path, body, f.seq()-before)
		}
	}
	for _, name := range []string{"ann", "bob", "cleo"} {
		again("users/"+name, `{"email":"`+name+`@x.test","two_factor":"auth-and-writes"}`)
	}
	again("orgs/x", `{"owner":"ann","paid":true,"members":{"bob":"developer","cleo":"admin"},"teams":{"readers":{"members":["bob"]},"developers":{"members":["ann","cleo"]}}}`)
	again("users/ann", `{"tokens":{"ann-ci":{"name":"CI","scopes":["@x"],"packages":["y"],"packages_and_scopes_permission":"read-write","bypass_2fa":true,"cidr":["127.0.0.0/8"]},"ann":{}}}`)
	again("users/bob", `{"tokens":{"bob":{"expires_at":"2026-03-01T00:00:00Z"}}}`)
	f.want("a session", f.send(http.MethodGet, whoami, "Bearer bob", ""), http.StatusOK, user("bob"))

	if got, _ := f.publish("ann-ci", "@x/secret", document(t, pack("@x/secret", "1.0.0"), "restricted")); got.status != http.StatusOK {
		t.Fatalf("a publish: %d %s", got.status, got.raw)
	}
	reads := func(want int) {
		t.Helper()
		if got := f.send(http.MethodGet, "/@x%2fsecret", "Bearer bob", ""); got.status != want {
			t.Errorf("bob reads it with a %d, want %d", got.status, want)
		}
	}
	reads(http.StatusNotFound)
	again("orgs/x", `{"teams":{"readers":{"packages":{"@x/secret":"read-only"}}}}`)
	reads(http.StatusOK)
	again("orgs/x", `{"teams":{"readers":{"packages":{"@x/secret":null}}}}`)
	reads(http.StatusNotFound)
	put("orgs/x", `{"teams":{"readers":{"packages":{"@x/secret":"read-write"}}}}`)
	again("orgs/x", `{"teams":{"readers":{"members":[]}}}`)
	reads(http.StatusNotFound)
	put("orgs/x", `{"teams":{"readers":{"members":["bob"]}}}`)
	reads(http.StatusOK)
	again("orgs/x", `{"teams":{"readers":null}}`)
	reads(http.StatusNotFound)
	again("orgs/x", `{"members":{"bob":null,"cleo":"owner"}}`)
	put("orgs/x", `{"owner":"cleo"}`)
	again("users/bob", `{"tokens":{"bob":null}}`)
	f.want("one taken away", f.send(http.MethodGet, whoami, "Bearer bob", ""), http.StatusUnauthorized, unauthorized)

	put("users/ann", `{"tokens":{"ann-ci":{"packages_and_scopes_permission":"read-only"}}}`)
	if got, _ := f.publish("ann-ci", "@x/secret", document(t, pack("@x/secret", "1.1.0"), "restricted")); got.status == http.StatusOK {
		t.Error("a token that may only read published")
	}
	again("users/ann", `{"tokens":{"ann-ci":{"packages_and_scopes_permission":"read-write"}}}`)
	if got, _ := f.publish("ann-ci", "@x/secret", document(t, pack("@x/secret", "1.1.0"), "restricted")); got.status != http.StatusOK {
		t.Errorf("one that may write again: %d %s", got.status, got.raw)
	}
	again("users/cleo", `{"tokens":{"bob":{}}}`) // which was taken from him
	f.want("one that is over, given to another", f.send(http.MethodGet, whoami, "Bearer bob", ""), http.StatusOK, user("cleo"))
	refused(422, "tokens.new: a granular token has a name", "users/ann", `{"tokens":{"new":{"bypass_2fa":true}}}`)
	refused(422, "members.dora: not found", "orgs/x", `{"members":{"dora":"developer"}}`)
	refused(422, "tokens.ann: not allowed: it is the token of ann", "users/cleo", `{"tokens":{"ann":null}}`)
	refused(422, "it is the token of ann", "users/cleo", `{"tokens":{"ann":{}}}`)
	refused(422, "a granular token has a name", "users/ann", `{"tokens":{"new":{"scopes":["@x"]}}}`)
	refused(422, "paid: it was made with false", "users/ann", `{"paid":true}`)
	refused(422, "no email address", "users/dora", `{}`)
	refused(400, `tokens.dora: unknown field \"kind\"`, "users/dora", `{"tokens":{"dora":{"kind":"session"}}}`)
	refused(400, "want a user, such as", "users/dora", `{"mail":"dora@x.test"}`)
	refused(422, "a new one has an owner", "orgs/z", `{}`)
	refused(422, `\"dora\"`, "orgs/z", `{"owner":"dora"}`)
	refused(422, "bob doesn't own it", "orgs/x", `{"owner":"bob"}`)
	refused(422, "paid: it was made with true", "orgs/x", `{"paid":false}`)
	refused(422, `\"bob\" isn't in x`, "orgs/x", `{"members":{"ann":"admin"},"teams":{"new":{"members":["bob"]}}}`)
}

// TestDownloadsByRequest: runs of days add up, and land when the setting says.
func TestDownloadsByRequest(t *testing.T) {
	t.Parallel()
	f := serve(t, base().Publish("alice", pack("web", "1.0.0")), manual(t))
	ask := func(status int, method, path, body, says string) {
		t.Helper()
		if got := f.send(method, "/__control/"+path, "", body); got.status != status || !strings.Contains(got.raw, says) {
			t.Fatalf("%s %s %s: %d %s, want %d with %s", method, path, body, got.status, got.raw, status, says)
		}
	}
	for range 2 {
		ask(204, "POST", "downloads", `{"package":"web","from":"2026-01-01","days":[120,95],"versions":"1.0.0"}`, "")
	}
	ask(422, "POST", "downloads", `{"package":"web","from":"2025-12-31","days":[1],"versions":"1.0.0"}`, "published on 2026-01-01")
	ask(400, "POST", "downloads", `{"package":"web","from":"2026-01-01","days":[1],"version":"1.0.0"}`, "want a run of days, such as")
	ask(200, "GET", "consistency", "", `{"downloads_delay":0}`)
	ask(200, "PUT", "consistency", `{"downloads_delay":21600}`, `{"downloads_delay":21600}`)
	ask(422, "PUT", "consistency", `{"downloads_delay":-1}`, "must be 0 to")
	f.setClock("2026-01-02T05:59:59Z")
	f.counts("/downloads/point/last-day/web", http.StatusOK, point(0, "2025-12-31", "2025-12-31", "web"))
	f.setClock("2026-01-02T06:00:00Z")
	f.counts("/downloads/point/last-day/web", http.StatusOK, point(240, "2026-01-01", "2026-01-01", "web"))
}

// TestControlEndpoints: npm's twin lists its endpoints, and each takes one JSON value.
func TestControlEndpoints(t *testing.T) {
	t.Parallel()
	f := serve(t, story.New(newYear()), manual(t))
	controltest.Endpoints(t, func(method, path, body string) (int, string) {
		got := f.send(method, path, "", body)
		return got.status, got.raw
	}, "/__control/downloads", "/__control/users/{name}")
}
