package agreement

import (
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestMemoAnswersAsTheServerDoes: in one state, a read the memo answers has
// the status, body and Link header a twin without a memo gives, every time
// it is asked; and the memo never keeps what changes or spends.
func TestMemoAnswersAsTheServerDoes(t *testing.T) {
	t.Parallel()
	pool := newTwins(t, nil)
	memoised, _ := pool.borrow(t, 0)
	defer pool.giveBack(memoised, 0)
	fresh := newEnv(t)
	owner, erin := viewerNamed(world.Owner), viewerNamed(world.Erin)
	reads := []struct {
		v            world.Viewer
		method, path string
		body         string
	}{
		{owner, http.MethodGet, "/repos/acme/api", ""},
		{erin, http.MethodGet, "/repos/acme/ops", ""},
		{owner, http.MethodGet, "/orgs/acme/repos?per_page=1", ""},
		{viewerNamed(""), http.MethodGet, "/orgs/acme/members", ""},
		{owner, http.MethodPost, "/graphql", `{"query":"{ organization(login: \"acme\") { login repositories(first: 2) { totalCount } } }"}`},
	}
	mc, fc := memoised.client(t, "", 100), fresh.client(t, "", 100)
	for _, r := range reads {
		want := fc.send(r.method, r.path, r.v.Token, "", r.body)
		for range 2 {
			got := mc.send(r.method, r.path, r.v.Token, "", r.body)
			if got.status != want.status || got.raw != want.raw || got.header.Get("Link") != want.header.Get("Link") {
				t.Errorf("%s %s as %q: memoised %d %s (Link %q), fresh %d %s (Link %q)", r.method, r.path, r.v.Login,
					got.status, trim(got.raw), got.header.Get("Link"), want.status, trim(want.raw), want.header.Get("Link"))
			}
		}
	}
	// The state's memo is the base world's, shared by the package's tests
	// (baseMemo), so it holds these reads among others.
	memoised.memo.mu.Lock()
	for _, r := range reads {
		if _, ok := memoised.memo.seen[memoKey{method: r.method, path: r.path, token: r.v.Token, body: r.body}]; !ok {
			t.Errorf("the memo doesn't hold %s %s as %q", r.method, r.path, r.v.Login)
		}
	}
	memoised.memo.mu.Unlock()
	for _, c := range []struct {
		method, path, body string
		memoise, changes   bool
	}{
		{http.MethodGet, "/repos/acme/api", "", true, false},
		{http.MethodPost, "/graphql", `{"query":"{ viewer { login } }"}`, true, false},
		{http.MethodPost, "/graphql", `{"query":" mutation { addComment }"}`, false, true},
		{http.MethodPost, "/graphql", `{"query":"{ rateLimit { used } }"}`, false, false},
		{http.MethodGet, "/rate_limit", "", false, false},
		{http.MethodGet, "/__control/status", "", false, false},
		{http.MethodPost, "/__control/actions/job", "{}", false, true},
		{http.MethodPost, "/__control/clock", "{}", false, true},
		{http.MethodPatch, "/repos/acme/api", "{}", false, true},
	} {
		if got := memoisable(c.method, c.path, c.body); got != c.memoise {
			t.Errorf("%s %s %s: memoisable %v, want %v", c.method, c.path, c.body, got, c.memoise)
		}
		if got := changesState(c.method, c.path, c.body); got != c.changes {
			t.Errorf("%s %s %s: changes the state %v, want %v", c.method, c.path, c.body, got, c.changes)
		}
	}
}
