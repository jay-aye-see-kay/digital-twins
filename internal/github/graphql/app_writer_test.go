package graphql

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/budget"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// newAppWriters is the app-writers story (docs/base-world.md#app-writers)
// behind the GraphQL handler, and an issuer of its Apps' tokens. Tokens are
// made over REST, the only API that makes them, on the same twin. Ask as one
// with f.ask("token:"+tok.Token, ...).
func newAppWriters(t *testing.T) (*fixture, apptest.Issuer) {
	t.Helper()
	seed := twintest.Stories(t, world.StoryAppWriters)
	limits := ratelimit.New(ratelimit.Raised(1 << 30)...)
	f := newSeeded(t, limits, seed)
	tw := f.tw
	h, err := rest.New(tw.Clock(), tw.Draws(), auth.New(tw.Reader(), tw.Clock()), budget.New(tw.Reader(), limits.On(tw, tw.Clock()), tw.Clock()),
		tw.Reader(), tw.Pulls(), tw.Writer(), "")
	if err != nil {
		t.Fatal(err)
	}
	return f, apptest.New(t, tw.Twin, func(method, path, bearer, body string) (int, string) {
		r := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+bearer)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		if err := tw.Exclusive(func() error { h.ServeHTTP(w, r); return nil }); err != nil {
			t.Fatal(err)
		}
		return w.Code, w.Body.String()
	})
}

// repoAndMain is a repository's node ID and its main branch's commit, read by
// viewer.
func (f *fixture) repoAndMain(viewer, fullName string) (id, sha string) {
	f.t.Helper()
	owner, name, _ := strings.Cut(fullName, "/")
	r := f.ask(viewer, fmt.Sprintf(`{ repository(owner: %q, name: %q) { id ref(qualifiedName: "main") { target { oid } } } }`, owner, name))
	repo := obj(obj(r.Data)["repository"])
	id, sha = str(repo["id"]), str(obj(obj(repo["ref"])["target"])["oid"])
	if id == "" || sha == "" {
		f.t.Fatalf("%s as %s: %s", fullName, viewer, r.Raw)
	}
	return id, sha
}

// TestAppWriterReachGraphQL is the REST package's TestAppWriterReach over
// createCheckRun: the same tokens reach and are refused the same repositories.
func TestAppWriterReachGraphQL(t *testing.T) {
	f, apps := newAppWriters(t)
	full := apps.Token(world.Gate, world.Org, apptest.Ask{})
	readOnly := apps.Token(world.Gate, world.Org, apptest.Ask{Permissions: map[string]string{"checks": "read", "contents": "read"}})
	onlyShop := apps.Token(world.Gate, world.Org, apptest.Ask{Repositories: []string{"shop"}})
	elsewhere := apps.Token(world.Gate, world.OtherOrg, apptest.Ask{})
	critic := apps.Token(world.Critic, world.Org, apptest.Ask{})
	watcher := apps.Token(world.Watcher, world.Org, apptest.Ask{})

	input := func(repo string) (id, in string) {
		owner := world.Owner
		if repo == world.RepoPortal {
			owner = world.Frank
		}
		id, sha := f.repoAndMain(owner, repo)
		return id, fmt.Sprintf(`repositoryId: %q, headSha: %q, name: "gate"`, id, sha)
	}
	for _, c := range []struct{ name, token, repo, app string }{
		{"the pull request writer", full.Token, world.RepoShop, world.Gate},
		{"another App with its grants", critic.Token, world.RepoShop, world.Critic},
		{"narrowed to a repository", onlyShop.Token, world.RepoShop, world.Gate},
		{"its installation on the other organisation", elsewhere.Token, world.RepoPortal, world.Gate},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, in := input(c.repo)
			run := obj(mutate(f, "token:"+c.token, "createCheckRun", in, `checkRun { checkSuite { app { slug } } }`)["checkRun"])
			if got := str(obj(obj(run["checkSuite"])["app"])["slug"]); got != c.app {
				t.Errorf("the run's App is %q, want %q", got, c.app)
			}
		})
	}
	for _, c := range []struct {
		name, token, repo string
		hidden            bool
	}{
		{"the reader", watcher.Token, world.RepoShop, false},
		{"narrowed to read", readOnly.Token, world.RepoShop, false},
		{"public, narrowed away", onlyShop.Token, world.RepoAPI, false},
		{"public, not selected", full.Token, world.RepoSite, false},
		{"private, not selected", full.Token, world.RepoVault, true},
		{"public, the wrong installation", elsewhere.Token, world.RepoAPI, false},
		{"private, the wrong installation", elsewhere.Token, world.RepoShop, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			id, in := input(c.repo)
			typ, message := "FORBIDDEN", "Resource not accessible by integration"
			if c.hidden {
				typ, message = "NOT_FOUND", fmt.Sprintf("Could not resolve to a node with the global id of '%s'.", id)
			}
			wantRefused(t, f, "token:"+c.token, "createCheckRun", in, typ, message)
		})
	}
}
