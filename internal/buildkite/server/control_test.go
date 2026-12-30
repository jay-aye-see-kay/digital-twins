package server_test

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// TestControlPlane tells a story through /__control alone, on a step clock.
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

	signUp := eventlog.By("a@x", orgdomain.UserCreated{Email: "a@x", Name: "A"})
	if _, n, err := f.twin.Do(signUp, eventlog.By("b@x", orgdomain.OrganizationCreated{Slug: "x", Name: "X"})); n != 1 || !errors.Is(err, eventlog.ErrReference) || !strings.Contains(err.Error(), `the actor "b@x" is no user`) {
		t.Fatalf("by nobody: %d, %v", n, err)
	}
	want(200, `"seq":0`, "GET", "/__control/status", "")
	do := func(d eventlog.Draft) {
		t.Helper()
		if _, _, err := f.twin.Do(d); err != nil {
			t.Fatal(err)
		}
	}
	do(signUp)
	do(eventlog.By("a@x", orgdomain.OrganizationCreated{Slug: "x", Name: "X"}))
	do(eventlog.By("a@x", orgdomain.APITokenIssued{Token: "t", User: "a@x", Organization: "x", Description: "T", Scopes: []string{}}))
	want(200, `"seq":3,"clock":{"now":"2026-01-01T00:00:03Z","running":false,"step_seconds":1},"next_due":null,"webhooks_waiting":0,"refused_follow_ups":0}`, "GET", "/__control/status", "")

	f.ask("access-token/get-current-token", "/v2/access-token", "t", http.StatusOK)
	do(eventlog.Draft{Actor: "a@x", At: time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC), Payload: orgdomain.APITokenRevoked{Token: "t"}})
	want(200, `"now":"2026-01-01T01:00:00Z"`, "GET", "/__control/clock", "")
	f.ask("access-token/get-current-token", "/v2/access-token", "t", http.StatusUnauthorized)

	want(409, "", "POST", "/__control/clock", `{"set":"2025-01-01T00:00:00Z"}`)
	want(404, "no such control endpoint", "GET", "/__control/faults", "")
	want(413, "", "POST", "/__control/runners", `"`+strings.Repeat("x", control.MaxBody))
}

// arranged is a twin with nobody in it, and what asks its control plane.
func arranged(t *testing.T) (f *fixture, put func(path, body string) string, refused func(status int, says, path, body string)) {
	t.Helper()
	clk, err := clock.NewStep(newYear(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	f = serve(t, story.New(newYear()), clk)
	put = func(path, body string) string {
		t.Helper()
		got := f.send(http.MethodPut, "/__control/"+path, "", body)
		if got.status/100 != 2 {
			t.Fatalf("PUT %s %s: %d %s", path, body, got.status, got.raw)
		}
		return got.raw
	}
	refused = func(status int, says, path, body string) {
		t.Helper()
		before := f.seq()
		got := f.send(http.MethodPut, "/__control/"+path, "", body)
		if got.status != status || !strings.Contains(got.raw, says) || f.seq() != before {
			t.Errorf("PUT %s %s: %d %s, want %d with %s, and nothing written", path, body, got.status, got.raw, status, says)
		}
		controltest.Plain(t, got.raw)
	}
	return f, put, refused
}

const (
	reads  = `"organization":"x","description":"Reads","scopes":["read_user","read_agents"]`
	theOrg = `{"owner":"a@x","name":"X","members":{"b@x":"admin"}}`
)

// TestUsersAndOrganizationsByRequest: each is made or changed, by what is given alone, and all
// of it or none.
func TestUsersAndOrganizationsByRequest(t *testing.T) {
	t.Parallel()
	f, put, refused := arranged(t)
	put("users/a@x", `{"name":"A"}`)
	put("users/b@x", `{"name":"B"}`)
	made := put("orgs/x", theOrg)
	const tokens = `{"name":"A","tokens":{"t":{` + reads + `},"ends":{` + reads + `,"expires_at":"2026-02-01T00:00:00Z"}}}`
	user := put("users/a@x", tokens)
	before := f.seq()
	if again := put("users/A@x", tokens); again != user || put("orgs/x", theOrg) != made || f.seq() != before {
		t.Errorf("the same again: %s of %s, and %d writes", again, user, f.seq()-before)
	}
	me := f.ask("user/get-current-user", "/v2/user", "t", http.StatusOK).object(t)
	if me["name"] != "A" || user != `{"id":"`+me["id"].(string)+`"}` { //nolint:forcetypeassert // a UUID
		t.Errorf("%s is %v", user, me)
	}
	refused(422, "name: it was made with A", "users/a@x", `{"name":"Z"}`)
	refused(422, "a user has a name", "users/c@x", `{}`)
	refused(422, "organization", "users/c@x", `{"name":"C","tokens":{"c":{"organization":"y","description":"C","scopes":[]}}}`)
	refused(400, "want a user, such as", "users/c@x", `{"email":"c@x"}`)

	refused(422, "a new one has an owner", "orgs/y", `{"name":"Y"}`)
	refused(422, `\"c@x\"`, "orgs/y", `{"owner":"c@x","name":"Y"}`)
	refused(422, `\"c@x\"`, "orgs/x", `{"owner":"c@x"}`)
	refused(422, "name: it was made with X", "orgs/x", `{"name":"Z"}`)
	refused(422, "who isn't an administrator", "orgs/x", `{"members":{"a@x":"member"}}`)
	refused(422, "members.b@x: the twin has nobody leave", "orgs/x", `{"members":{"b@x":null}}`)
	refused(422, "maximum_build_lifetime is 1 to", "orgs/x", `{"maximum_build_lifetime":0}`)
	put("orgs/x", `{"default_command_step_timeout":5,"maximum_build_lifetime":60,"rate_limits":{"rest_user":7}}`)
	limits := f.send(http.MethodGet, "/v2/user", "Bearer ends", "").header
	if got := limits.Get("Ratelimit-User-Limit"); got != "7" {
		t.Errorf("a user may ask %q times a minute: %v", got, limits)
	}
}

// TestTokensByRequest: a token is what a PUT last said of it, whether it was revoked or not, and
// only its holder's to change.
func TestTokensByRequest(t *testing.T) {
	t.Parallel()
	f, put, refused := arranged(t)
	put("users/a@x", `{"name":"A"}`)
	put("users/b@x", `{"name":"B"}`)
	put("orgs/x", theOrg)
	put("users/a@x", `{"tokens":{"t":{`+reads+`}}}`)
	refused(422, `tokens.t: not allowed: it is the token of a@x`, "users/b@x", `{"tokens":{"t":null}}`)
	refused(422, "it is the token of a@x", "users/b@x", `{"tokens":{"t":{`+reads+`}}}`)
	uuid := func() any {
		return f.ask("access-token/get-current-token", "/v2/access-token", "t", http.StatusOK).object(t)["uuid"]
	}
	was := uuid()
	put("users/a@x", `{"tokens":{"t":{"scopes":["read_user","read_builds"]}}}`)
	if token := f.ask("access-token/get-current-token", "/v2/access-token", "t", http.StatusOK).object(t); token["uuid"] != was || token["description"] != "Reads" || fmt.Sprint(token["scopes"]) != "[read_user read_builds]" {
		t.Errorf("changed, the token of %v is %v", was, token)
	}
	put("users/a@x", `{"tokens":{"t":null,"never":null}}`)
	f.ask("user/get-current-user", "/v2/user", "t", http.StatusUnauthorized)
	put("users/b@x", `{"tokens":{"t":{`+reads+`}}}`) // which is nobody's by now
	if me := f.ask("user/get-current-user", "/v2/user", "t", http.StatusOK).object(t); me["name"] != "B" {
		t.Errorf("a token that is over, given to another: %v", me)
	}
	put("users/b@x", `{"tokens":{"t":null}}`)
	put("users/a@x", `{"tokens":{"t":{`+reads+`}}}`)
}

// TestAgentsByRequest: one connects as its organisation's first administrator starts it, goes,
// and leaves its name to another.
func TestAgentsByRequest(t *testing.T) {
	t.Parallel()
	f, put, refused := arranged(t)
	put("users/a@x", `{"name":"A"}`)
	const clusters = `{"owner":"a@x","name":"X","clusters":{"C":{"default_queue":"deploy"}}}`
	put("orgs/x", clusters)
	before := f.seq()
	if put("orgs/x", clusters); f.seq() != before {
		t.Error("a cluster that is there was made again")
	}
	refused(422, "clusters.D: ", "orgs/x", `{"clusters":{"D":{}}}`)
	if put("orgs/x", `{"clusters":{"C":{}}}`); f.seq() != before {
		t.Error("nothing is said of a cluster, and it changed")
	}
	put("orgs/x", `{"clusters":{"C":{"default_queue":"other"}}}`)
	put("users/a@x", `{"tokens":{"t":{`+strings.Replace(reads, "read_user", "read_clusters", 1)+`}}}`)
	if c := f.ask("clusters/list-clusters", "/v2/organizations/x/clusters", "t", http.StatusOK).list(t)[0]; c["name"] != "C" || c["default_queue_id"] == nil {
		t.Errorf("the cluster: %v", c)
	}

	const one = `{"cluster":"C","tags":["queue=deploy","os=linux"],"priority":3,"hostname":"h","version":"3.100.0","os":"linux","arch":"amd64"}`
	first := put("orgs/x/agents/ci-1", one)
	if again := put("orgs/x/agents/ci-1", one); again != first {
		t.Errorf("connected as %s, and put again as %s", first, again)
	}
	list := func(want int) []map[string]any {
		t.Helper()
		all := f.ask("agents/list-agents", "/v2/organizations/x/agents", "t", http.StatusOK).list(t)
		if len(all) != want {
			t.Fatalf("%d agents, want %d", len(all), want)
		}
		return all
	}
	a := list(1)[0]
	wantFields(t, a, map[string]any{"name": "ci-1", "connection_state": "connected", "priority": 3.0, "queue": "deploy", "hostname": "h"})
	if creator, _ := a["creator"].(map[string]any); creator["name"] != "A" || first != `{"id":"`+a["id"].(string)+`"}` { //nolint:forcetypeassert // a UUID
		t.Errorf("%s is %v", first, a)
	}
	refused(422, "is connected", "orgs/x/agents/ci-1", `{"cluster":"C","tags":["queue=deploy"]}`)
	refused(422, "nothing else changed", "orgs/x/agents/ci-1", `{"connection_state":"lost","cluster":"C"}`)
	refused(422, "connected, disconnected or lost", "orgs/x/agents/ci-1", `{"connection_state":"stopped"}`)
	put("orgs/x/agents/ci-1", `{"connection_state":"disconnected"}`)
	list(0)
	refused(404, "no agent", "orgs/x/agents/ci-1", `{"connection_state":"disconnected"}`)
	if next := put("orgs/x/agents/ci-1", one); next == first {
		t.Error("it is the agent that went")
	}
	put("orgs/x/agents/ci-1", `{"connection_state":"lost"}`)
	list(0)
	refused(404, "organization", "orgs/y/agents/ci-1", `{"cluster":"C"}`)
}

// TestControlEndpoints: Buildkite's twin lists its endpoints, and each takes one JSON value.
func TestControlEndpoints(t *testing.T) {
	t.Parallel()
	f, _, _ := arranged(t)
	controltest.Endpoints(t, func(method, path, body string) (int, string) {
		got := f.send(method, path, "", body)
		return got.status, got.raw
	}, "/__control/runners", "/__control/orgs/{slug}/agents/{agent}")
}
