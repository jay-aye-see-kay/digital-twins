package rest

import (
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Captured 2026-12-01 (the scopes capture): a user's token gets its scopes,
// sorted and comma-joined, and the scopes the operation accepts, which for a
// few operations differ on a 404; the client ID when the token has one.
// Anonymous callers, bots, 304s and redirects get none of them.
func TestOAuthScopeHeaders(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("alice", orgdomain.TokenIssued{Token: "alice-gh", Login: "alice", Scopes: []string{"repo", "read:org", "gist"}, OAuthClientID: "178c6fc778ccc68e1d6a"}))

	type want struct {
		status                   int
		scopes, accepted, client string
	}
	none := "<none>"
	for _, tc := range []struct {
		viewer, path string
		want         want
	}{
		{"alice", "/user", want{200, "gist, read:org, repo, user", "", none}},
		{"alice", "/repos/acme/api", want{200, "gist, read:org, repo, user", "repo", none}},
		{"alice", "/repos/acme/nope", want{404, "gist, read:org, repo, user", "repo", none}},
		{"alice", "/orgs/acme", want{200, "gist, read:org, repo, user", "admin:org, read:org, repo, user, write:org", none}},
		// users/get-by-username accepts nothing, but its 404 accepts repo.
		{"alice", "/users/bob", want{200, "gist, read:org, repo, user", "", none}},
		{"alice", "/users/nobody-at-all", want{404, "gist, read:org, repo, user", "repo", none}},
		// pulls/list-files has no 404 captured: the twin doesn't invent one.
		{"alice", "/repos/acme/api/pulls/999/files", want{404, "gist, read:org, repo, user", none, none}},
		{"token:alice-gh", "/user", want{200, "gist, read:org, repo", "", "178c6fc778ccc68e1d6a"}},
		{"", "/repos/acme/api", want{200, none, none, none}},
		{world.AppBot, "/repos/acme/api", want{200, none, none, none}},
	} {
		r := f.get(tc.viewer, tc.path)
		got := want{r.Status, header(r, "X-OAuth-Scopes"), header(r, "X-Accepted-OAuth-Scopes"), header(r, "X-OAuth-Client-Id")}
		if got != tc.want {
			t.Errorf("%s GET %s: %+v, want %+v", tc.viewer, tc.path, got, tc.want)
		}
	}

	// A 304 has none (captured, but for pull requests' doubled client ID:
	// a declared divergence).
	first := f.get("alice", "/repos/acme/api")
	again := f.get("alice", "/repos/acme/api", "If-None-Match", first.Header.Get("ETag"))
	if again.Status != http.StatusNotModified || header(again, "X-OAuth-Scopes") != none || header(again, "X-Accepted-OAuth-Scopes") != none {
		t.Errorf("304: %d %v", again.Status, again.Header)
	}
}

func header(r reply, name string) string {
	if v, ok := r.Header[http.CanonicalHeaderKey(name)]; ok {
		return v[0]
	}
	return "<none>"
}
