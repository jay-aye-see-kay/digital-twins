package server

import (
	"bytes"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// newAppWriters is the app-writers story (docs/base-world.md#app-writers)
// served over HTTP, and an issuer of its Apps' tokens.
func newAppWriters(t *testing.T) (*fixture, apptest.Issuer) {
	t.Helper()
	seed, err := world.StoryJSONL(world.StoryAppWriters)
	if err != nil {
		t.Fatal(err)
	}
	f := serveEvents(t, seed, start())
	return f, apptest.New(t, f.twin, func(method, path, bearer, body string) (int, string) {
		r := f.do(method, path, bearer, body)
		return r.status, r.body
	})
}

// serveEvents serves a twin made from saved events, its clock at now and
// stepping a second per write.
func serveEvents(t *testing.T, events []byte, now time.Time) *fixture {
	t.Helper()
	clk, err := clock.NewStep(now, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	tw, err := twin.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: bytes.NewReader(events)})
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(tw)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(func() {
		srv.Close()
		if err := tw.Close(); err != nil {
			t.Error(err)
		}
	})
	return &fixture{t: t, twin: tw, srv: srv}
}

// TestAppWriterIdentities is the app-writers fixture over the public server:
// a person's pull request read by an App, repositories out of its reach, a
// check run it may already write, and the same identities after a second
// token, a narrowed one and a replay. Offline and believed, not a recording:
// https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/generating-an-installation-access-token-for-a-github-app
func TestAppWriterIdentities(t *testing.T) {
	t.Parallel()
	f, apps := newAppWriters(t)
	first := apps.Token(world.Gate, world.Org, apptest.Ask{})
	fresh := apps.Token(world.Gate, world.Org, apptest.Ask{})
	narrow := apps.Token(world.Gate, world.Org, apptest.Ask{
		Repositories: []string{"shop"}, Permissions: map[string]string{"checks": "write", "metadata": "read"},
	})
	critic := apps.Token(world.Critic, world.Org, apptest.Ask{})
	if first.Token == fresh.Token || first.Installation != fresh.Installation || !maps.Equal(first.Permissions, fresh.Permissions) {
		t.Errorf("a fresh token should be new, with the same grants: %+v, %+v", first, fresh)
	}
	if want := map[string]string{"checks": "write", "contents": "read", "metadata": "read", "pull_requests": "write"}; !maps.Equal(fresh.Permissions, want) {
		t.Errorf("the pull request writer's grants %v, want %v", fresh.Permissions, want)
	}
	if want := map[string]string{"checks": "write", "metadata": "read"}; !maps.Equal(narrow.Permissions, want) || narrow.Installation != fresh.Installation {
		t.Errorf("narrowed: %+v, want %v of the same installation", narrow, want)
	}

	head := readShopPull(f, fresh.Token)
	for _, path := range []string{"/repos/" + world.RepoVault, "/repos/" + world.RepoVault + "/pulls/1", "/repos/" + world.RepoPortal} {
		if r := f.do(http.MethodGet, path, fresh.Token, ""); r.status != http.StatusNotFound {
			t.Errorf("GET %s out of reach: %d %s", path, r.status, r.body)
		}
	}
	// A public repository is anyone's to read, selected or not.
	if r := f.do(http.MethodGet, "/repos/"+world.RepoSite+"/pulls/1", fresh.Token, ""); r.status != http.StatusOK {
		t.Errorf("an unselected public repository's pull request: %d %s", r.status, r.body)
	}
	// Without pull_requests, the narrowed token can't read what the full one did.
	if r := f.do(http.MethodGet, shopPull, narrow.Token, ""); r.status != http.StatusForbidden {
		t.Errorf("a pull request without the permission: %d %s", r.status, r.body)
	}

	// One App is one actor whatever its token; another App is another.
	run := shopCheck(f, first.Token, head, "first")
	for _, token := range []string{fresh.Token, narrow.Token} {
		if again := shopCheck(f, token, head, "again"); again.App != run.App || again.CheckSuite != run.CheckSuite {
			t.Errorf("another token of the App: %+v, want App and suite of %+v", again, run)
		}
	}
	other := shopCheck(f, critic.Token, head, "critic")
	if run.App.Slug != world.Gate || other.App.Slug != world.Critic || other.App.ID == run.App.ID || other.CheckSuite == run.CheckSuite {
		t.Errorf("the second App isn't its own actor: %+v, %+v", run, other)
	}
	actors := make([]string, 0, 4)
	for _, ev := range f.twin.EventsAfter(0) {
		if ev.Type() == "check_run_created" && ev.Installation != 0 {
			actors = append(actors, ev.Actor)
		}
	}
	if want := []string{"gate[bot]", "gate[bot]", "gate[bot]", "critic[bot]"}; !reflect.DeepEqual(actors, want) {
		t.Errorf("the runs' actors %v, want %v", actors, want)
	}

	checkReplay(t, f, fresh.Token, []string{
		shopPull, "/repos/" + world.RepoShop + "/commits/" + head + "/check-runs", "/repos/" + world.RepoVault,
		"/users/gate%5Bbot%5D", "/installation/repositories",
	})
}

const shopPull = "/repos/" + world.RepoShop + "/pulls/1"

// readShopPull reads the story's pull request, its files over REST and its
// author over GraphQL, and returns its head.
func readShopPull(f *fixture, token string) string {
	f.t.Helper()
	var pull struct {
		User struct{ Login string }
		Head struct{ SHA string }
	}
	readerDecode(f.t, f.do(http.MethodGet, shopPull, token, ""), http.StatusOK, &pull)
	if pull.User.Login != world.Alice || pull.Head.SHA == "" {
		f.t.Fatalf("the pull request: %+v", pull)
	}
	var files []struct{ Filename, Status, Patch string }
	readerDecode(f.t, f.do(http.MethodGet, shopPull+"/files", token, ""), http.StatusOK, &files)
	if len(files) != 2 || files[0].Filename != "price.go" || files[0].Status != "modified" || !strings.Contains(files[0].Patch, "+\tif n >= 10 {") || files[1].Status != "added" {
		f.t.Fatalf("the diff: %+v", files)
	}
	var data struct {
		Repository struct {
			PullRequest struct {
				HeadRefOid string
				Author     struct{ Login string }
			}
		}
	}
	syncQueryAs(f.t, f, token, `{ repository(owner: "acme", name: "shop") { pullRequest(number: 1) { headRefOid author { login } } } }`, nil, &data)
	if got := data.Repository.PullRequest; got.HeadRefOid != pull.Head.SHA || got.Author.Login != world.Alice {
		f.t.Fatalf("GraphQL's pull request: %+v, want REST's %+v", got, pull)
	}
	return pull.Head.SHA
}

// shopCheck creates a check run on a commit of acme/shop.
func shopCheck(f *fixture, token, sha, name string) workflowCheckRun {
	f.t.Helper()
	var run workflowCheckRun
	readerDecode(f.t, f.do(http.MethodPost, "/repos/"+world.RepoShop+"/check-runs", token,
		fmt.Sprintf(`{"name":%q,"head_sha":%q,"status":"in_progress"}`, name, sha)), http.StatusCreated, &run)
	return run
}

// checkReplay serves the twin's saved events from a second twin, and checks it
// has the same events in the same order and answers the token's reads alike.
func checkReplay(t *testing.T, f *fixture, token string, paths []string) {
	t.Helper()
	saved := f.do(http.MethodGet, "/_twin/events", "", "").body
	again := serveEvents(t, []byte(saved), f.twin.ReadClock().Now)
	if !reflect.DeepEqual(again.twin.EventsAfter(0), f.twin.EventsAfter(0)) {
		t.Error("the replay's events differ, or their order does")
	}
	for _, path := range paths {
		was, is := f.do(http.MethodGet, path, token, ""), again.do(http.MethodGet, path, token, "")
		if was.status != is.status || was.body != strings.ReplaceAll(is.body, again.srv.URL, f.srv.URL) {
			t.Errorf("GET %s after replay: %d %s\nwas %d %s", path, is.status, is.body, was.status, was.body)
		}
	}
}
