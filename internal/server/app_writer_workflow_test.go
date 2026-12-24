package server

import (
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook/webhooktest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// newAppWriters is the app-writers story (docs/base-world.md#app-writers)
// served over HTTP, and an issuer of its Apps' tokens.
func newAppWriters(t *testing.T) (*fixture, apptest.Issuer) {
	t.Helper()
	return appWritersAt(t, start())
}

// appWritersAt is newAppWriters with its clock at now.
func appWritersAt(t *testing.T, now time.Time, opts ...Option) (*fixture, apptest.Issuer) {
	t.Helper()
	seed, err := world.StoryJSONL(world.StoryAppWriters)
	if err != nil {
		t.Fatal(err)
	}
	f := serveEvents(t, seed, now, opts...)
	return f, issuerOn(t, f)
}

// issuerOn makes the Apps' tokens on a fixture.
func issuerOn(t *testing.T, f *fixture) apptest.Issuer {
	t.Helper()
	return apptest.New(t, f.twin, func(method, path, bearer, body string) (int, string) {
		r := f.do(method, path, bearer, body)
		return r.status, r.body
	})
}

// serveEvents serves a twin made from saved events, its clock at now and
// stepping a second per write.
func serveEvents(t *testing.T, events []byte, now time.Time, opts ...Option) *fixture {
	t.Helper()
	return serveEventsAs(t, "", events, now, opts...)
}

// serveEventsAs is serveEvents with webhook payloads whose URLs have the
// origin, "" for the server's own: a replay on another port renders the same
// bytes only with the first one's.
func serveEventsAs(t *testing.T, origin string, events []byte, now time.Time, opts ...Option) *fixture {
	t.Helper()
	clk, err := clock.NewStep(now, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return serveTwin(t, origin, events, twin.Config{Clock: clk}, opts...)
}

// serveTwin is serveEventsAs with the clock, and timers if any, of cfg.
func serveTwin(t *testing.T, origin string, events []byte, cfg twin.Config, opts ...Option) *fixture {
	t.Helper()
	srv := httptest.NewUnstartedServer(nil) // it has its address, which the payloads need
	if origin == "" {
		origin = "http://" + srv.Listener.Addr().String()
	}
	cfg.Rand, cfg.Webhooks = rng.New(1), webhooktest.Checked(t, rest.NewPayloads(origin), webhooktest.At(origin))
	cfg.Feed = rest.NewFeedItems()
	// Most stories begin with the base world, and are loaded from there.
	tw, err := twintest.SeededOn(cfg, world.BaseJSONL(), events)
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(tw, opts...)
	if err != nil {
		t.Fatal(err)
	}
	srv.Config.Handler = h
	srv.Start()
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
// It returns the second.
func checkReplay(t *testing.T, f *fixture, token string, paths []string) *fixture {
	t.Helper()
	saved := f.do(http.MethodGet, "/_twin/events", "", "").body
	again := serveEvents(t, []byte(saved), f.twin.ReadClock().Now)
	// The events themselves, not their saved text, which is the same for a value
	// that saving loses.
	if !reflect.DeepEqual(again.twin.EventsAfter(0), f.twin.EventsAfter(0)) {
		t.Error("the replay's events differ, or their order does")
	}
	for _, path := range paths {
		was, is := f.do(http.MethodGet, path, token, ""), again.do(http.MethodGet, path, token, "")
		if was.status != is.status || was.body != strings.ReplaceAll(is.body, again.srv.URL, f.srv.URL) {
			t.Errorf("GET %s after replay: %d %s\nwas %d %s", path, is.status, is.body, was.status, was.body)
		}
	}
	return again
}

// TestAppNarrowedToNothing: a token asked for with an empty list or map holds
// nothing, unlike one that leaves it out, and still does once the log is saved
// and loaded. So does an App registered as asking for no permissions. Whether
// GitHub reads an empty one so isn't known (docs/server.md#apps).
func TestAppNarrowedToNothing(t *testing.T) {
	t.Parallel()
	f, apps := newMarkerWriters(t)
	tell(t, f, `{"actor":"owen","type":"app_registered","payload":{"slug":"bare","name":"Bare","owner":"acme","url":"https://acme.test/bare","permissions":{}}}`)
	asks := map[string]struct {
		ask  apptest.Ask
		kind string
	}{
		"no permissions":    {apptest.Ask{Permissions: map[string]string{}}, kindNoGrant},
		"no repositories":   {apptest.Ask{Repositories: []string{}}, kindHidden},
		"no repository IDs": {apptest.Ask{RepositoryIDs: []int64{}}, kindHidden},
	}
	tokens := map[string]string{}
	for name, c := range asks {
		tokens[name] = apps.Token(world.Mender, world.Org, c.ask).Token
	}
	check := func(f *fixture, when string) {
		t.Helper()
		for name, token := range tokens {
			kind := asks[name].kind
			if a, want := restAnswer(t, f.do(http.MethodGet, shopPull, token, ""), http.StatusOK), (restComments("")).refusal(kind); a != want {
				t.Errorf("%s, %s: a read: %+v, want %+v", when, name, a, want)
			}
			for _, api := range reviewAPIs() {
				wantRefusal(t, f, api, kind, "", func() answer { _, a := api.create(t, f, token, world.RepoShop, 1, "x"); return a })
				wantRefusal(t, f, api, kind, "", func() answer { _, a := api.review(t, f, token, world.RepoShop, 1, approve, "x"); return a })
			}
		}
		if r := f.do(http.MethodGet, "/apps/bare", world.Token(world.Owner), ""); r.status != http.StatusOK || !strings.Contains(r.body, `"permissions":{}`) {
			t.Errorf("%s: the App: %d %s", when, r.status, r.body)
		}
	}
	check(f, "live")
	check(checkReplay(t, f, world.Token(world.Owner), nil), "replayed")
}

// TestAppWriterAttribution: a seeded comment, review, thread and reply by two
// Apps and a person, each the same resource by the same author over REST and
// GraphQL, to a fresh token as to the first, and after a replay. Believed
// (docs/app-writers.md#who-wrote-it).
func TestAppWriterAttribution(t *testing.T) {
	t.Parallel()
	f, apps := newAppWriters(t)
	add := func(actor, typ, payload string) {
		r := f.do(http.MethodPost, "/_twin/events", "", fmt.Sprintf(`{"actor":%q,"type":%q,"payload":{"repo":"acme/shop","number":1,%s}}`, actor, typ, payload))
		if r.status != http.StatusOK && r.status != http.StatusCreated {
			t.Fatalf("append: %d %s", r.status, r.body)
		}
	}
	add("gate[bot]", "issue_comment_posted", `"body":"from gate"`)
	add("critic[bot]", "issue_comment_posted", `"body":"from critic"`)
	add(world.Bob, "issue_comment_posted", `"body":"from bob"`)
	add("gate[bot]", "review_submitted", `"state":"commented","body":"a review","comments":[{"path":"price.go","line":5,"body":"a thread"}]`)
	first := apps.Token(world.Gate, world.Org, apptest.Ask{}).Token
	thread := inlineComments(f, first)
	root := thread[len(thread)-1].ID
	add("critic[bot]", "review_submitted", fmt.Sprintf(`"state":"commented","comments":[{"reply_to":%d,"body":"a reply"}]`, root))

	rest, graph := restAuthors(f, first), graphAuthors(f, first)
	if !reflect.DeepEqual(rest, graph) {
		t.Errorf("REST has %+v\nGraphQL has %+v", rest, graph)
	}
	by := map[string]string{}
	for _, a := range rest {
		by[a.Body] = a.Login
	}
	for body, login := range map[string]string{
		"from gate": "gate", "from critic": "critic", "from bob": world.Bob, "a review": "gate", "a thread": "gate", "a reply": "critic",
	} {
		if by[body] != login {
			t.Errorf("%q is by %q, want %q", body, by[body], login)
		}
	}
	fresh := apps.Token(world.Gate, world.Org, apptest.Ask{}).Token
	if r := f.do(http.MethodDelete, "/installation/token", first, ""); r.status != http.StatusNoContent {
		t.Fatalf("revoke: %d %s", r.status, r.body)
	}
	if got := restAuthors(f, fresh); !reflect.DeepEqual(got, rest) {
		t.Errorf("a fresh token reads %+v\nthe first read %+v", got, rest)
	}
	if got := graphAuthors(f, fresh); !reflect.DeepEqual(got, graph) {
		t.Errorf("a fresh token asks %+v\nthe first asked %+v", got, graph)
	}
	again := checkReplay(t, f, fresh, []string{
		shopConversation, "/repos/acme/shop/issues/comments", "/repos/acme/shop/issues/1/timeline", shopPull + "/reviews", shopPull + "/comments",
	})
	if got := graphAuthors(again, fresh); !reflect.DeepEqual(got, graph) {
		t.Errorf("the replay asks %+v\nwant %+v", got, graph)
	}
}

const shopConversation = "/repos/" + world.RepoShop + "/issues/1/comments"

// An authored thing is a comment, a review or a review comment, with GraphQL's
// login: a bot's without [bot].
type authored struct{ ID, Body, Kind, Login, Association string }

type restAuthored struct {
	ID          int64
	NodeID      string `json:"node_id"`
	Body        string
	User        struct{ Login, Type string }
	Association string `json:"author_association"`
}

func inlineComments(f *fixture, token string) []restAuthored {
	f.t.Helper()
	var out []restAuthored
	readerDecode(f.t, f.do(http.MethodGet, shopPull+"/comments", token, ""), http.StatusOK, &out)
	if len(out) == 0 {
		f.t.Fatal("no review comments")
	}
	return out
}

// restAuthors are the pull request's comments, reviews and review comments
// over REST, sorted.
func restAuthors(f *fixture, token string) []authored {
	f.t.Helper()
	all := inlineComments(f, token)
	for _, path := range []string{shopConversation, shopPull + "/reviews"} {
		var some []restAuthored
		readerDecode(f.t, f.do(http.MethodGet, path, token, ""), http.StatusOK, &some)
		all = append(all, some...)
	}
	out := make([]authored, len(all))
	for i, a := range all {
		out[i] = authored{a.NodeID, a.Body, a.User.Type, strings.TrimSuffix(a.User.Login, "[bot]"), a.Association}
	}
	return sortAuthored(out)
}

// graphAuthors are restAuthors over GraphQL.
func graphAuthors(f *fixture, token string) []authored {
	f.t.Helper()
	type node struct {
		ID, Body, AuthorAssociation string
		Author                      struct {
			Kind  string `json:"__typename"`
			Login string
		}
	}
	type nodes struct{ Nodes []node }
	var data struct {
		Repository struct {
			PullRequest struct {
				Comments, Reviews nodes
				ReviewThreads     struct{ Nodes []struct{ Comments nodes } }
			}
		}
	}
	const who = `id body authorAssociation author { __typename login }`
	syncQueryAs(f.t, f, token, `{ repository(owner: "acme", name: "shop") { pullRequest(number: 1) {
		comments(first: 50) { nodes { `+who+` } } reviews(first: 50) { nodes { `+who+` } }
		reviewThreads(first: 50) { nodes { comments(first: 50) { nodes { `+who+` } } } } } } }`, nil, &data)
	pr := data.Repository.PullRequest
	all := slices.Concat(pr.Comments.Nodes, pr.Reviews.Nodes)
	for _, th := range pr.ReviewThreads.Nodes {
		all = append(all, th.Comments.Nodes...)
	}
	out := make([]authored, len(all))
	for i, a := range all {
		out[i] = authored{a.ID, a.Body, a.Author.Kind, a.Author.Login, a.AuthorAssociation}
	}
	return sortAuthored(out)
}

func sortAuthored(all []authored) []authored {
	slices.SortFunc(all, func(a, b authored) int { return strings.Compare(a.ID, b.ID) })
	return all
}
