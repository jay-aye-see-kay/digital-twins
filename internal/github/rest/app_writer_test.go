package rest

import (
	"fmt"
	"maps"
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// newAppWriters is the app-writers story (docs/base-world.md#app-writers)
// behind the REST handler, and an issuer of its Apps' tokens. Ask as one with
// f.send("token:"+tok.Token, ...).
func newAppWriters(t *testing.T) (*fixture, apptest.Issuer) {
	t.Helper()
	seed, err := world.StoryJSONL(world.StoryAppWriters)
	if err != nil {
		t.Fatal(err)
	}
	f := newSeeded(t, ratelimit.New(ratelimit.Raised(1<<30)...), seed)
	return f, apptest.New(t, f.tw.Twin, func(method, path, bearer, body string) (int, string) {
		r := f.send(method, "token:"+bearer, path, body)
		return r.Status, r.Raw
	})
}

// branchSHA is the commit at the tip of a repository's branch, read by its
// owner.
func (f *fixture) branchSHA(owner, repo, branch string) string {
	f.t.Helper()
	r := f.get(owner, "/repos/"+repo+"/branches/"+branch)
	wantStatus(f.t, r, http.StatusOK, "")
	return str(f.t, sub(f.t, r.object(f.t), "commit"), "sha")
}

// TestAppWriterReach: the fixture's tokens, tried with a write Apps may
// already make, a check run. Each refusal differs from an accepted write in
// one thing: the token's grant, the App, the repository or the installation.
// Believed, from GitHub's docs (docs/app-writers.md#refusals).
func TestAppWriterReach(t *testing.T) {
	f, apps := newAppWriters(t)
	full := apps.Token(world.Gate, world.Org, apptest.Ask{})
	readOnly := apps.Token(world.Gate, world.Org, apptest.Ask{Permissions: map[string]string{"checks": "read", "contents": "read"}})
	onlyShop := apps.Token(world.Gate, world.Org, apptest.Ask{Repositories: []string{"shop"}})
	elsewhere := apps.Token(world.Gate, world.OtherOrg, apptest.Ask{})
	critic := apps.Token(world.Critic, world.Org, apptest.Ask{})
	mender := apps.Token(world.Mender, world.Org, apptest.Ask{})
	watcher := apps.Token(world.Watcher, world.Org, apptest.Ask{})
	const noGrant, hidden = "Resource not accessible by integration", "Not Found"

	for _, c := range []struct {
		name, token, repo string
		status            int
		message           string
		app               string // whose run it is, when it is made
	}{
		{"the pull request writer", full.Token, world.RepoShop, http.StatusCreated, "", world.Gate},
		{"on the public repository selected", full.Token, world.RepoAPI, http.StatusCreated, "", world.Gate},
		{"another App with its grants", critic.Token, world.RepoShop, http.StatusCreated, "", world.Critic},
		{"the contents writer", mender.Token, world.RepoShop, http.StatusCreated, "", world.Mender},
		{"narrowed to a repository", onlyShop.Token, world.RepoShop, http.StatusCreated, "", world.Gate},
		{"its installation on the other organisation", elsewhere.Token, world.RepoPortal, http.StatusCreated, "", world.Gate},

		{"the reader", watcher.Token, world.RepoShop, http.StatusForbidden, noGrant, ""},
		{"narrowed to read", readOnly.Token, world.RepoShop, http.StatusForbidden, noGrant, ""},
		{"public, narrowed away", onlyShop.Token, world.RepoAPI, http.StatusForbidden, noGrant, ""},
		{"public, not selected", full.Token, world.RepoSite, http.StatusForbidden, noGrant, ""},
		{"private, not selected", full.Token, world.RepoVault, http.StatusNotFound, hidden, ""},
		{"public, the wrong installation", elsewhere.Token, world.RepoAPI, http.StatusForbidden, noGrant, ""},
		{"private, the wrong installation", elsewhere.Token, world.RepoShop, http.StatusNotFound, hidden, ""},
		{"private, the other organisation's", full.Token, world.RepoPortal, http.StatusNotFound, hidden, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			owner := world.Owner
			if c.repo == world.RepoPortal {
				owner = world.Frank
			}
			body := fmt.Sprintf(`{"name":"gate","head_sha":%q}`, f.branchSHA(owner, c.repo, "main"))
			var r reply
			evs := twintest.Appended(t, f.tw, func() {
				r = f.send(http.MethodPost, "token:"+c.token, "/repos/"+c.repo+"/check-runs", body)
			})
			wantStatus(t, r, c.status, c.message)
			if c.app == "" {
				if len(evs) != 0 {
					t.Errorf("a refused write appended %v", evs)
				}
				return
			}
			if len(evs) != 1 || evs[0].Actor != c.app+"[bot]" || evs[0].Installation == 0 {
				t.Errorf("appended %+v, want one event by %s[bot] through an installation", evs, c.app)
			}
			if got := sub(t, r.object(t), "app")["slug"]; got != c.app {
				t.Errorf("the run's App is %v, want %s", got, c.app)
			}
		})
	}
}

// TestAppWriterGrants: what sets the story's Apps apart, as their tokens
// report it: the contents writer has one grant raised, and the second App none.
func TestAppWriterGrants(t *testing.T) {
	t.Parallel()
	_, apps := newAppWriters(t)
	gate := apps.Token(world.Gate, world.Org, apptest.Ask{}).Permissions
	if want := map[string]string{"checks": "write", "contents": "read", "metadata": "read", "pull_requests": "write"}; !maps.Equal(gate, want) {
		t.Errorf("the pull request writer: %v, want %v", gate, want)
	}
	if got := apps.Token(world.Critic, world.Org, apptest.Ask{}).Permissions; !maps.Equal(got, gate) {
		t.Errorf("the second App: %v, want %v", got, gate)
	}
	raised := maps.Clone(gate)
	raised["contents"] = "write"
	if got := apps.Token(world.Mender, world.Org, apptest.Ask{}).Permissions; !maps.Equal(got, raised) {
		t.Errorf("the contents writer: %v, want %v", got, raised)
	}
}
