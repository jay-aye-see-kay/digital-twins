package world_test

import (
	"bytes"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/appkey"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/server"
	"github.com/jay-aye-see-kay/digital-twins/internal/seedfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// baseEvents is how many events the base world's story has.
func baseEvents(t *testing.T) int {
	t.Helper()
	w := world.Base()
	w.Check(t)
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	return len(events)
}

func TestBaseSeedIsCurrent(t *testing.T) {
	t.Parallel()

	want, err := world.Base().JSONL()
	if err != nil {
		t.Fatalf("the base world's story is invalid: %v", err)
	}
	if !bytes.Equal(world.BaseJSONL(), want) {
		t.Error("internal/world/base.jsonl is stale: run `mise run gen` (or `go generate ./internal/world`) and commit the result")
	}
}

func TestBaseSeedHasNoBlankLinesAndIsOrdered(t *testing.T) {
	t.Parallel()

	seed := string(world.BaseJSONL())
	if !strings.HasSuffix(seed, "\n") || strings.Contains(seed, "\n\n") {
		t.Error("the seed must be one event per line with a final newline")
	}
}

// newTwin loads the committed seed into a twin whose clock starts at the
// seed's last event, as the binary does by default.
func newTwin(t *testing.T) *twintest.Twin {
	t.Helper()
	events, err := world.Base().Events()
	if err != nil {
		t.Fatal(err)
	}
	clk, err := clock.NewManual(events[len(events)-1].At)
	if err != nil {
		t.Fatal(err)
	}
	tw, err := twintest.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: bytes.NewReader(world.BaseJSONL())})
	if err != nil {
		t.Fatalf("the base world doesn't load: %v", err)
	}
	t.Cleanup(func() {
		if err := tw.Close(); err != nil {
			t.Error(err)
		}
	})
	return tw
}

func TestBaseLoadsIntoTheTwin(t *testing.T) {
	t.Parallel()

	tw := newTwin(t)
	s := tw.Status()
	if want := int64(seedfile.Last(world.BaseJSONL())); s.Seq != want { // the twin's own among them
		t.Errorf("status = %+v, want %d events", s, want)
	}
}

// What each kind of viewer can see of each repository: the effective
// permission, or "" for a repository that is hidden from them (the same as
// not existing).
func TestEachViewerSeesWhatItsKindShould(t *testing.T) {
	t.Parallel()

	const (
		a = world.RepoAPI
		o = world.RepoOps
		b = world.RepoBilling
		d = world.RepoDotfiles
		n = world.RepoNotes
	)
	// In the order of world.Viewers: api, ops, billing, dotfiles, notes.
	repos := []string{a, o, b, d, n}
	want := map[string][]orgdomain.Permission{
		world.Owner: {orgdomain.Admin, orgdomain.Admin, orgdomain.Admin, orgdomain.Read, ""},
		world.Alice: {orgdomain.Write, orgdomain.Write, orgdomain.Read, orgdomain.Read, orgdomain.Write},
		world.Bob:   {orgdomain.Write, orgdomain.Write, orgdomain.Read, orgdomain.Read, ""},
		world.Dana:  {orgdomain.Read, orgdomain.Read, orgdomain.Read, orgdomain.Read, ""},
		// mia's triage on billing is her platform team's (card 070).
		world.Mia:    {orgdomain.Maintain, orgdomain.Read, orgdomain.Triage, orgdomain.Read, ""},
		world.Tom:    {orgdomain.Read, orgdomain.Triage, orgdomain.Read, orgdomain.Read, ""},
		world.Carol:  {orgdomain.Read, "", "", orgdomain.Read, ""},
		world.Dave:   {orgdomain.Read, "", orgdomain.Write, orgdomain.Read, ""},
		world.Erin:   {orgdomain.Read, "", "", orgdomain.Read, ""},
		world.Frank:  {orgdomain.Read, "", "", orgdomain.Admin, orgdomain.Admin},
		world.AppBot: {orgdomain.Read, orgdomain.Read, orgdomain.Read, orgdomain.Read, ""},
		"":           {orgdomain.Read, "", "", orgdomain.Read, ""},
	}
	tw := newTwin(t)
	if err := tw.Exclusive(func() error {
		for _, v := range world.Viewers() {
			perms, ok := want[v.Login]
			if !ok {
				t.Errorf("no expectation for %s", v.Kind)
				continue
			}
			for i, repo := range repos {
				got, err := tw.Reader().Permission(t.Context(), orgproj.Viewer(v.Login), repo)
				switch {
				case perms[i] == "" && !errors.Is(err, orgproj.ErrNotFound):
					t.Errorf("%s sees %s: %q, %v; want it hidden", v.Kind, repo, got, err)
				case perms[i] != "" && (err != nil || got != perms[i]):
					t.Errorf("%s on %s: %q, %v; want %q", v.Kind, repo, got, err, perms[i])
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestEveryViewersTokenActsAsThem(t *testing.T) {
	t.Parallel()

	tw := newTwin(t)
	if err := tw.Exclusive(func() error {
		for _, v := range world.Viewers() {
			if v.Token == "" {
				continue
			}
			got, err := tw.Reader().ViewerForToken(t.Context(), v.Token)
			if err != nil || string(got) != v.Login {
				t.Errorf("token for %s resolves to %q, %v; want %q", v.Kind, got, err, v.Login)
			}
		}
		if _, err := tw.Reader().ViewerForToken(t.Context(), "fake-token-nobody"); !errors.Is(err, orgproj.ErrNotFound) {
			t.Errorf("an unissued token: %v, want ErrNotFound", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestBaseCIAppInstallation(t *testing.T) {
	t.Parallel()

	r := newTwin(t).Reader()
	ctx := t.Context()
	app, err := r.AppBySlug(ctx, world.CIApp)
	if err != nil {
		t.Fatal(err)
	}
	perms := map[string]string{"checks": "write", "statuses": "write", "metadata": "read"}
	if app.Owner.Login != world.Org || !maps.Equal(app.Permissions, perms) {
		t.Errorf("App owner and permissions = %q, %v; want %q, %v", app.Owner.Login, app.Permissions, world.Org, perms)
	}
	if app.PublicKey == nil || *app.PublicKey != appkey.PublicPEM(world.CIAppKey()) {
		t.Error("the registered public key does not match the derived CI App key")
	}
	cred, err := r.CredentialForToken(ctx, world.CIAppToken)
	if err != nil {
		t.Fatal(err)
	}
	if cred.Viewer != world.CIAppBot || cred.OAuth {
		t.Errorf("CI token viewer = %q (OAuth: %t); want installation bot %q", cred.Viewer, cred.OAuth, world.CIAppBot)
	}
	g := cred.Installation
	if g == nil {
		t.Fatal("CI token has no installation grant")
	}
	if g.App != world.CIApp || g.Org != world.Org || g.Selection != string(orgdomain.SelectionAll) || g.Narrowed() || g.ExpiresAt != nil || !maps.Equal(g.Permissions, perms) {
		t.Errorf("CI token is not a fixed token with %v on all %s repositories: %+v", perms, world.Org, g)
	}
}

func TestTokensAreObviouslyFakeAndUnique(t *testing.T) {
	t.Parallel()

	if !strings.HasPrefix(world.CIAppToken, "fake-token-") {
		t.Error("CI App token must be an obviously fake fixture")
	}
	seen := map[string]bool{world.CIAppToken: true}
	for _, v := range world.Viewers() {
		if v.Token == "" {
			continue
		}
		if !strings.HasPrefix(v.Token, "fake-token-") || seen[v.Token] {
			t.Errorf("token %q for %s is not a unique fake-token-*", v.Token, v.Kind)
		}
		seen[v.Token] = true
	}
}

// unbuiltPath is a GET the twin hasn't built, so its answer is of the token
// alone: the one place to name another when a card builds this one.
const unbuiltPath = "/orgs/" + world.Org + "/interaction-limits"

// The base world served over HTTP: every viewer's token is accepted (not a
// 401), and a token nobody issued is refused.
func TestBaseWorldIsServed(t *testing.T) {
	t.Parallel()

	tw := newTwin(t)
	h, err := server.New(tw.Twin)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	status := func(token string) int {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+unbuiltPath, nil)
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if err := res.Body.Close(); err != nil {
			t.Error(err)
		}
		return res.StatusCode
	}
	for _, v := range world.Viewers() {
		if got := status(v.Token); got != http.StatusNotImplemented {
			t.Errorf("%s: status %d, want 501 (an operation the twin does not serve, but authenticated)", v.Kind, got)
		}
	}
	if got := status("fake-token-nobody"); got != http.StatusUnauthorized {
		t.Errorf("unissued token: status %d, want 401", got)
	}
}
