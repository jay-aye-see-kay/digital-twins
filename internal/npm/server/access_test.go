package server_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
)

func TestWhoIsAsking(t *testing.T) {
	t.Parallel()
	f := at(t)
	for _, c := range []struct{ authorization, name string }{
		{"Bearer alice-session", "alice"}, {"Bearer alice-reads", "alice"}, {"Bearer bob-ci", "bob"}, {"bearer bob-ci", "bob"},
	} {
		f.want(c.authorization, f.send(http.MethodGet, whoami, c.authorization, ""), http.StatusOK, user(c.name))
	}
	for _, authorization := range []string{
		"", "alice-session", "Bearer", "Bearer ", "Bearer nobodys", "Bearer Alice-Session", "Bearer  alice-session", "Token alice-session",
		"Bearer bob-gone", "Bearer ${NPM_TOKEN}", "Bearer alice-session alice-reads", "Bearer '", "Digest a=b",
	} {
		got := f.send(http.MethodGet, whoami, authorization, "")
		f.want(authorization, got, http.StatusUnauthorized, unauthorized)
		if got.header["Www-Authenticate"] != nil {
			t.Errorf("%q: %v", authorization, got.header)
		}
	}
	got := f.send(http.MethodGet, whoami, "Basic YWxpY2U6cHc=", "")
	if got.status != http.StatusNotImplemented || !strings.Contains(got.raw, "not implemented: whoami (GET /-/whoami): a username and password") || !strings.Contains(got.raw, `"operation":"whoami"`) {
		t.Errorf("a password: %d %s", got.status, got.raw)
	}
}

// TestATokenThatNpmMakes: real ones are taken, whole. None may be written in this file
// (docs/npm.md, "Tokens").
func TestATokenThatNpmMakes(t *testing.T) {
	t.Parallel()
	made := "npm_" + strings.Repeat("aB3", 12)
	f := serve(t, base().Session("bob", made), manual(t))
	f.want("whole", f.send(http.MethodGet, whoami, "Bearer "+made, ""), http.StatusOK, user("bob"))
	f.want("cut", f.send(http.MethodGet, whoami, "Bearer "+made[:39], ""), http.StatusUnauthorized, unauthorized)
}

// TestATokenEnds: the second it says, or the one npm's would if it doesn't.
func TestATokenEnds(t *testing.T) {
	t.Parallel()
	ends := newYear().AddDate(0, 0, 2)
	w := base().At(newYear().Add(time.Minute)).Step(0).
		Do("bob", orgdomain.TokenIssued{Token: "said", User: "bob", Kind: orgdomain.Session, ExpiresAt: &ends}).
		Granular("bob", "writes", orgdomain.ReadWrite, "@acme").
		Granular("bob", "reads", orgdomain.ReadOnly, "@acme")
	f := serve(t, w, manual(t))
	for _, c := range []struct {
		token string
		ends  time.Time
	}{
		{"said", ends},
		{"writes", newYear().AddDate(0, 0, 7).Add(time.Minute)},
		{"reads", newYear().AddDate(0, 0, 30).Add(time.Minute)},
	} {
		for _, moment := range []struct {
			at     time.Time
			status int
			raw    string
		}{{c.ends.Add(-time.Second), http.StatusOK, user("bob")}, {c.ends, http.StatusUnauthorized, unauthorized}} {
			if _, _, err := f.twin.SetClock(moment.at); err != nil {
				t.Fatal(err)
			}
			f.want(c.token+" at "+moment.at.String(), f.send(http.MethodGet, whoami, "Bearer "+c.token, ""), moment.status, moment.raw)
		}
	}
	f.want("a session that doesn't say", f.send(http.MethodGet, whoami, "Bearer alice-session", ""), http.StatusOK, user("alice"))
}

// TestATokenIsForItsAddresses: npm's client tells this 401 by its challenge.
func TestATokenIsForItsAddresses(t *testing.T) {
	t.Parallel()
	near := func(token string, ranges ...string) orgdomain.TokenIssued {
		return orgdomain.TokenIssued{Token: token, User: "bob", Kind: orgdomain.Granular, Name: "near", Scopes: []string{"@acme"}, CIDR: ranges}
	}
	f := serve(t, base().Do("bob", near("one", "10.0.0.0/8", "127.0.0.1/32")).Do("bob", near("other", "10.0.0.0/8")), manual(t))
	ask := func(address, token string) answer {
		return f.via(from(t, address), http.MethodGet, f.url+whoami, "Bearer "+token, "")
	}
	f.want("from its address", ask("127.0.0.1", "one"), http.StatusOK, user("bob"))
	f.want("a token of anywhere", ask("127.0.0.1", "bob-ci"), http.StatusOK, user("bob"))
	got := ask("127.0.0.1", "other")
	f.want("from another", got, http.StatusUnauthorized, unauthorized)
	if challenge := got.header.Get("WWW-Authenticate"); challenge != "ipaddress" {
		t.Errorf("the challenge is %q", challenge)
	}
	got = f.via(from(t, "127.0.0.1"), http.MethodPut, f.url+"/web", "Bearer other", "{}")
	f.want("a publish from another", got, http.StatusUnauthorized, unauthorized)
	if got.header.Get("WWW-Authenticate") != "ipaddress" {
		t.Errorf("a publish from another: %v", got.header)
	}
	if _, _, err := f.twin.AdvanceClock(31 * 24 * time.Hour); err != nil {
		t.Fatal(err)
	}
	got = ask("127.0.0.1", "other")
	f.want("from another, once it has ended", got, http.StatusUnauthorized, unauthorized)
	if got.header["Www-Authenticate"] != nil {
		t.Errorf("a token that has ended is refused for its address: %v", got.header)
	}
}

// TestRefusalsAndTheirOrder: what a path says, then who is asking, then what the twin
// doesn't have.
func TestRefusalsAndTheirOrder(t *testing.T) {
	t.Parallel()
	f := at(t)
	const both, notExact = `{"error":"Unauthorized","message":"Unauthorized"}`, `{"error":"version must be an exact semver version","message":"version must be an exact semver version"}`
	for _, c := range []struct {
		method, path     string
		nobody, stranger string
		status           int
	}{
		{"POST", "/-/package/web/access", noBearer, unauthorized, 401},
		{"GET", "/-/org/acme/user", noBearer, unauthorized, 401},
		{"GET", "/-/org/none/team", noBearer, unauthorized, 401},
		{"DELETE", "/-/team/acme/web/user", noBearer, unauthorized, 401},
		{"POST", "/-/npm/v1/tokens", unauthorized, unauthorized, 401},
		{"GET", "/-/npm/v1/tokens", "", "", 401},
		{"GET", "/-/npm/v1/user", "", "", 401},
		{"GET", "/-/user/org.couchdb.user:alice", `{"ok":false}`, `{"ok":false}`, 401},
		{"POST", "/-/stage/package/web", both, both, 401},
		{"GET", "/-/package/web/trust", `{"message":"Bearer token authorization is required"}`, `{"message":"Unauthorized"}`, 401},
		{"GET", "/-/package/web/version/1.0.0/status", both, both, 401},
		{"GET", "/-/package/web/version/latest/status", notExact, notExact, 400},
	} {
		what := c.method + " " + c.path
		f.want(what, f.send(c.method, c.path, "", ""), c.status, c.nobody)
		revoked := f.send(c.method, c.path, "Bearer bob-gone", "")
		f.want(what+", revoked", revoked, c.status, c.stranger)
		if revoked.header["Npm-Notice"] != nil {
			t.Errorf("%s, revoked: a 401 has a notice, %v", what, revoked.header)
		}
		if got := f.send(c.method, c.path, "Bearer alice-session", ""); c.status == 401 && (got.status != http.StatusNotImplemented || !strings.Contains(got.raw, "not implemented: ")) {
			t.Errorf("%s by alice: %d %s", what, got.status, got.raw)
		}
	}
	f.want("a bearer of nothing", f.send(http.MethodGet, "/-/org/acme/user", "Bearer", ""), http.StatusUnauthorized, noBearer)
	// A publish with a bad token is told of no such package, which npm's client words as
	// "could not be found or you do not have permission".
	for _, path := range []string{"/@acme%2fweb", "/web"} {
		f.want("a publish by nobody", f.send(http.MethodPut, path, "", "{}"), http.StatusUnauthorized, noBearer)
		for _, token := range []string{"bob-gone", "nobodys"} {
			got := f.send(http.MethodPut, path, "Bearer "+token, "{}")
			f.want("a publish with "+token, got, http.StatusNotFound, `{"error":"Not found"}`)
			if notice := got.header.Get("Npm-Notice"); notice != "Access token expired or revoked. Please try logging in again." {
				t.Errorf("a publish with %s has the notice %q", token, notice)
			}
		}
	}
	// What needs no account asks for none, and a bad token changes nothing.
	for path, want := range map[string]struct {
		status   int
		contains string
	}{
		"/web": {404, "Not found"}, "/web/latest": {404, "Not Found"}, "/-/package/web/collaborators": {404, "Not found"}, "/-/org/acme/package": {200, "{}"},
		"/-/v1/search?text=web": {501, "getsearch"}, "/-/nothing": {501, "that the twin knows"}, "/_twin": {404, "Not found"},
	} {
		for _, authorization := range []string{"", "Bearer bob-gone", "Basic YWxpY2U6cHc="} {
			if got := f.send(http.MethodGet, path, authorization, ""); got.status != want.status || !strings.Contains(got.raw, want.contains) {
				t.Errorf("%s with %q: %d %s", path, authorization, got.status, got.raw)
			}
		}
	}
	for _, path := range []string{"/", "/-/ping"} {
		f.want(path, f.send(http.MethodGet, path, "Bearer bob-gone", ""), http.StatusOK, "{}")
	}
}

// TestATokenRevokedLater stops as its revocation is due, and one that is scheduled doesn't
// work before.
func TestATokenRevokedLater(t *testing.T) {
	t.Parallel()
	w := base().At(newYear().Add(2*time.Hour)).Session("bob", "later").At(newYear().Add(3*time.Hour)).Do("bob", orgdomain.TokenRevoked{Token: "later"})
	clk, err := clock.NewManual(newYear().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	f := serve(t, w, clk)
	for i, status := range []int{http.StatusUnauthorized, http.StatusOK, http.StatusUnauthorized} {
		if got := f.send(http.MethodGet, whoami, "Bearer later", ""); got.status != status {
			t.Errorf("after %d hours: %d %s", i+1, got.status, got.raw)
		}
		if _, _, err := f.twin.AdvanceClock(time.Hour); err != nil {
			t.Fatal(err)
		}
	}
}
