package rest

import (
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Review requests asked and taken back over REST (milestone 4:
// pulls/request-reviewers and pulls/remove-requested-reviewers), in the base
// world: acme/api#7 is alice's, open, with nobody asked; #3 had bob asked,
// until his review ended the request.

const reviewers7 = "/repos/acme/api/pulls/7/requested_reviewers"

// requestedSlugs are the slugs of a pull request body's requested_teams, or
// of a requested_reviewers list's teams.
func requestedSlugs(t *testing.T, teams any) []string {
	t.Helper()
	list, ok := teams.([]any)
	if !ok {
		t.Fatalf("not a list: %v", teams)
	}
	out := make([]string, len(list))
	for i, u := range list {
		m, ok := u.(map[string]any)
		if !ok {
			t.Fatalf("not a team: %v", u)
		}
		out[i] = str(t, m, "slug")
	}
	return out
}

// requestedLogins are the logins of a pull request body's
// requested_reviewers, or of a requested_reviewers list's users.
func requestedLogins(t *testing.T, users any) []string {
	t.Helper()
	list, ok := users.([]any)
	if !ok {
		t.Fatalf("not a list: %v", users)
	}
	out := make([]string, len(list))
	for i, u := range list {
		m, ok := u.(map[string]any)
		if !ok {
			t.Fatalf("not a user: %v", u)
		}
		out[i] = str(t, m, "login")
	}
	return out
}

// TestPullRequestReviewers: asking users and teams to review is the
// domain's pr_review_requested, one per user in the order sent and then one
// per team, each once and in the user's or team's own case, answered 201
// with the pull request as pulls/list shows it and its URL in Location;
// taking one back is pr_review_request_removed, answered 200.
// requested_reviewers and requested_teams on the pull request and the list
// agree after each.
func TestPullRequestReviewers(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Alice, reviewers7, `{"reviewers":["BOB","mia","bob"],"team_reviewers":["Platform","engineering","platform"]}`)
	},
		twintest.Want{Actor: world.Alice, Payload: prdomain.PRReviewRequested{Repo: "acme/api", Number: 7, Reviewer: "bob"}},
		twintest.Want{Actor: world.Alice, Payload: prdomain.PRReviewRequested{Repo: "acme/api", Number: 7, Reviewer: "mia"}},
		twintest.Want{Actor: world.Alice, Payload: prdomain.PRReviewRequested{Repo: "acme/api", Number: 7, Team: world.TeamPlatform}},
		twintest.Want{Actor: world.Alice, Payload: prdomain.PRReviewRequested{Repo: "acme/api", Number: 7, Team: world.TeamEng}})
	wantStatus(t, r, http.StatusCreated, "")
	got := r.object(t)
	if want := []string{"bob", "mia"}; !slices.Equal(requestedLogins(t, got["requested_reviewers"]), want) || jsonNumber(got["number"]) != "7" {
		t.Errorf("the 201: %s", r.Raw)
	}
	if want := []string{world.TeamPlatform, world.TeamEng}; !slices.Equal(requestedSlugs(t, got["requested_teams"]), want) {
		t.Errorf("the 201's teams: %v", got["requested_teams"])
	}
	// A team as a list shows it (captured: graphql-shape 009), its parent
	// included.
	platform, _ := got["requested_teams"].([]any)[0].(map[string]any)
	if parent, _ := platform["parent"].(map[string]any); platform["permission"] != "pull" || parent["slug"] != world.TeamEng || platform["privacy"] != "closed" {
		t.Errorf("the requested platform team: %v", platform)
	}
	if loc := r.Header.Get("Location"); loc != str(t, got, "url") || !strings.HasSuffix(loc, "/repos/acme/api/pulls/7") {
		t.Errorf("Location %q, url %v", loc, got["url"])
	}
	list := f.get(world.Alice, "/repos/acme/api/pulls?per_page=100")
	var items []map[string]any
	if err := json.Unmarshal([]byte(list.Raw), &items); err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(items, func(m map[string]any) bool { return jsonNumber(m["number"]) == "7" })
	if at < 0 || !slices.Equal(slices.Sorted(maps.Keys(items[at])), slices.Sorted(maps.Keys(got))) {
		t.Errorf("the 201's keys aren't pulls/list's")
	}
	if l := f.get(world.Alice, reviewers7).object(t); !slices.Equal(requestedLogins(t, l["users"]), []string{"bob", "mia"}) ||
		!slices.Equal(requestedSlugs(t, l["teams"]), []string{world.TeamPlatform, world.TeamEng}) {
		t.Errorf("the list after the request: %v", l)
	}
	// A team is listed to those who may see it: frank, an outsider reading
	// the public repository, sees the users only (believed).
	if l := f.get(world.Frank, reviewers7).object(t); len(requestedSlugs(t, l["teams"])) != 0 || len(requestedLogins(t, l["users"])) != 2 {
		t.Errorf("the list to an outsider: %v", l)
	}

	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodDelete, world.Alice, reviewers7, `{"reviewers":["Bob"],"team_reviewers":["PLATFORM"]}`)
	},
		twintest.Want{Actor: world.Alice, Payload: prdomain.PRReviewRequestRemoved{Repo: "acme/api", Number: 7, Reviewer: "bob"}},
		twintest.Want{Actor: world.Alice, Payload: prdomain.PRReviewRequestRemoved{Repo: "acme/api", Number: 7, Team: world.TeamPlatform}})
	wantStatus(t, r, http.StatusOK, "")
	if got := r.object(t); !slices.Equal(requestedLogins(t, got["requested_reviewers"]), []string{"mia"}) ||
		!slices.Equal(requestedSlugs(t, got["requested_teams"]), []string{world.TeamEng}) || r.Header.Get("Location") != "" {
		t.Errorf("the 200: %s (Location %q)", r.Raw, r.Header.Get("Location"))
	}
	if l := f.get(world.Alice, reviewers7).object(t); !slices.Equal(requestedLogins(t, l["users"]), []string{"mia"}) ||
		!slices.Equal(requestedSlugs(t, l["teams"]), []string{world.TeamEng}) {
		t.Errorf("the list after the removal: %v", l)
	}
	f.refused(t, http.MethodPost, world.Alice, reviewers7, `{"team_reviewers":["engineering"]}`, http.StatusNotImplemented)
}

// TestPullRequestReviewersRefusals: what GitHub answers that the captures
// show (401, 404, the decoder's 422) is answered so; every refusal no
// capture shows is not implemented, naming it; none appends.
func TestPullRequestReviewersRefusals(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	bob := `{"reviewers":["bob"]}`
	f.refused(t, http.MethodPost, "", reviewers7, bob, http.StatusUnauthorized)
	f.refused(t, http.MethodPost, world.Alice, "/repos/acme/api/pulls/999/requested_reviewers", bob, http.StatusNotFound)
	f.refused(t, http.MethodDelete, world.Alice, "/repos/acme/nothing/pulls/1/requested_reviewers", bob, http.StatusNotFound)
	// reviewers is required on the removal: the decoder's 422, as for
	// every write's required field.
	r := f.refused(t, http.MethodDelete, world.Alice, reviewers7, `{"team_reviewers":["engineering"]}`, http.StatusUnprocessableEntity)
	if msg := str(t, r.object(t), "message"); !strings.Contains(msg, `"reviewers" wasn't supplied.`) {
		t.Errorf("no reviewers: %q", msg)
	}
	for _, c := range []struct{ method, login, path, body, says string }{
		{http.MethodPost, world.Alice, reviewers7, `{"reviewers":[],"team_reviewers":[]}`, "naming no reviewer"},
		// security is secret, and alice isn't in it; nobody is no team.
		{http.MethodPost, world.Alice, reviewers7, `{"reviewers":["bob"],"team_reviewers":["security"]}`, "can't see"},
		{http.MethodPost, world.Alice, reviewers7, `{"team_reviewers":["nobody"]}`, "can't see"},
		// owen sees security, which has no grant on acme/api.
		{http.MethodPost, world.Owner, reviewers7, `{"team_reviewers":["security"]}`, "without access"},
		{http.MethodPost, world.Alice, reviewers7, `{}`, "naming no reviewer"},
		{http.MethodPost, world.Alice, reviewers7, `{"reviewers":[]}`, "naming no reviewer"},
		{http.MethodPost, world.Alice, reviewers7, `{"reviewers":["nobody-at-all"]}`, "isn't a user"},
		{http.MethodPost, world.Alice, reviewers7, `{"reviewers":["bob","alice"]}`, "author"},
		{http.MethodPost, world.Dana, reviewers7, bob, "without write"},
		{http.MethodDelete, world.Alice, reviewers7, bob, "isn't there"},
		{http.MethodDelete, world.Alice, reviewers7, `{"reviewers":[]}`, "naming no reviewer"},
		{http.MethodDelete, world.Alice, "/repos/acme/api/pulls/3/requested_reviewers", `{"reviewers":["bob"],"team_reviewers":["engineering"]}`, "isn't there"},
		{http.MethodDelete, world.Dana, "/repos/acme/api/pulls/3/requested_reviewers", bob, "without write"},
	} {
		r := f.refused(t, c.method, c.login, c.path, c.body, http.StatusNotImplemented)
		if msg := str(t, r.object(t), "message"); !strings.Contains(msg, c.says) {
			t.Errorf("%s %s %s: %q, want it to say %q", c.method, c.login, c.body, msg, c.says)
		}
	}
	// Asking again: the base world has no standing request (each reviewer
	// asked reviewed, which ended the request), so ask bob first.
	asked := newBase(t)
	wantStatus(t, asked.send(http.MethodPost, world.Alice, reviewers7, bob), http.StatusCreated, "")
	r = asked.refused(t, http.MethodPost, world.Alice, reviewers7, bob, http.StatusNotImplemented)
	if msg := str(t, r.object(t), "message"); !strings.Contains(msg, "already asked") {
		t.Errorf("asking bob twice: %q", msg)
	}
}

// TestPullRequestReviewersSpec: the two operations as GitHub's pinned
// description (openapi.json, trimmed) documents them: their bodies'
// properties, the removal's required reviewers (the request's "reviewers or
// team_reviewers" is the handler's, as gen drops that anyOf), and their
// responses.
func TestPullRequestReviewersSpec(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]struct {
			OperationID string `json:"operationId"`
			RequestBody struct {
				Content map[string]struct {
					Schema struct {
						Properties map[string]json.RawMessage `json:"properties"`
						Required   []string                   `json:"required"`
					} `json:"schema"`
				} `json:"content"`
			} `json:"requestBody"`
			Responses map[string]json.RawMessage `json:"responses"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	item := doc.Paths["/repos/{owner}/{repo}/pulls/{pull_number}/requested_reviewers"]
	for _, c := range []struct {
		method, id string
		required   []string
		responses  []string
	}{
		{"post", "pulls/request-reviewers", nil, []string{"201", "403", "422", "503"}},
		{"delete", "pulls/remove-requested-reviewers", []string{"reviewers"}, []string{"200", "422"}},
	} {
		op := item[c.method]
		if op.OperationID != c.id {
			t.Fatalf("%s is %q", c.method, op.OperationID)
		}
		schema := op.RequestBody.Content["application/json"].Schema
		if got := slices.Sorted(maps.Keys(schema.Properties)); !slices.Equal(got, []string{"reviewers", "team_reviewers"}) {
			t.Errorf("%s: the body's properties: %v", c.id, got)
		}
		if !slices.Equal(schema.Required, c.required) {
			t.Errorf("%s: the body's required properties: %v", c.id, schema.Required)
		}
		if got := slices.Sorted(maps.Keys(op.Responses)); !slices.Equal(got, c.responses) {
			t.Errorf("%s: the documented responses: %v", c.id, got)
		}
	}
}

// TestPullRequestReviewersContract: the 201 and 200 as real GitHub sent them
// (captured: pr-bumps 101, alpha asking bravo to review sandbox-a#1, and 109,
// taking it back), in both API versions: the keys, X-Accepted-OAuth-Scopes,
// and Location on the 201 only.
func TestPullRequestReviewersContract(t *testing.T) {
	t.Parallel()
	asked := readCapture(t, "../../../captures/20261129T034738Z-pr-bumps/101-alpha-POST-repos-ghtwin-lab-sandbox-a-pulls-1-requested-revi.json")
	removed := readCapture(t, "../../../captures/20261129T034738Z-pr-bumps/109-alpha-DELETE-repos-ghtwin-lab-sandbox-a-pulls-1-requested-re.json")
	if asked.Response.Status != http.StatusCreated || removed.Response.Status != http.StatusOK {
		t.Fatalf("the captures are %d and %d", asked.Response.Status, removed.Response.Status)
	}
	captured := slices.Sorted(maps.Keys(asked.Response.Body))
	if keys := slices.Sorted(maps.Keys(removed.Response.Body)); !slices.Equal(keys, captured) {
		t.Fatalf("the captures' keys differ: %v, %v", captured, keys)
	}
	loc, hasLoc := asked.header("Location")
	if _, removedLoc := removed.header("Location"); !hasLoc || removedLoc || asked.Response.Body["url"] != loc {
		t.Fatalf("the captured Location: %q on the 201 (url %v), sent on the 200 %t", loc, asked.Response.Body["url"], removedLoc)
	}
	scopes, sent := asked.header("X-Accepted-OAuth-Scopes")
	if s, ok := removed.header("X-Accepted-OAuth-Scopes"); !sent || scopes != "" || !ok || s != "" {
		t.Fatalf("the captured X-Accepted-OAuth-Scopes: %q and %q", scopes, s)
	}
	if got := requestedLogins(t, asked.Response.Body["requested_reviewers"]); !slices.Equal(got, []string{"ghtwin-bravo"}) {
		t.Fatalf("the captured request: %v", got)
	}

	f := newBase(t)
	for _, version := range []string{string(Version20221128), string(Version20260310)} {
		for _, c := range []struct {
			method string
			status int
		}{{http.MethodPost, http.StatusCreated}, {http.MethodDelete, http.StatusOK}} {
			r := f.send(c.method, world.Alice, reviewers7, `{"reviewers":["bob"]}`, "X-GitHub-Api-Version", version)
			wantStatus(t, r, c.status, "")
			served := slices.Sorted(maps.Keys(r.object(t)))
			var omitted []string
			if v := r.Header.Get("X-Twin-Omitted-Fields"); v != "" {
				omitted = strings.Split(v, ",")
			}
			if extra := diff(served, captured); len(extra) > 0 {
				t.Errorf("%s %s: served keys the capture lacks: %v", version, c.method, extra)
			}
			if missing := diff(captured, append(slices.Clone(served), omitted...)); version == string(Version20221128) && len(missing) > 0 {
				t.Errorf("%s %s: captured keys neither served nor omitted: %v", version, c.method, missing)
			}
			if got, ok := r.Header["X-Accepted-Oauth-Scopes"]; !ok || len(got) != 1 || got[0] != scopes {
				t.Errorf("%s %s: X-Accepted-OAuth-Scopes %q (sent %t), captured %q", version, c.method, got, ok, scopes)
			}
			if hasLoc := r.Header.Get("Location") != ""; hasLoc != (c.method == http.MethodPost) {
				t.Errorf("%s %s: Location %q", version, c.method, r.Header.Get("Location"))
			}
		}
	}
}
