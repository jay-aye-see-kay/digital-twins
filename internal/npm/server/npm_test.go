package server_test

import (
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmtest"
)

// TestNPMSaysWhoItIs is a CI job's first step, npm whoami, by npm's own client: with each
// kind of token, with one that is no longer good, and with none.
func TestNPMSaysWhoItIs(t *testing.T) {
	t.Parallel()
	f := serve(t, base().Do("bob", orgdomain.TokenIssued{
		Token: "bob-elsewhere", User: "bob", Kind: orgdomain.Granular, Name: "elsewhere", Scopes: []string{"@acme"}, CIDR: []string{"10.0.0.0/8"},
	}), manual(t))
	for token, name := range map[string]string{"alice-session": "alice", "bob-ci": "bob"} {
		if out := npmtest.New(t, f.url, token).Must("npm", "whoami"); out != name+"\n" {
			t.Errorf("with %s: %q", token, out)
		}
	}
	for token, want := range map[string]string{
		"":              "ENEEDAUTH", // the client's own: it asks nobody
		"bob-gone":      "npm error 401 Unauthorized - GET " + f.url + whoami + " - Unauthorized",
		"nobodys":       "npm error code E401",
		"bob-elsewhere": "Login is not allowed from your IP address",
	} {
		if out, err := npmtest.New(t, f.url, token).Run("npm", "whoami"); err == nil || !strings.Contains(out, want) {
			t.Errorf("with %q: %v, %s\nwant %s", token, err, out, want)
		}
	}
	// A CI job whose token has run out reads that the package isn't there (npm/cli#8976).
	out, err := npmtest.New(t, f.url, "bob-gone").Run("npm", "publish", "--access=public", "--loglevel=notice")
	for _, want := range []string{
		"npm notice Access token expired or revoked. Please try logging in again.",
		"npm error 404 Not Found - PUT " + f.url + "/consumer - Not found",
	} {
		if err == nil || !strings.Contains(out, want) {
			t.Errorf("npm publish: %v, %s\nwant %s", err, out, want)
		}
	}
	if out := npmtest.New(t, f.url, "").Must("npm", "ping", "--loglevel=notice"); !strings.Contains(out, "PONG") {
		t.Errorf("npm ping: %s", out)
	}
	// What the twin has yet to serve, npm's client prints by name.
	c := npmtest.New(t, f.url, "bob-ci")
	if out, err := c.Run("npm", "search", "web"); err == nil || !strings.Contains(out, "not implemented: getsearch (GET /-/v1/search)") {
		t.Errorf("npm search: %v, %s", err, out)
	}
}
